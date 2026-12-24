#!/usr/bin/env python3
"""Which specs of a full rerun can keep their rankings (docs/SPEC.md §7, "Specs a rerun can skip"; prepped-sim#84).

A spec is skipped only when everything its last run was made from is unchanged, so a new run would give the same
answers (the engine is deterministic at its seed). Anything unknown, unreadable or unclassified means rerun. No sims.

Its last run is the "Sim-Run:" line handoff.sh writes in the commit that last changed the spec's file in Prepped, so a
file edited by hand, or made before that line existed, always reruns. Then, in order, each of these must be the same:
  arguments    the spec's line in sim-specs.txt against the run's own
  prepped-sim  every file but tests, docs and the workflows' other scripts, between the run's commit and HEAD
  exports      Prepped's exports for the spec (candidates, consumables, enchants, raids), made at both commits
  upstream     when the tag moved, every changed file the spec's run can depend on (Upstream below)

  skip-specs.py --specs FILE --sim DIR --prepped DIR --ref REF --upstream DIR --tag TAG [--force "all"|"A X,B Y"]
prints one line per spec: "skip<TAB>spec<TAB>why" or "run<TAB>spec<TAB>why". The three folders are git checkouts with
history (a tag the upstream one lacks is fetched from its origin); PREPPED_TEST_DATA=backup, which only refs from before Prepped dropped SimGear read.
"""
import argparse
import json
import os
import re
import subprocess
import sys
import tempfile

MODULE = "github.com/wowsims/forever"
CMDS = ["cmd/prepped-sim", "cmd/ep", "cmd/worth"]  # what a run builds
DEFAULTS = {"k": "5", "exhaustive": "false", "rows": "15", "row_items": "full", "exhaustive_slots": "0",
            "exhaustive_chunk": "1024", "ep_preset": "",
            "warm_start": "false"}  # run.yml's inputs
# prepped-sim's workflow files a run's results depend on; the rest of .github (this script included) is not read.
SIM_CI = re.compile(r"^\.github/(workflows/run\.yml|actions/|scripts/(ep-step|worth-step)\.sh)")
NOT_CODE = re.compile(r"(_test\.go|\.test\.tsx?|\.results|\.md)$|(^|/)testdata/")
PIN = re.compile(r"^[+-]\s*(require\s+)?github\.com/wowsims/forever\s+v[0-9.]+\s*$")
DB = "assets/database/"
DB_JSON = ("db.json", "leftover_db.json")
DB_NAMES = {"zones", "npcs", "factions", "itemIcons", "spellIcons"}  # what the site shows, never simmed
ITEM_NAMES = {"icon", "sources"}


CLASSES = {"druid", "hunter", "mage", "paladin", "priest", "rogue", "shaman", "warlock", "warrior"}


def class_of(pkg):
    """The class whose package it is, or None."""
    part = pkg.split("/")
    return part[1] if len(part) > 1 and part[0] == "sim" and part[1] in CLASSES else None


class Rerun(Exception):
    """Why a spec must rerun."""


def git(repo, *args):
    p = subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True, errors="replace")
    if p.returncode:
        raise Rerun(f"git {args[0]} failed: {(p.stderr.strip() or '?').splitlines()[-1][:120]}")
    return p.stdout


def grep(repo, ref, pattern, *paths):
    """(path, line) for each match at ref."""
    p = subprocess.run(["git", "-C", repo, "grep", "-IE", pattern, ref, "--", *paths], capture_output=True, text=True,
                       errors="replace")
    if p.returncode > 1:
        raise Rerun("git grep failed")
    return [line[len(ref) + 1:].split(":", 1) for line in p.stdout.splitlines()]


def changed(repo, old, new):
    return [f for f in git(repo, "diff", "--name-only", "--no-renames", "-z", old, new).split("\0") if f]


def ints(text):
    return {int(n) for n in re.findall(r"(?<![\w.])\d{2,7}(?![\w.])", text)}


def unnamed(v):
    """A database value without what only the site shows."""
    if isinstance(v, dict):
        return {k: unnamed(x) for k, x in v.items() if k not in ITEM_NAMES}
    return [unnamed(x) for x in v] if isinstance(v, list) else v


