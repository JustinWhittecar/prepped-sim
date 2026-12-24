#!/usr/bin/env python3
"""Tests skip-specs.py on small made-up repos: python3 .github/scripts/skip-specs_test.py. Needs git and luajit."""
import json
import os
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
SPEC, OTHER = "Mage FIRE", "Rogue COMBAT"
fails = 0


def git(d, *a):
    return subprocess.run(["git", "-C", d, "-c", "user.name=t", "-c", "user.email=t@t", *a], check=True,
                          capture_output=True, text=True).stdout.strip()


def commit(d, files, msg="x", tag=None):
    for p, text in files.items():
        p = os.path.join(d, p)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)
    git(d, "add", "-A")
    git(d, "commit", "-qm", msg, "--allow-empty")
    if tag:
        git(d, "tag", tag)
    return git(d, "rev-parse", "HEAD")


U = "github.com/wowsims/forever"
DB = {"items": [{"id": 1001, "icon": "a", "ilvl": 60, "setId": 77, "setName": "Robes"}, {"id": 2002, "ilvl": 60}],
      "enchants": [{"effectId": 5}], "zones": [1]}


def go(pkg, *imports, body=""):
    return f"package {pkg}\n" + "".join(f'import _ "{U}/{i}"\n' for i in imports) + body


def upstream(d):
    commit(d, {
        "go.mod": f"module {U}\n", "proto/api.proto": "a",
        "sim/register_all.go": go("sim", "sim/mage", "sim/rogue", "sim/common"),
        "sim/core/a.go": go("core"), "sim/core/a_test.go": "x", "sim/core/names.json": "{}",
        "sim/common/items.go": go("common", "sim/core"),
        "sim/mage/m.go": go("mage", "sim/core"), "sim/rogue/r.go": go("rogue", "sim/core"),
        "sim/web/w.go": go("web", "sim/core"), "tools/t.go": go("tools"), "ui/features/x.ts": "x",
        "ui/specs/mage/p.json": '{"id": 3003}', "ui/specs/rogue/p.json": "{}",
        "assets/database/loader.go": go("database"), "assets/database/db.json": json.dumps(DB),
        "assets/database/db.bin": "0", "assets/database/leftover_db.json": '{"items": [{"id": 3003, "ilvl": 1}]}',
        "assets/database/leftover_db.bin": "0"}, tag="v1.0.1")


def setup(root):
    sim, up, prep = (os.path.join(root, n) for n in ("sim", "up", "prep"))
    for d in (sim, up, prep):
        subprocess.run(["git", "init", "-q", "-b", "main", d], check=True)
    upstream(up)
    cmd = f'package main\nimport _ "{U}/sim"\nimport _ "{U}/assets/database"\nimport _ "example/psim/search"\n'
    s = commit(sim, {"go.mod": f"module example/psim\nrequire {U} v1.0.1\n", "UPSTREAM_TAG": "v1.0.1\n",
                     "cmd/prepped-sim/main.go": cmd, "cmd/ep/main.go": cmd, "cmd/worth/main.go": cmd,
                     "search/s.go": f'package search\nimport _ "{U}/sim/core"\n', "docs/SPEC.md": "x",
                     ".github/workflows/run.yml": "x", ".github/workflows/test.yml": "x",
                     "tank/specs.json": '{"specs": []}', "heal/specmap.json": '{"specs": []}'})
    export = ('local c = arg[1]\nlocal f = assert(io.open("Prepped/data/" .. c .. ".txt")):read("*a")\n'
              'io.write(\'[{"id":\' .. (c == "Mage" and 1001 or 2002) .. \',"note":"\' .. f:gsub("%s", "") .. \'"}]\')\n')
    p = commit(prep, {"tools/sim_export.lua": export, "Prepped/data/Mage.txt": "m", "Prepped/data/Rogue.txt": "r"})
    record(prep, s, p)
    return sim, up, prep


def record(prep, s, p, spec=SPEC, lua="  ep = { 1 },\n  setValues = {\n", **args):
    run = {"spec": spec, "upstream": "v1.0.1", "sim": s, "prepped": p, "args": {
        "k": "5", "exhaustive": "true", "rows": "15", "row_items": "full", "exhaustive_slots": "0",
        "exhaustive_chunk": "1024", "ep_preset": "", **args}}
    commit(prep, {"Prepped/data/sim/FIRE.lua": lua}, f"Sim rankings\n\nSim-Run: {json.dumps(run)}\nCo-Authored-By: x")


def check(name, want, change=None, line=SPEC + "|exhaustive=true", tag="v1.0.1", force=""):
    """change(sim, up, prep) after the recorded run; want: "skip", or "run" and a piece of the reason."""
    global fails
    with tempfile.TemporaryDirectory() as root:
        dirs = setup(root)
        if change:
            tag = change(*dirs) or tag
        specs = os.path.join(root, "specs")
        with open(specs, "w") as f:
            f.write(f"# a comment\n\n{line}\n")
        p = subprocess.run([sys.executable, os.path.join(HERE, "skip-specs.py"), "--specs", specs, "--sim", dirs[0],
                            "--prepped", dirs[2], "--ref", "main", "--upstream", dirs[1], "--tag", tag, "--force", force],
                           capture_output=True, text=True)
        out = p.stdout.strip().split("\t")
        ok = p.returncode == 0 and len(out) == 3 and (out[0] == "skip" if want == "skip" else
                                                      out[0] == "run" and want in out[2])
        print("ok:" if ok else "FAIL:", name, "" if ok else f"(want {want!r}, got {p.stdout!r} {p.stderr!r})")
        fails += not ok


