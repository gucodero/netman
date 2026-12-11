package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/gucodero/netman/internal/mcpbin"
	"github.com/gucodero/netman/internal/mcpdev"
)

const mcpUsage = `usage: netman mcp init ./cmd/mcp
       netman mcp generate [-check] [directory]
       netman mcp inspect [directory]
       netman mcp dev [-C dir]
`

func runMCP(cwd string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, mcpUsage)
		return 0
	}
	fs := flag.NewFlagSet("netman mcp "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, mcpUsage) }
	var err error
	switch args[0] {
	case "dev":
		dir := fs.String("C", ".", "directory in the application module")
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if *dir == "" || fs.NArg() != 0 {
			fs.Usage()
			return 2
		}
		if !filepath.IsAbs(*dir) {
			*dir = filepath.Join(cwd, *dir)
		}
		// This command owns the process. Keep all Go subprocesses offline,
		// inside this module's workspace and in read-only module mode.
		for key, value := range map[string]string{
			"GOWORK": "off", "GOPROXY": "off", "GOSUMDB": "off",
			"GOTOOLCHAIN": "local", "GOFLAGS": "-mod=readonly",
			"GONOPROXY": "none", "GOVCS": "*:off",
			"GOPACKAGESDRIVER": "off",
		} {
			if err := os.Setenv(key, value); err != nil {
				return fail(stderr, err)
			}
		}
		ctx, stop := signalContext()
		defer stop()
		err = mcpdev.Serve(ctx, *dir, os.Stdin, stdout, stderr)
	case "init":
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if fs.NArg() != 1 {
			fs.Usage()
			return 2
		}
		ctx, stop := signalContext()
		defer stop()
		err = mcpbin.InitOwn(ctx, cwd, fs.Arg(0))
	case "generate", "inspect":
		var check bool
		if args[0] == "generate" {
			fs.BoolVar(&check, "check", false, "check the generated files without writing")
		}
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
		ctx, stop := signalContext()
		defer stop()
		err = mcpbin.GenerateOwn(ctx, cwd, dir, check, args[0] == "inspect", stdout, stderr)
	default:
		fmt.Fprintf(stderr, "netman: unknown mcp command %q\n", args[0])
		fs.Usage()
		return 2
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}
