package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/pipeline"
)

func runCatalog(cwd string, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("netman catalog", flag.ContinueOnError)
	fs.SetOutput(stderr)
	md := fs.Bool("md", false, "write Markdown instead of JSONL")
	check := fs.Bool("check", false, "write nothing; exit 1 if the catalog is missing or out of date")
	out := fs.String("out", "", "output file, relative to the current directory; default is catalog.jsonl (catalog.md with -md) at the module root")
	tags := fs.String("tags", "", "build tags, comma separated, added to those of GOFLAGS")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: netman catalog [-md] [-check] [-out file] [-tags t] [packages]")
		fs.PrintDefaults()
	}
	if status, done := parse(fs, args); done {
		return status
	}
	patterns := fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	result, err := pipeline.BuildCatalog(context.Background(), pipeline.Config{Dir: cwd, Patterns: patterns, Tags: splitTags(*tags)})
	if err != nil {
		return fail(stderr, err)
	}
	if len(result.Diagnostics) > 0 {
		fmt.Fprintln(stderr, result.Diagnostics.Format(cwd))
	}
	if result.Diagnostics.HasErrors() {
		return 1
	}
	var contents []byte
	name := "catalog.jsonl"
	if *md {
		name, contents = "catalog.md", result.Pieces.Markdown()
	} else {
		contents, err = result.Pieces.JSONL()
		if err != nil {
			return fail(stderr, err)
		}
	}
	path := *out
	switch {
	case path == "":
		path = filepath.Join(result.Root, name)
	case !filepath.IsAbs(path):
		path = filepath.Join(cwd, path)
	}
	files := gen.Result{Files: []gen.File{{Path: path, Source: contents}}}
	if *check {
		statuses, err := files.Check()
		if err != nil {
			return fail(stderr, err)
		}
		if status := statuses[0].Status; status != gen.UpToDate {
			return fail(stderr, fmt.Errorf("%s is %s; rerun catalog with the same options and without -check", path, status))
		}
		return 0
	}
	if err := files.Write(); err != nil {
		return fail(stderr, err)
	}
	return 0
}