class Upstream:
    """What changed in wowsims/forever between two tags, and whether a spec's run can depend on it.

    Packages: prepped-sim's commands' imports, followed. A changed file outside them (docs, tools, the site) can't
    matter. A class's package (CLASSES) matters to that class, and to another class only through an item, set or
    enchant effect it registers, so when it names one of the spec's IDs or sets, or has an init() (which could change
    anything). Every other one (sim/core, sim/common, encounters, a class package another imports) is shared: it
    matters to every spec. The database: the spec's own items, enchants and sets, and every table that isn't names or icons.
    ui/specs/<class>: the class's presets, gear and rotations."""

    def __init__(self, repo, old, new, sim):
        self.repo, self.old, self.new = repo, old, new
        for tag in (old, new):
            if not git(repo, "tag", "-l", tag).strip():
                git(repo, "fetch", "--quiet", "--depth", "1", "origin", f"refs/tags/{tag}:refs/tags/{tag}")
        self.files = [f for f in changed(repo, old, new) if not NOT_CODE.search(f)]
        roots, self.ui = self.sim_reads(sim)
        self.shared, self.classes = set(), set()
        for ref in (old, new):
            graph = {}
            for path, line in grep(repo, ref, f'"{MODULE}/', "*.go"):
                if NOT_CODE.search(path):
                    continue
                for pkg in re.findall(rf'"{MODULE}/([^"]+)"', line):
                    graph.setdefault(os.path.dirname(path), set()).add(pkg)
            every = self.reach(graph, roots)
            # Shared: all but the class packages, plus any class package imported by something other than sim's
            # register_all.go or its own class (then its code runs for others too), and whatever that imports.
            lent = {p for p in roots if class_of(p)}
            for pkg in every - {"sim"}:
                lent |= {p for p in graph.get(pkg, ()) if class_of(p) and class_of(p) != class_of(pkg)}
            self.shared |= {p for p in every if not class_of(p)} | self.reach(graph, lent)
            self.classes |= every
        self.classes = {p for p in self.classes if class_of(p)} - self.shared
        self.dbs = {}

    @staticmethod
    def reach(graph, roots):
        seen, queue = set(), list(roots)
        while queue:
            pkg = queue.pop()
            if pkg not in seen:
                seen.add(pkg)
                queue += graph.get(pkg, ())
        return seen

    @staticmethod
    def sim_reads(sim):
        """The upstream packages prepped-sim's commands import, and the ui files outside ui/specs its code names."""
        module = re.search(r"^module (\S+)", open(os.path.join(sim, "go.mod")).read(), re.M).group(1)
        roots, ui, seen, queue = set(), set(), set(), list(CMDS)
        while queue:
            pkg = queue.pop()
            if pkg in seen:
                continue
            seen.add(pkg)
            for name in os.listdir(os.path.join(sim, pkg)):
                if name.endswith(".json") or (name.endswith(".go") and not name.endswith("_test.go")):
                    text = open(os.path.join(sim, pkg, name), errors="replace").read()
                    ui |= {p for p in re.findall(r'"(ui/[^"]+)"', text) if not p.startswith("ui/specs/")}
                    if name.endswith(".go"):
                        roots |= set(re.findall(rf'"{MODULE}/([^"]+)"', text))
                        queue += re.findall(rf'"{module}/([^"]+)"', text)
        if "sim" not in roots:
            raise Rerun("prepped-sim no longer imports upstream's sim: skip-specs.py needs updating")
        return roots, ui

    def shared_change(self):
        """A changed file every spec depends on, or None."""
        for f in self.files:
            folder = os.path.dirname(f)
            if f in ("go.mod", "go.sum") or f.startswith("proto/"):
                return f
            if f.startswith(DB):
                if f[len(DB):] in ("db.json", "leftover_db.json", "db.bin", "leftover_db.bin"):
                    # The engine loads the .bin and this reads the .json: they must have changed together.
                    twin = f[:-4] + ".json" if f.endswith(".bin") else f[:-5] + ".bin"
                    if twin not in self.files:
                        return f + f" (without {os.path.basename(twin)})"
                elif f.endswith(".go"):
                    return f
                continue
            if f in self.ui:
                return f
            # A folder under a package is in it: a file it embeds.
            if any(folder == p or (folder.startswith(p + "/") and p != "sim" and not f.endswith(".go"))
                   for p in self.shared):
                return f
        return None

    def show(self, f):
        """f's text at both tags ("" where it doesn't exist)."""
        out = []
        for ref in (self.old, self.new):
            out.append(git(self.repo, "show", f"{ref}:{f}") if git(self.repo, "ls-tree", ref, "--", f) else "")
        return out

    def class_change(self, cls, ids, names):
        """A changed file of a class's package or presets that this class's spec, wearing any of ids, depends on."""
        for f in self.files:
            if f.startswith("ui/specs/"):
                part = f.split("/")
                if part[2] == cls or len(part) == 3 or not self.is_class(part[2]):
                    return f
                continue
            folder = os.path.dirname(f)
            if not any(folder == p or folder.startswith(p + "/") for p in self.classes):
                continue
            if class_of(folder) == cls or not f.endswith(".go"):
                return f
            text = "\n".join(self.show(f))
            if re.search(r"^func init\(\)", text, re.M):
                return f + " (init)"
            hit = sorted(ints(text) & ids) or [n for n in names if f'"{n}"' in text]
            if hit:
                return f"{f} (names {hit[0]})"
        return None

    def is_class(self, name):
        return any(class_of(p) == name for p in self.classes)

    def preset_ids(self, cls):
        """Every number in the class's presets: the EP runs in their gear, which needn't be candidates."""
        return set().union(*(ints(line) for ref in (self.old, self.new)
                             for _, line in grep(self.repo, ref, "[0-9]", f"ui/specs/{cls}/")), set())

    def db(self, ref, name):
        if (ref, name) not in self.dbs:
            self.dbs[ref, name] = json.loads(git(self.repo, "show", f"{ref}:{DB}{name}"))
        return self.dbs[ref, name]

    def spec_items(self, ids):
        """The spec's rows of both databases at each tag, by table and ID."""
        out = []
        for ref in (self.old, self.new):
            rows = {}
            for name in DB_JSON:
                for i in self.db(ref, name).get("items", []):
                    if i.get("id") in ids:
                        rows[name, i["id"]] = unnamed(i)
            out.append(rows)
        return out

    def db_change(self, ids, rows):
        """A database difference the spec can see, or None. rows: spec_items."""
        for name in DB_JSON:
            if DB + name not in self.files:
                continue
            a, b = self.db(self.old, name), self.db(self.new, name)
            for table in sorted((set(a) | set(b)) - DB_NAMES - {"items"}):
                if unnamed(a.get(table)) != unnamed(b.get(table)):
                    return f"{name}: {table}"
        old, new = rows
        for key in sorted(set(old) | set(new)):
            if old.get(key) != new.get(key):
                return f"{key[0]}: item {key[1]}"
        return None


