package pipeline

import (
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/entry"
	"golang.org/x/tools/go/packages"
)

const generator = "github.com/gucodero/netman/cmd/netman"

// APISelection finds the API command and reads the package selection used by
// its go:generate directive. Applications without a directive use the module.
func APISelection(ctx context.Context, root, tags string, overlay map[string][]byte) (Config, *packages.Package, error) {
	cfg := Config{Dir: root, Patterns: []string{"./..."}, Overlay: overlay}
	pkgs, err := entry.Load(ctx, root, tags, packages.NeedModule, overlay, cfg.Patterns)
	if err != nil {
		return cfg, nil, err
	}
	read := func(name string) []byte {
		if src, ok := overlay[name]; ok {
			return src
		}
		return entry.ReadSource(name)
	}
	fset := token.NewFileSet()
	pkgs = slices.DeleteFunc(pkgs, func(pkg *packages.Package) bool {
		return pkg.Module == nil || pkg.Module.Dir != root || entry.IsOwnMCP(pkg, read)
	})
	server, ds := entry.Select(fset, pkgs, read, false)
	if server == nil || ds.HasErrors() {
		return cfg, nil, nil
	}
	cfg, err = apiDirective(root, server, read)
	cfg.Overlay = overlay
	return cfg, server, err
}

func apiDirective(root string, server *packages.Package, read func(string) []byte) (Config, error) {
	cfg := Config{Dir: root, Patterns: []string{"./..."}}
	fset := token.NewFileSet()
	found := false
	for _, name := range server.GoFiles {
		file, _ := parser.ParseFile(fset, name, read(name), parser.ParseComments|parser.SkipObjectResolution)
		if file == nil || ast.IsGenerated(file) {
			continue
		}
		commands := make(map[string][]string)
		for _, group := range file.Comments {
			for _, comment := range group.List {
				line, ok := strings.CutPrefix(comment.Text, "//go:generate")
				if !ok || len(line) == 0 || (line[0] != ' ' && line[0] != '\t') || fset.PositionFor(comment.Pos(), false).Column != 1 {
					continue
				}
				args := generateWords(line)
				if len(args) == 0 {
					continue
				}
				if definition := commands[args[0]]; len(definition) != 0 {
					args = slices.Concat(definition, args[1:])
				}
				for i, arg := range args {
					args[i] = os.Expand(arg, func(key string) string {
						switch key {
						case "GOFILE":
							return filepath.Base(name)
						case "GOLINE":
							return strconv.Itoa(fset.PositionFor(comment.Pos(), false).Line)
						case "GOPACKAGE":
							return server.Name
						case "DOLLAR":
							return "$"
						case "PWD":
							return filepath.Dir(name)
						default:
							return os.Getenv(key)
						}
					})
				}
				if args[0] == "-command" && len(args) >= 3 {
					commands[args[1]] = args[2:]
					continue
				}
				switch {
				case len(args) >= 3 && args[0] == "go" && args[1] == "run" && strings.SplitN(args[2], "@", 2)[0] == generator:
					args = args[3:]
				case len(args) >= 3 && args[0] == "go" && args[1] == "tool" && (args[2] == "netman" || args[2] == generator):
					args = args[3:]
				case args[0] == "netman":
					args = args[1:]
				default:
					continue
				}
				if len(args) > 0 && args[0] == "generate" {
					args = args[1:]
				} else if len(args) > 0 && slices.Contains([]string{"mcp", "catalog", "init", "new", "dev"}, args[0]) {
					continue
				}
				fs := flag.NewFlagSet("netman", flag.ContinueOnError)
				fs.SetOutput(io.Discard)
				buildTags := fs.String("tags", "", "")
				explain := fs.String("explain", "", "")
				for _, option := range []string{"check", "json", "inspect", "dry-run"} {
					fs.Bool(option, false, "")
				}
				if err := fs.Parse(args); err != nil {
					return cfg, fmt.Errorf("%s: netman generation directive: %w", name, err)
				}
				if *explain != "" {
					continue
				}
				if found {
					return cfg, fmt.Errorf("%s: multiple netman API generation directives", name)
				}
				cfg.Dir = filepath.Dir(name)
				cfg.Patterns = fs.Args()
				if len(cfg.Patterns) == 0 {
					cfg.Patterns = []string{defaultPattern}
				}
				cfg.Tags = strings.FieldsFunc(*buildTags, func(r rune) bool { return r == ',' || r == ' ' })
				found = true
			}
		}
	}
	return cfg, nil
}

// generateWords handles the whitespace and Go string quoting of go:generate.
func generateWords(line string) []string {
	var words []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
		if line[0] == '"' {
			quoted, err := strconv.QuotedPrefix(line)
			if err != nil {
				return nil
			}
			word, _ := strconv.Unquote(quoted)
			words = append(words, word)
			line = line[len(quoted):]
			continue
		}
		end := strings.IndexAny(line, " \t")
		if end < 0 {
			end = len(line)
		}
		words = append(words, line[:end])
		line = line[end:]
	}
	return words
}
