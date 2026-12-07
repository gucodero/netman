package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/gucodero/netman/internal/mcpbin"
)

const mcpUsage = `usage: netman mcp init [-manifest file] ./cmd/mcp
       netman mcp generate [-check] [directory]
`

func runMCP(cwd string, args []string, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, mcpUsage)
		return 0
	}
	fs := flag.NewFlagSet("netman mcp "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, mcpUsage) }
	var err error
	switch args[0] {
	case "init":
		manifest := fs.String("manifest", "cmd/server/mcp.json", "local mcp.json to pin")
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if *manifest == "" || fs.NArg() != 1 {
			fs.Usage()
			return 2
		}
		err = mcpbin.Init(cwd, fs.Arg(0), *manifest)
	case "generate":
		check := fs.Bool("check", false, "check the generated file without writing")
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if fs.NArg() > 1 {
			fs.Usage()
			return 2
		}
		dir := "."
		if fs.NArg() == 1 {
			dir = fs.Arg(0)
		}
		err = mcpbin.Generate(cwd, dir, *check)
	default:
		fs.Usage()
		return 2
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}
