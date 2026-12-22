package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestMain can run the command itself, so that tests can start it as a process.
func TestMain(m *testing.M) {
	if os.Getenv("ROCKETCAST_TEST_COMMAND") != "" {
		main()
	}
	os.Exit(m.Run())
}

func TestPipedPage(t *testing.T) {
	if _, err := os.Stat("/dev/stdout"); err != nil {
		t.Skip(err)
	}
	command := exec.Command(os.Args[0], "-o", "/dev/stdout", "../samples/first.replay")
	command.Env = append(os.Environ(), "ROCKETCAST_TEST_COMMAND=1")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("%v: %s", err, &stderr)
	}
	page := strings.TrimSpace(stdout.String())
	if !strings.HasPrefix(page, "<!DOCTYPE html>") || !strings.HasSuffix(page, "</html>") {
		t.Errorf("got more than the page: %.40q ... %q", page, page[strings.LastIndex(page, "\n")+1:])
	}
	if want := "Wrote /dev/stdout\n"; stderr.String() != want {
		t.Errorf("got message %q, want %q", &stderr, want)
	}
}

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
		{name: "default name", args: []string{first}, output: "first.html", stderr: "Wrote first.html\n"},
		{name: "chosen name", args: []string{"-o", "match.html", first}, output: "match.html", stderr: "Wrote match.html\n"},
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

			var stderr bytes.Buffer
			if code := run(tt.args, &stderr); code != tt.code {
				t.Errorf("got exit code %d, want %d: %s", code, tt.code, &stderr)
			}
			if !strings.Contains(stderr.String(), tt.stderr) {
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
		{name: "link to a missing page", link: true, want: "new page"},
		{name: "link to a missing page fails", link: true, err: full},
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
				links := t.TempDir()
				output = filepath.Join(links, "link.html")
				target, err := filepath.EvalSymlinks(directory)
				if err != nil {
					t.Fatal(err)
				}
				if links, err = filepath.EvalSymlinks(links); err != nil {
					t.Fatal(err)
				}
				if target, err = filepath.Rel(links, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(target, "match.html"), output); err != nil {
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
