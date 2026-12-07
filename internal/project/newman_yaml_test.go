package project

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestInitUsesNewLayerRules(t *testing.T) {
	const module = "example.com/app"
	var rules []layerRule
	for _, req := range []NewRequest{
		{Kind: "controller", Feature: "orders", Name: "Orders"},
		{Kind: "usecase", Feature: "orders", Name: "CreateOrder"},
		{Kind: "repository", Feature: "orders", Name: "Order", Sources: []string{"http"}},
	} {
		rules = append(rules, rulesFor(module, req)...)
	}
	want, err := addRules("newman.yaml", nil, rules)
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
	if got, err := addRules("newman.yaml", []byte(exact), rules); got != nil || err != nil {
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
			got, err := addRules("newman.yaml", []byte(c.before), rules)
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
		if got, err := addRules("newman.yaml", []byte(bad), rules); got != nil || err == nil {
			t.Errorf("invalid input %q yielded %q, %v", bad, got, err)
		}
	}
}

func TestNewmanRuleCoverage(t *testing.T) {
	for _, kind := range []string{"usecase", "repository", "controller"} {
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
				got, err := addRules("newman.yaml", []byte(before), []layerRule{rule})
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
	got, err := addRules("newman.yaml", before, rules)
	if got != nil || err == nil ||
		!strings.Contains(err.Error(), "StockHTTPDataSource matched by newman.yaml:3") ||
		!strings.Contains(err.Error(), "no rule for StockCacheDataSource") {
		t.Fatalf("partial coverage: %s, %v", got, err)
	}
}
