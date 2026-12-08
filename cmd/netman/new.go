package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/gucodero/netman/internal/project"
)

const newUsage = `usage: netman new feature [-dry-run] <feature>
       netman new usecase [-dry-run] <feature> <Name>
       netman new repository [-dry-run] --source postgres,http,cache,local <feature> <Name>
       netman new controller [-dry-run] <feature> <Name>
       netman new mcp [-dry-run] <feature> <Name>

Create a feature skeleton or add a piece and regenerate the application.
Use -dry-run to print the plan without writing files or generating code.
`

func runNew(cwd string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, newUsage)
		return 2
	}
	kind := args[0]
	switch kind {
	case "-h", "-help", "--help", "--h":
		fmt.Fprint(stderr, newUsage)
		return 0
	case "feature", "usecase", "repository", "controller", "mcp":
	default:
		fmt.Fprintf(stderr, "netman: unknown new command %q\n%s", kind, newUsage)
		return 2
	}
	fs := flag.NewFlagSet("netman new "+kind, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, newUsage) }
	dryRun := fs.Bool("dry-run", false, "print the plan without writing files")
	var source *string
	if kind == "repository" {
		source = fs.String("source", "", "ordered comma-separated list of postgres,http,cache,local")
	}
	if status, done := parse(fs, args[1:]); done {
		return status
	}
	count := 2
	if kind == "feature" {
		count = 1
	}
	if fs.NArg() != count {
		fs.Usage()
		return 2
	}
	r := project.NewRequest{Kind: kind, Feature: fs.Arg(0), Name: fs.Arg(1)}
	if source != nil && *source != "" {
		r.Sources = strings.Split(*source, ",")
	}
	if err := r.Validate(); err != nil {
		fmt.Fprintf(stderr, "netman: %s\n", err)
		return 2
	}
	ctx, stop := signalContext()
	defer stop()
	if err := project.New(ctx, cwd, r, *dryRun, stdout, stderr); err != nil {
		return fail(stderr, err)
	}
	return 0
}
