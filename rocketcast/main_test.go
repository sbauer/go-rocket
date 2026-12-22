package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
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

func TestReplaceFile(t *testing.T) {
	full := errors.New("disk full")
	for _, tt := range []struct {
		name     string
		previous string
		mode     os.FileMode
		link     bool
		err      error
		want     string
	}{
		{name: "new page", want: "new page"},
		{name: "new page fails", err: full},
		{name: "existing page", previous: "old page", mode: 0o600, want: "new page"},
		{name: "existing page fails", previous: "old page", mode: 0o644, err: full, want: "old page"},
		{name: "link", previous: "old page", mode: 0o644, link: true, want: "new page"},
		{name: "link fails", previous: "old page", mode: 0o644, link: true, err: full, want: "old page"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			directory := t.TempDir()
			name := filepath.Join(directory, "match.html")
			output := name
			if tt.previous != "" {
				if err := os.WriteFile(name, []byte(tt.previous), tt.mode); err != nil {
					t.Fatal(err)
				}
			}
			if tt.link {
				output = filepath.Join(t.TempDir(), "link.html")
				if err := os.Symlink(name, output); err != nil {
					t.Skip(err)
				}
			}

			err := replaceFile(output, func(w io.Writer) error {
				if _, err := io.WriteString(w, "new "); err != nil || tt.err != nil {
					return errors.Join(err, tt.err)
				}
				_, err := io.WriteString(w, "page")
				return err
			})
			if !errors.Is(err, tt.err) {
				t.Errorf("got error %v, want %v", err, tt.err)
			}
			content, err := os.ReadFile(name)
			if string(content) != tt.want || err != nil && tt.want != "" {
				t.Errorf("got page %q (%v), want %q", content, err, tt.want)
			}
			if info, err := os.Stat(name); err == nil && tt.mode != 0 && runtime.GOOS != "windows" && info.Mode() != tt.mode {
				t.Errorf("got mode %v, want %v", info.Mode(), tt.mode)
			}
			if tt.link {
				if _, err := os.Readlink(output); err != nil {
					t.Errorf("the link was replaced: %v", err)
				}
			}
			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() != "match.html" {
					t.Errorf("left %s behind", entry.Name())
				}
			}
		})
	}
}