def up(files):
    def f(_, u, __):
        commit(u, files, tag="v1.0.2")
        return "v1.0.2"
    return f


def db(**items):
    d = json.loads(json.dumps(DB))
    d.update(items)
    return up({"assets/database/db.json": json.dumps(d), "assets/database/db.bin": "1"})


def in_repo(i, files):
    return lambda *d: commit(d[i], files) and None


check("nothing changed", "skip")
check("forced", "forced", force=OTHER + ", " + SPEC)
check("everything forced", "forced", force="all")
check("another spec forced", "skip", force=OTHER)
check("no record", "no record", in_repo(2, {"Prepped/data/sim/FIRE.lua": "edited by hand ep = setValues = "}))
check("no rankings", "no rankings", line="Mage FROST")
check("other arguments", "rows is 20", line=SPEC + "|exhaustive=true rows=20")
check("a new argument", "warm", line=SPEC + "|exhaustive=true warm=true")
check("no stat weights last time", "no stat weights",
      lambda s, u, p: record(p, git(s, "rev-parse", "HEAD"), git(p, "rev-parse", "HEAD~1"), lua="cases = {}\n"))
check("a run on an unknown prepped-sim commit", "git diff failed", lambda s, u, p: record(
    p, "0" * 40, git(p, "rev-parse", "HEAD~1"), lua="  ep = { 2 },\n  setValues = {\n"))
# prepped-sim
check("search code", "prepped-sim changed: search/s.go", in_repo(0, {"search/s.go": "package search\n"}))
check("run.yml", "run.yml", in_repo(0, {".github/workflows/run.yml": "y"}))
check("docs, tests, other workflows", "skip",
      in_repo(0, {"docs/SPEC.md": "y", "search/s_test.go": "y", ".github/workflows/test.yml": "y"}))
check("the pin alone", "skip", in_repo(0, {"UPSTREAM_TAG": "v1.0.2\n", "go.mod": f"module example/psim\nrequire {U} v1.0.2\n"}))
check("go.mod beyond the pin", "go.mod", in_repo(0, {"go.mod": f"module example/psim\nrequire {U} v1.0.1\nrequire x v1\n"}))
# Prepped's exports
check("this class's export", "exports changed", in_repo(2, {"Prepped/data/Mage.txt": "m2"}))
check("another class's export", "skip", in_repo(2, {"Prepped/data/Rogue.txt": "r2"}))
check("a failing export", "export failed", in_repo(2, {"tools/sim_export.lua": "error('x')"}))
# upstream
check("a new tag, nothing in it", "skip", up({}))
check("docs, tools, the site, another command, tests", "skip", up({
    "README.md": "x", "tools/t.go": "y", "ui/features/x.ts": "y", "sim/web/w.go": "y", "sim/core/a_test.go": "y",
    "sim/mage/TestMage.results": "y"}))
for f in ("go.mod", "proto/api.proto", "sim/core/a.go", "sim/core/names.json", "sim/common/items.go", "sim/register_all.go",
          "assets/database/loader.go"):
    check("shared: " + f, "shared code changed: " + f, up({f: go("x") + "// y\n"}))
check("the .bin without its .json", "without db.json", up({"assets/database/db.bin": "1"}))
check("its class's code", "sim/mage/m.go", up({"sim/mage/m.go": go("mage", "sim/core") + "// y\n"}))
check("its class's presets", "ui/specs/mage/p.json", up({"ui/specs/mage/p.json": "{}"}))
check("another class's code and presets", "skip", up({"sim/rogue/r.go": go("rogue", "sim/core") + "// 9999\n", "ui/specs/rogue/p.json": "[]"}))
check("another class's effect on its item", "names 1001", up({"sim/rogue/r.go": go("rogue", "sim/core", body="var _ = f(1001)\n")}))
check("another class's code naming its set", "names Robes", up({"sim/rogue/r.go": go("rogue", "sim/core", body='var _ = f("Robes")\n')}))
check("an effect removed", "names 1001", lambda s, u, p: (
    commit(u, {"sim/rogue/r.go": go("rogue", "sim/core", body="var _ = f(1001)\n")}), git(u, "tag", "-f", "v1.0.1"),
    commit(u, {"sim/rogue/r.go": go("rogue", "sim/core")}, tag="v1.0.2"), "v1.0.2")[-1])
check("another class's init()", "(init)", up({"sim/rogue/r.go": go("rogue", "sim/core", body="func init() {}\n")}))
check("another class's package it now imports", "shared code changed: sim/", up({
    "sim/common/items.go": go("common", "sim/core", "sim/rogue"), "sim/rogue/r.go": go("rogue") + "// y\n"}))
check("a class nobody knew", "shared code changed: sim/", up({
    "sim/register_all.go": go("sim", "sim/mage", "sim/rogue", "sim/common", "sim/monk"), "sim/monk/m.go": go("monk")}))
check("its item's stats", "item 1001", db(items=[{**DB["items"][0], "ilvl": 61}, DB["items"][1]]))
check("its item gone", "item 1001", db(items=DB["items"][1:]))
check("its item's icon, another item, zones", "skip",
      db(items=[{**DB["items"][0], "icon": "b"}, {"id": 2002, "ilvl": 61}, {"id": 2003}], zones=[2]))
check("the enchants", "db.json: enchants", db(enchants=[]))
check("a table nobody knew", "db.json: procs", db(procs=[1]))
check("its preset gear, not a candidate", "item 3003", up({
    "assets/database/leftover_db.json": '{"items": [{"id": 3003, "ilvl": 2}]}', "assets/database/leftover_db.bin": "1"}))

print("all passed" if not fails else f"{fails} failed")
sys.exit(bool(fails))
