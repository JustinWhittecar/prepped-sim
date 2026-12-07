package main

import "testing"

func TestTheRunnerImageIsGitHubsImageOSAndVersion(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		// GitHub's hosted runners set ImageOS and ImageVersion; RUNNER_IMAGE is not set there.
		{"github", map[string]string{"ImageOS": "ubuntu24", "ImageVersion": "20261130.1.0"}, "ubuntu24 20261130.1.0"},
		{"os only", map[string]string{"ImageOS": "ubuntu24"}, "ubuntu24"},
		{"off github", map[string]string{}, "local"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runnerImage(func(k string) string { return c.env[k] }); got != c.want {
				t.Errorf("runnerImage = %q, want %q", got, c.want)
			}
		})
	}
}