def sim_change(repo, old, new="HEAD"):
    """A changed prepped-sim file that can change results, or None. The pin is left out: the tag has its own check."""
    for f in changed(repo, old, new):
        if f == "UPSTREAM_TAG" or f == ".github/sim-specs.txt" or NOT_CODE.search(f) or f.startswith("docs/"):
            continue
        if f.startswith(".github/") and not SIM_CI.match(f):
            continue
        if f == "go.mod":
            lines = [x for x in git(repo, "diff", "-U0", old, new, "--", f).splitlines()
                     if re.match(r"[+-](?!\+\+|--)", x)]
            if all(PIN.match(x) for x in lines):
                continue
        return f
    return None


MODES = ["", "consumables", "enchants", "raids"]


class Exports:
    """Prepped's exports for a spec at a commit, as run.yml makes them."""

    def __init__(self, repo):
        self.repo, self.dirs, self.tmp = repo, {}, tempfile.TemporaryDirectory()

    def at(self, ref):
        if ref not in self.dirs:
            d = os.path.join(self.tmp.name, ref)
            os.mkdir(d)
            tar = subprocess.Popen(["git", "-C", self.repo, "archive", ref], stdout=subprocess.PIPE)
            ok = subprocess.run(["tar", "x", "-C", d], stdin=tar.stdout).returncode == 0
            tar.stdout.close()
            if tar.wait() or not ok:
                raise Rerun(f"can't check out Prepped {ref[:12]}")
            self.dirs[ref] = d
        return self.dirs[ref]

    def make(self, ref, spec):
        out = []
        for mode in MODES:
            cmd = ["luajit", "tools/sim_export.lua", *spec.split(), *([mode] if mode else [])]
            p = subprocess.run(cmd, cwd=self.at(ref), capture_output=True, timeout=300)
            if p.returncode or not p.stdout.strip():
                raise Rerun(f"Prepped's {mode or 'candidates'} export failed at {ref[:12]}")
            out.append(p.stdout)
        return out


def spec_ids(exports):
    """Every ID and set name in the exports."""
    ids, names = set(), set()

    def walk(v):
        if isinstance(v, dict):
            for k, x in v.items():
                if k.lower() in ("setname", "set") and isinstance(x, str):
                    names.add(x)
                walk(x)
        elif isinstance(v, list):
            for x in v:
                walk(x)
        elif isinstance(v, int) and not isinstance(v, bool):
            ids.add(v)
    for e in exports:
        walk(json.loads(e))
    return ids, names


