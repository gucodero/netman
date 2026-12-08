package project

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/gucodero/netman/internal/testmod"
)

func TestInitUsesNewLayerRules(t *testing.T) {
	const module = "example.com/app"
	var rules []layerRule
	for _, req := range []NewRequest{
		{Kind: "controller", Feature: "orders", Name: "Orders"},
		{Kind: "mcp", Feature: "orders", Name: "Orders"},
		{Kind: "usecase", Feature: "orders", Name: "CreateOrder"},
		{Kind: "repository", Feature: "orders", Name: "Order", Sources: []string{"http"}},
	} {
		rules = append(rules, rulesFor(module, req)...)
	}
	want, err := addRules("newman.yaml", nil, rules, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := renderInit("newman.yaml", module)
	if err != nil {
		t.Fatal(err)
	}
	_, got, _ := strings.Cut(string(data), "\n") // skip the schema comment
	if got != string(want) {
		t.Errorf("init rules:\n%s\nwant the rules from netman new:\n%s", got, want)
	}
}

func TestNewmanRuleInsertion(t *testing.T) {
	const exact = `version: 1
rules:
  - structs: '*UseCase' # keep lifetime
    packages: example.com/app/internal/*/usecase
    lifetime: factory
`
	rules := rulesFor("example.com/app", NewRequest{Feature: "orders", Kind: "usecase", Name: "CreateOrder"})
	if got, err := addRules("newman.yaml", []byte(exact), rules, nil); got != nil || err != nil {
		t.Fatalf("exact rule should not be replaced: %q, %v", got, err)
	}
	for _, c := range []struct {
		name, before, preserved string
	}{
		{"missing key", "---\n# version\nversion: 1\n...\n", "# version\n"},
		{"empty list", "version: 1\nrules: [ ] # keep", "rules: # keep\n"},
		{"indentless", "rules: # rules\n# controller\n- {structs: '*Controller', lifetime: auto}\nversion: 1", "# controller\n- {structs: '*Controller', lifetime: auto}"},
		{"flow", "version: 1\nrules: [{structs: '*Controller', lifetime: auto}] # keep", "{structs: '*Controller', lifetime: auto}] # keep"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := addRules("newman.yaml", []byte(c.before), rules, nil)
			if err != nil || !strings.Contains(string(got), c.preserved) {
				t.Fatalf("insert: %q, %v", got, err)
			}
			var cfg struct{ Rules []map[string]string }
			if err := yaml.Unmarshal(got, &cfg); err != nil {
				t.Fatalf("invalid output: %v\n%s", err, got)
			}
			if cfg.Rules[0]["structs"] != "*UseCase" || cfg.Rules[0]["lifetime"] != "auto" ||
				cfg.Rules[0]["packages"] != "example.com/app/internal/*/usecase" {
				t.Fatalf("missing rule: %s", got)
			}
		})
	}
	for _, bad := range []string{
		"", "version: 1\nrules: true", "version: 1\nversion: 1",
		"version: 1\n---\nversion: 1", "{version: 1}",
	} {
		if got, err := addRules("newman.yaml", []byte(bad), rules, nil); got != nil || err == nil {
			t.Errorf("invalid input %q yielded %q, %v", bad, got, err)
		}
	}
}

func TestNewmanRuleCoverage(t *testing.T) {
	for _, kind := range []string{"usecase", "repository", "controller", "mcp"} {
		for _, rule := range rulesFor("example.com/app", NewRequest{Feature: "orders", Kind: kind, Name: "Stock", Sources: []string{"http", "cache"}}) {
			for _, c := range []struct {
				packages string
				covered  bool
			}{
				{"", true},
				{rule.targetPackage, true},
				{rule.packages, true},
				{"example.com/app/internal/orders/...", true},
				{"example.com/app/internal/other/...", false},
			} {
				before := "version: 1\nrules:\n  - structs: '" + rule.structs + "'\n    lifetime: auto\n"
				if c.packages != "" {
					before += "    packages: '" + c.packages + "'\n"
				}
				got, err := addRules("newman.yaml", []byte(before), []layerRule{rule}, nil)
				if err != nil || (got == nil) != c.covered {
					t.Errorf("%s with packages %q: got %q, %v", rule.structs, c.packages, got, err)
				}
			}
		}
	}
}

func TestNewmanPartialDataSourceCoverage(t *testing.T) {
	rules := rulesFor("example.com/app", NewRequest{
		Feature: "orders", Kind: "repository", Name: "Stock", Sources: []string{"http", "cache"},
	})
	before := []byte("version: 1\nrules:\n  - structs: 'StockHTTP*'\n    lifetime: factory\n")
	got, err := addRules("newman.yaml", before, rules, nil)
	if got != nil || err == nil ||
		!strings.Contains(err.Error(), "StockHTTPDataSource matched by newman.yaml:3") ||
		!strings.Contains(err.Error(), "no rule for StockCacheDataSource") {
		t.Fatalf("partial coverage: %s, %v", got, err)
	}
}

func TestNewMCPRuleCoverage(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators and compiles the resulting application")
	}
	const header = "version: 1\nrules:\n"
	const existing = "  - structs: 'HelloMCP' # keep\n    packages: example.com/app/internal/hello/api\n    lifetime: factory\n"
	const shared = "  - structs: \"*MCP\"\n    packages: \"example.com/app/internal/*/api\"\n    lifetime: auto\n"
	const exact = "  - structs: \"OrdersMCP\"\n    packages: \"example.com/app/internal/orders/api\"\n    lifetime: auto\n"
	for _, tc := range []struct {
		name, before, want string
	}{
		{"covered", header + exact + existing, header + exact + existing},
		{"another receiver covered", header + existing, header + exact + existing},
		{"no receiver covered", "version: 1\nrules: []\n", header + shared},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			testmod.Prepare(t, dir)
			ctx := t.Context()
			if _, err := runGo(ctx, dir, "mod", "download", "github.com/gucodero/newman", "github.com/gucodero/tagman"); err != nil {
				t.Fatal(err)
			}
			req := NewRequest{Kind: "feature", Feature: "orders"}
			if err := New(ctx, dir, req, false, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"main.go":                     "package main\nimport \"github.com/gucodero/netman\"\nfunc main() { netman.Run() }\n",
				"internal/hello/api/hello.go": "package api\ntype HelloMCP struct{}\n",
				"newman.yaml":                 tc.before,
			}
			for name, contents := range files {
				filename := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filename, []byte(contents), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			req.Kind, req.Name = "mcp", "Orders"
			if err := New(ctx, dir, req, false, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "newman.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("newman.yaml = %q, want %q", got, tc.want)
			}
		})
	}
}
