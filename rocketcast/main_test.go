package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	samples, err := filepath.Abs("../samples")
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(samples, "first.replay")
	replay, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		args   []string
		code   int
		output string // The only new file, if any.
		stderr string
	}{
		{name: "default name", args: []string{first}, output: "first.html"},
		{name: "chosen name", args: []string{"-o", "match.html", first}, output: "match.html"},
		{name: "no arguments", code: 2, stderr: "Usage: rocketcast"},
		{name: "two replays", args: []string{first, first}, code: 2, stderr: "Usage: rocketcast"},
		{name: "help", args: []string{"-h"}, stderr: "Usage: rocketcast"},
		{name: "missing replay", args: []string{"missing.replay"}, code: 1, stderr: "missing.replay"},
		{name: "not a replay", args: []string{"copy.txt"}, code: 1, stderr: "read copy.txt"},
		{
			name: "no frames", args: []string{filepath.Join(samples, "boxcars", "no-frames.replay")},
			code: 1, stderr: "replay contains no movement data",
		},
		{name: "same file", args: []string{"-o", "copy.replay", "copy.replay"}, code: 1, stderr: "overwrite the replay"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			directory := t.TempDir()
			for name, content := range map[string][]byte{"copy.replay": replay, "copy.txt": []byte("not a replay")} {
				if err := os.WriteFile(filepath.Join(directory, name), content, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			previous, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(directory); err != nil {
				t.Fatal(err)
			}
			defer os.Chdir(previous)

			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("got exit code %d, want %d: %s", code, tt.code, &stderr)
			}
			if !strings.Contains(stderr.String(), tt.stderr) || tt.stderr == "" && stderr.Len() > 0 {
				t.Errorf("got error %q, want %q", &stderr, tt.stderr)
			}
			var created []string
			entries, err := os.ReadDir(".")
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), "copy.") {
					created = append(created, entry.Name())
				}
			}
			if got := strings.Join(created, " "); got != tt.output {
				t.Errorf("created %q, want %q", got, tt.output)
			}
			if tt.output != "" && !strings.Contains(stdout.String(), tt.output) {
				t.Errorf("got output %q, want the name of the page", &stdout)
			}
			if content, err := os.ReadFile("copy.replay"); err != nil || !bytes.Equal(content, replay) {
				t.Error("the replay changed")
			}
		})
	}
}
