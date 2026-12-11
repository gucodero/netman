// Command netman generates the code of a netman application: it runs
// tagman, newman and the generator of netman, in that order, and writes
// their files only if all of them succeed and the result compiles.
//
// Usage:
//
//	//go:generate go run github.com/gucodero/netman/cmd/netman ./...
//
// netman generate [flags] [packages] is the same, netman init writes a new
// application, netman new scaffolds its features, and netman dev serves it
// and restarts it on every change.
// The flags of each one are in its help, netman -h, netman init -h and
// netman new -h, netman dev -h, which is where they are described; the README documents
// them.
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
	"github.com/gucodero/netman/internal/mcpbin"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		os.Exit(fail(os.Stderr, err))
	}
	os.Exit(run(cwd, os.Args[1:], os.Stdout, os.Stderr))
}

// usage is what netman -h prints, before the flags of generate. It and the
// descriptions of the flags, here and in commands.go, are the help of
// netman: no other text in the code repeats them, and TestHelp checks that
// the README documents each flag.
const usage = `usage: netman [generate] [flags] [packages]
       netman init [-dir d] [module path]
       netman new <feature|usecase|repository|controller> [flags] ...
       netman catalog [-md] [-check] [-out file] [-tags t] [packages]
       netman mcp <init|generate|inspect|dev> ...
       netman dev [-addr a] [-tags t] [packages] [-- arguments of the application]

netman, or netman generate, runs tagman, newman and the generator of netman
on the packages, or on the one of the current directory, and writes their
files only if all of them succeed and the result compiles. -json and
-inspect change what it prints, not what it does: it writes the files
unless -check is given. -dry-run does not go with -check, -json or
-inspect.

netman init writes a new application, and netman dev serves it and restarts
it on every change: netman init -h and netman dev -h describe them.

netman new scaffolds features and pieces: netman new -h describes it.
netman catalog indexes the application source: netman catalog -h describes it.
netman mcp creates MCP commands and serves development tools: netman mcp -h describes it.

Flags of generate:
`

// message is the text of an error, for netman to print it or to put it in
// its JSON. The prefix "netman: " of an error is put where netman prints
// it, in fail and in writeText, and nowhere else: the errors of gen bring
// it, as those of a library do, and those of the internal packages do not,
// so message takes it off for all of them to read the same.
func message(err error) string { return strings.TrimPrefix(err.Error(), "netman: ") }

// fail prints the error that ends a command and returns its exit status.
func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, "netman:", message(err))
	return 1
}

// parse parses the flags of a command. done reports that the command ends
// there, with status: 0 after -h, which is not an error, and 2 for flags
// that the command does not have. Both print its help.
func parse(fs *flag.FlagSet, args []string) (status int, done bool) {
	switch err := fs.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return 0, true
	case err != nil:
		return 2, true
	}
	return 0, false
}

// splitTags splits the value of -tags, a list separated by commas.
func splitTags(list string) []string {
	var tags []string
	for t := range strings.SplitSeq(list, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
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
// package main of the application, or one above it.
func run(cwd string, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "new":
			return runNew(cwd, args[1:], stdout, stderr)
		case "init":
			return runInit(cwd, args[1:], stdout, stderr)
		case "catalog":
			return runCatalog(cwd, args[1:], stderr)
		case "mcp":
			return runMCP(cwd, args[1:], stdout, stderr)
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
	check := fs.Bool("check", false, "write nothing; exit 1 if a generated file is missing, out of date or stale (for CI)")
	asJSON := fs.Bool("json", false, "print the result as JSON on stdout instead of text on stderr")
	inspect := fs.Bool("inspect", false, "like -json, and describe the routes and the programs of newman and tagman; it writes the files too: add -check to only look")
	explain := fs.String("explain", "", "print what a diagnostic code means, such as NT201, and exit")
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	if status, done := parse(fs, args); done {
		return status
	}
	if *explain != "" {
		return explainCode(*explain, stdout, stderr)
	}
	*asJSON = *asJSON || *inspect
	if *dryRun && (*check || *asJSON) {
		fmt.Fprintln(stderr, "netman: -dry-run does not go with -check, -json or -inspect")
		return 2
	}
	cfg := gen.Config{Dir: cwd, Patterns: fs.Args(), Tags: splitTags(*tags)}

	out := jsonOutcome{Version: jsonVersion}
	status := 0
	res, err := gen.Run(context.Background(), cfg)
	switch {
	case err != nil:
		out.Error, status = message(err), 1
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
			out.Error, status = message(err), 1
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
		// Write does not tell what it did: Check, before it, does. A
		// file that cannot be read stops both.
		statuses, err := res.Check()
		if err == nil {
			err = mcpbin.CheckOwnPeers(context.Background(), cwd, res)
		}
		if err == nil {
			err = res.Write()
		}
		if err != nil {
			out.Error, status = message(err), 1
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
	if out.Diagnostics == nil {
		// A run without diagnostics leaves a nil slice, and the JSON has
		// [], never null: whoever reads it ranges over the list.
		out.Diagnostics = gen.Diagnostics{}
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
