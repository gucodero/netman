package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/gucodero/netman/internal/dev"
	"github.com/gucodero/netman/internal/project"
)

// runInit is netman init [-dir d] [module]: it writes a new application.
func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("netman init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the directory of the application; it may not exist")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: netman init [-dir d] [module path]\n\nWrites a new application: go.mod if there is none (then the module path is\nneeded), main.go, newman.yaml, a first controller, a test and AGENTS.md.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := project.Init(ctx, project.Options{Dir: *dir, Module: fs.Arg(0), Log: stderr}); err != nil {
		fmt.Fprintln(stderr, "netman:", strings.TrimPrefix(err.Error(), "netman: "))
		return 1
	}
	cd := ""
	if *dir != "." {
		cd = "cd " + *dir + " && "
	}
	fmt.Fprintf(stdout, "\nReady. Serve it with\n\n\t%sgo run github.com/gucodero/netman/cmd/netman dev\n\nand try curl localhost:8080/hello/world\n", cd)
	return 0
}

// runDev is netman dev [-addr a] [-tags t] [patterns] [-- args]: it serves
// the application and restarts it on every change.
func runDev(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("netman dev", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "", "the address to serve on; \"\" is :$PORT, or :8080 without $PORT")
	tags := fs.String("tags", "", "build tags, comma separated, added to those of GOFLAGS")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: netman dev [-addr a] [-tags t] [packages] [-- arguments of the application]\n\nServes the application of the current directory and restarts it on every\nchange, keeping the socket open so that requests wait meanwhile.")
		fs.PrintDefaults()
	}
	var appArgs []string
	for i, a := range args {
		if a == "--" {
			args, appArgs = args[:i], args[i+1:]
			break
		}
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "netman:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o := dev.Options{Dir: cwd, Patterns: fs.Args(), Addr: *addr, Args: appArgs, Log: stderr, Stdout: os.Stdout, Stderr: os.Stderr}
	for t := range strings.SplitSeq(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			o.Tags = append(o.Tags, t)
		}
	}
	if err := dev.Run(ctx, o); err != nil {
		fmt.Fprintln(stderr, "netman:", strings.TrimPrefix(err.Error(), "netman: "))
		return 1
	}
	return 0
}
