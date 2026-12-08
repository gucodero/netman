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
       netman mcp init -remote [-manifest file] [-local] ./cmd/mcp
       netman mcp generate [-check] [directory]
       netman mcp generate -remote [-local] [-check] [directory]
       netman mcp inspect [directory]
       netman mcp dev [-C dir]
       netman mcp gateway init <directory>
       netman mcp gateway generate [-check] [directory]
`

func runMCP(cwd string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, mcpUsage)
		return 0
	}
	if args[0] == "gateway" {
		return runMCPGateway(cwd, args[1:], stderr)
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
		remote := fs.Bool("remote", false, "compile a pinned HTTP manifest")
		local := fs.Bool("local", false, "include local MCP structs")
		manifest := fs.String("manifest", "cmd/server/mcp.json", "local mcp.json to pin")
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if *manifest == "" || fs.NArg() != 1 {
			fs.Usage()
			return 2
		}
		manifestSet := false
		fs.Visit(func(f *flag.Flag) { manifestSet = manifestSet || f.Name == "manifest" })
		if *remote {
			err = mcpbin.Init(cwd, fs.Arg(0), *manifest, *local)
		} else if *local || manifestSet {
			err = fmt.Errorf("-local and -manifest require -remote")
		} else {
			err = mcpbin.InitOwn(cwd, fs.Arg(0))
		}
	case "generate", "inspect":
		var remote, local, check bool
		if args[0] == "generate" {
			fs.BoolVar(&remote, "remote", false, "compile a pinned HTTP manifest")
			fs.BoolVar(&local, "local", false, "include local MCP structs")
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
		if remote {
			err = mcpbin.Generate(cwd, dir, check, local)
		} else if local {
			err = fmt.Errorf("-local requires -remote; add -remote to the //go:generate directive")
		} else {
			ctx, stop := signalContext()
			defer stop()
			err = mcpbin.GenerateOwn(ctx, cwd, dir, check, args[0] == "inspect", stdout, stderr)
		}
	default:
		fs.Usage()
		return 2
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}

func runMCPGateway(cwd string, args []string, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stderr, mcpUsage)
		return 0
	}
	fs := flag.NewFlagSet("netman mcp gateway "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, mcpUsage) }
	var err error
	switch args[0] {
	case "init":
		if status, done := parse(fs, args[1:]); done {
			return status
		}
		if fs.NArg() != 1 {
			fs.Usage()
			return 2
		}
		err = mcpbin.InitGateway(cwd, fs.Arg(0))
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
		err = mcpbin.GenerateGateway(cwd, dir, *check)
	default:
		fs.Usage()
		return 2
	}
	if err != nil {
		return fail(stderr, err)
	}
	return 0
}
