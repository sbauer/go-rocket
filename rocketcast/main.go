// Rocketcast turns a Rocket League replay into a web page that plays the match.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sbauer/go-rocket/parsers"
	"github.com/sbauer/go-rocket/rocketcast/internal/page"
	"github.com/sbauer/go-rocket/rocketcast/internal/timeline"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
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
	fmt.Fprintln(stdout, "Wrote", *output)
	return 0
}

// convert writes nothing unless the whole page can be created.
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
	var html bytes.Buffer
	if err := page.Write(&html, title, match); err != nil {
		return err
	}
	return os.WriteFile(output, html.Bytes(), 0o644)
}
