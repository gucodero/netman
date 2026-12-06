// Command netman generates the code of a netman application: it runs
// tagman, newman and the generator of netman, in that order, and writes
// their files only if all of them succeed and the result compiles.
//
// Usage:
//
//	//go:generate go run github.com/gucodero/netman/cmd/netman ./...
//
// netman generate [flags] [packages] is the same. Other commands:
//
//	netman init [-dir d] [module]   write a new application
//	netman dev [-addr a] [-tags t] [packages] [-- args]
//	                                serve it and restart it on every change
//
// Flags of generate:
//
//	-tags     build tags, comma separated, added to those of GOFLAGS
//	-dry-run  print the generated files instead of writing them
//	-check    write nothing; exit 1 if a generated file is missing, out of
//	          date or stale (for CI)
//	-json     print the result as JSON on stdout instead of text on stderr
//	-inspect  like -json, and describe the routes and the programs of newman
//	          and tagman behind them
//	-explain  print what a diagnostic code means, such as NT201, and exit
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/diag"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "netman:", err)
		os.Exit(1)
	}
	os.Exit(run(cwd, os.Args[1:], os.Stdout, os.Stderr))
}

// jsonVersion is the version of the JSON of -json and -inspect. It goes up
// when a change can break whoever reads it: a field that is removed or
// renamed, or that changes its type or its meaning, or other values of the
// status of a file. A new field does not change it. The Program of newman
// and the one of tagman, in program, follow the versions of their modules.
// The README states it, and TestJSONShape tells when the shape changes.
const jsonVersion = 1

// The status of a file when netman writes: these, or gen.UpToDate. With
// -check it is a gen.Status.
const (
	statusWritten = "written"
	statusRemoved = "removed"
)

type fileOutcome struct {
	File   string `json:"file"`
	Status string `json:"status"`
}

type jsonOutcome struct {
	Version     int             `json:"version"`
	OK          bool            `json:"ok"`
	Error       string          `json:"error,omitempty"`
	Diagnostics gen.Diagnostics `json:"diagnostics"`
	Files       []fileOutcome   `json:"files,omitempty"`
	Program     *gen.Program    `json:"program,omitempty"`
}

// run is netman with its arguments, in the directory cwd: the one of the
// package of main of the application.
func run(cwd string, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "init":
			return runInit(cwd, args[1:], stdout, stderr)
		case "dev":
			return runDev(cwd, args[1:], stderr)
		case "generate":
			args = args[1:]
		}
	}
	fs := flag.NewFlagSet("netman", flag.ContinueOnError)
	fs.SetOutput(stderr)
	tags := fs.String("tags", "", "build tags, comma separated, added to those of GOFLAGS")
	dryRun := fs.Bool("dry-run", false, "print the generated files instead of writing them")
	check := fs.Bool("check", false, "write nothing; exit 1 if a generated file is missing, out of date or stale")
	asJSON := fs.Bool("json", false, "print the result as JSON on stdout instead of text on stderr")
	inspect := fs.Bool("inspect", false, "like -json, and describe the routes and the programs of newman and tagman")
	explain := fs.String("explain", "", "print what a diagnostic code means, such as NT201, and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *explain != "" {
		return explainCode(*explain, stdout, stderr)
	}
	*asJSON = *asJSON || *inspect
	if *dryRun && (*check || *asJSON) {
		fmt.Fprintln(stderr, "netman: -dry-run does not go with -check, -json or -inspect")
		return 2
	}
	cfg := gen.Config{Dir: cwd, Patterns: fs.Args()}
	for t := range strings.SplitSeq(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			cfg.Tags = append(cfg.Tags, t)
		}
	}

	out := jsonOutcome{Version: jsonVersion, Diagnostics: gen.Diagnostics{}}
	status := 0
	res, err := gen.Run(context.Background(), cfg)
	switch {
	case err != nil:
		out.Error, status = strings.TrimPrefix(err.Error(), "netman: "), 1
	case !res.OK():
		out.Diagnostics, status = res.Diagnostics, 1
	case *dryRun:
		for _, f := range res.Files {
			if f.Source != nil {
				fmt.Fprintf(stdout, "// netman: %s\n\n", f.Path)
				_, _ = stdout.Write(f.Source)
				fmt.Fprintln(stdout)
			}
		}
		out.Diagnostics = res.Diagnostics
	case *check:
		out.Diagnostics = res.Diagnostics
		statuses, err := res.Check()
		if err != nil {
			out.Error, status = err.Error(), 1
			break
		}
		for _, s := range statuses {
			if s.Status != gen.UpToDate {
				status = 1
			}
			out.Files = append(out.Files, fileOutcome{s.Path, string(s.Status)})
		}
	default:
		out.Diagnostics = res.Diagnostics
		statuses, _ := res.Check()
		if err := res.Write(); err != nil {
			out.Error, status = err.Error(), 1
			break
		}
		for _, s := range statuses {
			st := string(gen.UpToDate)
			switch s.Status {
			case gen.Stale:
				st = statusRemoved
			case gen.OutOfDate, gen.Missing:
				st = statusWritten
			case gen.UpToDate:
				if fileGone(s.Path) {
					continue
				}
			}
			out.Files = append(out.Files, fileOutcome{s.Path, st})
		}
	}
	out.OK = status == 0
	if *inspect && res != nil {
		out.Program = res.Program
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return status
	}
	writeText(stderr, cwd, out, *check)
	return status
}

// fileGone reports whether a file that is up to date does not exist: one
// that is no longer generated and was already removed.
func fileGone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func writeText(w io.Writer, cwd string, out jsonOutcome, check bool) {
	if len(out.Diagnostics) > 0 {
		fmt.Fprintln(w, out.Diagnostics.Format(cwd))
	}
	if out.Error != "" {
		fmt.Fprintln(w, "netman:", out.Error)
	}
	for _, f := range out.Files {
		rel, err := filepath.Rel(cwd, f.File)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = f.File
		}
		switch f.Status {
		case statusWritten, statusRemoved:
			fmt.Fprintf(w, "netman: %s %s\n", f.Status, rel)
		case string(gen.OutOfDate), string(gen.Missing), string(gen.Stale):
			fmt.Fprintf(w, "netman: %s is %s; run go generate\n", rel, f.Status)
		}
	}
}

// explainCode implements -explain.
func explainCode(code string, stdout, stderr io.Writer) int {
	if code == "all" {
		fmt.Fprint(stdout, diag.Table())
		return 0
	}
	info, ok := diag.Explain(diag.Code(strings.ToUpper(code)))
	if !ok {
		fmt.Fprintf(stderr, "netman: unknown code %s; netman -explain all lists them (TMxxx are of tagman and NMxxx of newman: use tagman -explain or newman -explain)\n", code)
		return 2
	}
	fmt.Fprintf(stdout, "%s (%s): %s\n%s\n", info.Code, info.Severity, info.Title, diag.DocURL)
	return 0
}