def last_run(sim, prepped, ref, spec):
    """The Sim-Run record of the run that made the spec's file at ref."""
    key = spec_key(sim, spec)
    path = f"Prepped/data/sim/{key}.lua"
    commit = git(prepped, "log", "-1", "--format=%H", ref, "--", path).strip()
    if not commit:
        raise Rerun("no rankings yet")
    if git(prepped, "rev-parse", f"{commit}:{path}") != git(prepped, "rev-parse", f"{ref}:{path}"):
        raise Rerun("its file isn't its last commit's")
    lines = re.findall(r"^Sim-Run: (\{.*\})\s*$", git(prepped, "show", "-s", "--format=%B", commit), re.M)
    if len(lines) != 1:
        raise Rerun("no record of the run that made its rankings")
    run = json.loads(lines[0])
    if run.get("spec") != spec:
        raise Rerun("its record is another spec's")
    for k in ("upstream", "prepped", "sim", "args"):
        if not run.get(k):
            raise Rerun(f"its record has no {k}")
    return run, git(prepped, "show", f"{ref}:{path}")


def mapped(sim, file, spec):
    """The spec's row in heal/specmap.json or tank/specs.json, or None."""
    rows = json.load(open(os.path.join(sim, file)))["specs"]
    return next((r for r in rows if r["prepped"] == spec), None)


def spec_key(sim, spec):
    """The spec's file name in Prepped, as run.yml's handoff step finds it."""
    for file in ("tank/specs.json", "heal/specmap.json"):
        if key := (mapped(sim, file, spec) or {}).get("key"):
            return key
    return spec.split()[-1]


def line_args(extra):
    args = dict(DEFAULTS)
    for kv in extra.split():
        k, _, v = kv.partition("=")
        args[k] = v
    return args


def decide(spec, extra, o, exports, upstreams, code):
    run, lua = last_run(o.sim, o.prepped, o.ref, spec)
    want, had = line_args(extra), {**DEFAULTS, **{k: str(v) for k, v in run["args"].items()}}
    for k in sorted(set(want) | set(had)):
        if want.get(k) != had.get(k):
            raise Rerun(f"{k} is {want.get(k)}, was {had.get(k)}")
    healer = mapped(o.sim, "heal/specmap.json", spec)
    if not healer and not (re.search(r"^\s*ep = ", lua, re.M) and re.search(r"^\s*setValues = ", lua, re.M)):
        raise Rerun("its last run has no stat weights or set worths")
    if run["sim"] not in code:
        code[run["sim"]] = sim_change(o.sim, run["sim"])
    if code[run["sim"]]:
        raise Rerun(f"prepped-sim changed: {code[run['sim']]}")
    up = None
    if run["upstream"] != o.tag:
        if run["upstream"] not in upstreams:
            upstreams[run["upstream"]] = Upstream(o.upstream, run["upstream"], o.tag, o.sim)
        up = upstreams[run["upstream"]]
        if f := up.shared_change():
            raise Rerun(f"upstream's shared code changed: {f}")
    new = exports.make(o.ref_commit, spec)
    if exports.make(run["prepped"], spec) != new:
        raise Rerun("Prepped's exports changed")
    if up:
        cls = spec.split()[0].lower()
        if not up.is_class(cls):
            raise Rerun(f"upstream has no class package for {cls}")
        ids, names = spec_ids(new)
        ids |= up.preset_ids(cls)
        rows = up.spec_items(ids)
        for r in (*rows[0].values(), *rows[1].values()):
            ids |= {v for k, v in r.items() if k.lower() == "setid" and isinstance(v, int)}
            names |= {v for k, v in r.items() if k.lower() == "setname" and isinstance(v, str)}
        if f := up.class_change(cls, ids, names):
            raise Rerun(f"upstream changed: {f}")
        if f := up.db_change(ids, rows):
            raise Rerun(f"upstream's data changed: {f}")
        return f"nothing it uses changed since its run on {run['upstream']}"
    return f"same inputs as its run on {run['upstream']}"


def main():
    p = argparse.ArgumentParser()
    for a in ("specs", "sim", "prepped", "ref", "upstream", "tag"):
        p.add_argument("--" + a, required=True)
    p.add_argument("--force", default="")
    o = p.parse_args()
    o.ref_commit = git(o.prepped, "rev-parse", o.ref + "^{commit}").strip()
    force = {s.strip() for s in o.force.split(",") if s.strip()}
    exports, upstreams, code = Exports(o.prepped), {}, {}
    for line in open(o.specs):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        spec, _, extra = line.partition("|")
        try:
            if "all" in force or spec in force:
                raise Rerun("forced")
            print("skip", spec, decide(spec, extra, o, exports, upstreams, code), sep="\t")
        except Rerun as e:
            print("run", spec, e, sep="\t")
        except Exception as e:  # anything unforeseen reruns
            print("run", spec, f"couldn't tell ({type(e).__name__}: {str(e)[:100]})".replace("\n", " "), sep="\t")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
