package gen

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// TestNames runs a fixture with three controllers of the same name, two of
// them in packages of the same name, three more whose names are one
// another's with the prefixes of the generated code, and a //netman:use
// that names a package by the alias of its import.
func TestNames(t *testing.T) { runFixture(t, "names") }

// TestBodyValidate runs a fixture whose request struct has no Validate, and
// its Body does, and one with a parameter whose json tag renames it.
func TestBodyValidate(t *testing.T) { runFixture(t, "bodyvalidate") }

// TestAliases runs a fixture that names context.Context, *http.Request,
// http.Handler and netman.Config by aliases, in a handler, a guard, a
// middleware and NetmanConfig.
func TestAliases(t *testing.T) { runFixture(t, "aliases") }

// TestOverlayDiagnostics adds one file, in memory, to the fixture noroutes,
// for the problems that do not fit in a fixture: a package has one
// NetmanConfig, and code that does not compile cannot be in the tree.
func TestOverlayDiagnostics(t *testing.T) {
	slow(t)
	dir := fixture("noroutes")
	const want = "declare func NetmanConfig(modules...) netman.Config, or (netman.Config, error), whose parameters are singletons of newman (NT007)"
	const imports = "package main\n\nimport \"github.com/gucodero/netman\"\n\n"
	for _, c := range []struct{ name, src, prefix, suffix string }{
		{"config is not a function", imports + "var NetmanConfig = netman.Config{}\n",
			"extra.go:5:5: netman: NetmanConfig is not a function; ", want},
		{"generic config", imports + "func NetmanConfig[T any]() netman.Config { return netman.Config{} }\n",
			"extra.go:5:6: netman: NetmanConfig cannot be generic or variadic; ", want},
		{"variadic config", imports + "func NetmanConfig(addrs ...string) netman.Config { return netman.Config{} }\n",
			"extra.go:5:6: netman: NetmanConfig cannot be generic or variadic; ", want},
		// tagman loads the packages first, so it reports the code of the
		// application that does not compile, with the words of go/types;
		// netman does not get to report it with NT001.
		{"type error", "package main\n\nvar x int = \"x\"\n", "extra.go:3:13: tagman: ", " (TM001)"},
		{"syntax error", "package main\n\nfunc broken( {\n", "extra.go:3:14: tagman: ", " (TM001)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."},
				Overlay: map[string][]byte{filepath.Join(dir, "extra.go"): []byte(c.src)}})
			if err != nil {
				t.Fatal(err)
			}
			got := res.Diagnostics.Format(dir)
			found := false
			for line := range strings.SplitSeq(got, "\n") {
				found = found || strings.HasPrefix(line, c.prefix) && strings.HasSuffix(line, c.suffix) && len(line) >= len(c.prefix)+len(c.suffix)
			}
			if res.OK() || !found {
				t.Errorf("got:\n%s\nwant a line %s...%s", got, c.prefix, c.suffix)
			}
			if strings.Contains(got, "(NT001)") {
				t.Errorf("netman reported the code that does not compile:\n%s", got)
			}
		})
	}
}

// TestNoPackages checks who reports patterns that match no package: tagman,
// which loads them first, not netman with NT002.
func TestNoPackages(t *testing.T) {
	slow(t)
	dir := fixture("noroutes")
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./nothing/..."}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Diagnostics.Format(dir); res.OK() || !strings.HasPrefix(got, "tagman: pattern ./nothing/...: ") || !strings.HasSuffix(got, " (TM001)") {
		t.Errorf("got:\n%s", got)
	}
}
