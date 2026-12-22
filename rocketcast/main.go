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
		return err
	}
	exists := err == nil
	if target, err := os.Readlink(name); err == nil && !exists {
		// Create the page that the link points to.
		if !filepath.IsAbs(target) {
			directory, err := filepath.EvalSymlinks(filepath.Dir(name))
			if err != nil {
				return err
			}
			target = filepath.Join(directory, target)
		}
		return replaceFile(target, write)
	}
	if exists {
		// This fails for directories and for files that must not be changed.
		file, err := os.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		if !previous.Mode().IsRegular() {
			// Devices and pipes, such as /dev/stdout, cannot be replaced.
			return writeAndClose(file, write)
		}
		file.Close()
		// Replace the page itself, not a link to it.
		if name, err = filepath.EvalSymlinks(name); err != nil {
			return err
		}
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

func writeAndClose(file *os.File, write func(io.Writer) error) error {
	err := write(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}
