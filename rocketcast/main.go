// Rocketcast turns a Rocket League replay into a web page that plays the match.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sbauer/go-rocket/parsers"
	"github.com/sbauer/go-rocket/rocketcast/internal/page"
	"github.com/sbauer/go-rocket/rocketcast/internal/timeline"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run writes all messages to stderr, because the page can go to stdout.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("rocketcast", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("o", "", "write the page to `file` (default: the replay's name with .html, in the current directory)")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: rocketcast [-o file] match.replay")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}

	input := flags.Arg(0)
	name := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	if *output == "" {
		*output = name + ".html"
	}
	if err := convert(input, *output, name); err != nil {
		fmt.Fprintln(stderr, "rocketcast:", err)
		return 1
	}
	fmt.Fprintln(stderr, "Wrote", *output)
	return 0
}

// convert leaves an existing page alone unless the whole new page can be written.
func convert(input, output, title string) error {
	if in, err := os.Stat(input); err == nil {
		if out, err := os.Stat(output); err == nil && os.SameFile(in, out) {
			return fmt.Errorf("the page would overwrite the replay %s", input)
		}
	}
	replay, err := parsers.ParseFile(input, parsers.ParseOptions{DecodeNetwork: true})
	if err != nil {
		return fmt.Errorf("read %s: %w", input, err)
	}
	match, err := timeline.Build(replay)
	if err != nil {
		return fmt.Errorf("%s: %w", input, err)
	}
	return replaceFile(output, func(w io.Writer) error {
		return page.Write(w, title, match)
	})
}

// replaceFile creates a file or replaces its content. If that fails, an
// existing file keeps its content.
func replaceFile(name string, write func(io.Writer) error) (err error) {
	previous, err := os.Stat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // The file can exist, and could even be the replay.
	}
	exists := err == nil
	if exists {
		// This fails for directories and for files that must not be changed.
		file, err := os.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		opened, err := file.Stat()
		if err != nil {
			file.Close()
			return err
		}
		if stdout, err := os.Stdout.Stat(); err == nil && os.SameFile(opened, stdout) {
			file.Close()
			return write(os.Stdout)
		}
		// Devices and pipes cannot be replaced, and neither can names such as
		// /dev/fd/3, which open another file.
		if !previous.Mode().IsRegular() || !os.SameFile(previous, opened) {
			return writeAndClose(file, write)
		}
		file.Close()
	}
	// Replace the page itself, not a link to it.
	if name, err = followLinks(name); err != nil {
		return err
	}

	// Only a file in the same directory is sure to be renamed in one step.
	temporary := filepath.Join(filepath.Dir(name), fmt.Sprintf(".rocketcast-%d.tmp", os.Getpid()))
	file, err := os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(temporary)
		}
	}()
	if err := writeAndClose(file, write); err != nil {
		return err
	}
	if exists {
		if err := os.Chmod(temporary, previous.Mode().Perm()); err != nil {
			return err
		}
	}
	return os.Rename(temporary, name)
}

// followLinks returns the path of the file that a name leads to, which does not
// have to exist. Directories are resolved before the ".." after them, because
// the parent of a linked directory is not where the link is.
func followLinks(name string) (string, error) {
	for {
		resolved, err := filepath.EvalSymlinks(name)
		if !errors.Is(err, fs.ErrNotExist) {
			return resolved, err
		}
		directory, file := filepath.Split(name)
		if directory == "" {
			directory = "."
		}
		if directory, err = filepath.EvalSymlinks(directory); err != nil {
			return "", err
		}
		name = filepath.Join(directory, file)
		target, err := os.Readlink(name)
		if err != nil {
			return name, nil // Nothing has this name yet.
		}
		if !filepath.IsAbs(target) {
			target = directory + string(filepath.Separator) + target
		}
		name = target
	}
}

func writeAndClose(file *os.File, write func(io.Writer) error) error {
	err := write(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}
