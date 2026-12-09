package project

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"

	newman "github.com/gucodero/newman/gen"
	"go.yaml.in/yaml/v3"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/pipeline"
)

type layerRule struct {
	structs, packages, lifetime string
	targetPackage               string
	types                       []string
}

func rulesFor(module string, r NewRequest) []layerRule {
	rule := func(structs, layer, lifetime string, types ...string) layerRule {
		return layerRule{
			structs, module + "/internal/*/" + layer, lifetime,
			module + "/internal/" + r.Feature + "/" + layer, types,
		}
	}
	name := r.Name + pieceSuffix[r.Kind]
	switch r.Kind {
	case "usecase":
		return []layerRule{rule("*UseCase", "usecase", "auto", name)}
	case "mcp":
		shared := pipeline.SharedMCPRule(module)
		return []layerRule{{shared.Structs, shared.Packages, shared.Lifetime, module + "/internal/" + r.Feature + "/api", []string{name}}}
	case "controller":
		return []layerRule{rule("*Controller", "api", "auto", name)}
	default:
		var sources []string
		for _, source := range r.Sources {
			sources = append(sources, dataSourceName(r.Name, source))
		}
		return []layerRule{
			rule("*Repository", "data", "auto", name),
			rule("*DataSource", "data/datasource", "singleton", sources...),
		}
	}
}

func missingRules(existing []newman.Rule, rules []layerRule) ([]layerRule, error) {
	var missing []layerRule
	for _, rule := range rules {
		var covered, uncovered []string
		for _, name := range rule.types {
			var positions []string
			for _, active := range existing {
				if active.MatchesStruct(name, rule.targetPackage) {
					pos := active.Position
					positions = append(positions, fmt.Sprintf("%s:%d", pos.File, pos.Line))
				}
			}
			if len(positions) == 0 {
				uncovered = append(uncovered, name)
			} else {
				covered = append(covered, name+" matched by "+strings.Join(positions, ", "))
			}
		}
		switch {
		case len(uncovered) == 0:
		case len(covered) == 0:
			missing = append(missing, rule)
		default:
			return nil, fmt.Errorf("partial rule coverage in %s: %s; no rule for %s; use one rule that covers all these types, such as structs: %q with packages: %q",
				rule.targetPackage, strings.Join(covered, "; "), strings.Join(uncovered, ", "), rule.structs, rule.packages)
		}
	}
	return missing, nil
}

// hasCoveredMCP uses the same active files as scaffold planning. Parsing
// declarations alone also works before the application has generated code.
// Newman matches type names first and checks that matched types are structs.
func hasCoveredMCP(pkgs []*packages.Package, rules []newman.Rule) (bool, error) {
	fset := token.NewFileSet()
	for _, pkg := range pkgs {
		for _, filename := range pkg.GoFiles {
			file, err := parser.ParseFile(fset, filename, nil, parser.SkipObjectResolution)
			if file == nil {
				return false, err
			}
			for _, decl := range file.Decls {
				group, ok := decl.(*ast.GenDecl)
				if !ok || group.Tok != token.TYPE {
					continue
				}
				for _, spec := range group.Specs {
					ts := spec.(*ast.TypeSpec)
					if !strings.HasSuffix(ts.Name.Name, "MCP") {
						continue
					}
					if slices.ContainsFunc(rules, func(rule newman.Rule) bool {
						return rule.MatchesStruct(ts.Name.Name, pkg.PkgPath)
					}) {
						return true, nil
					}
				}
			}
		}
	}
	return false, nil
}

func addRules(path string, before []byte, rules []layerRule, pkgs []*packages.Package) ([]byte, error) {
	var after []byte
	if before == nil {
		after = []byte("version: 1\nrules:\n" + ruleLines(rules, "  ", "\n"))
	} else {
		config, ds := newman.ParseConfig(path, before)
		if ds.HasErrors() {
			return nil, errors.New(ds.Format(""))
		}
		var err error
		rules, err = missingRules(config.Rules, rules)
		if err != nil {
			return nil, err
		}
		if len(rules) == 0 {
			return nil, nil
		}
		for i := range rules {
			rule := &rules[i]
			if rule.structs != "*MCP" {
				continue
			}
			covered, err := hasCoveredMCP(pkgs, config.Rules)
			if err != nil {
				return nil, err
			}
			if covered {
				rule.structs = rule.types[0]
				rule.packages = rule.targetPackage
			}
		}
		body, bom := strings.CutPrefix(string(before), "\ufeff")
		var doc yaml.Node
		if err := yaml.Unmarshal(before, &doc); err != nil {
			return nil, fmt.Errorf("%s: reading YAML for insertion: %w", path, err)
		}
		root := doc.Content[0]
		var seq *yaml.Node
		for i := 0; i < len(root.Content); i += 2 {
			if root.Content[i].Value == "rules" {
				seq = root.Content[i+1]
				break
			}
		}
		after, err = spliceRules(body, root, seq, rules)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if bom {
			after = append([]byte("\ufeff"), after...)
		}
	}
	if _, ds := newman.ParseConfig(path, after); ds.HasErrors() {
		return nil, errors.New(ds.Format(""))
	}
	return after, nil
}

func ruleLines(rules []layerRule, indent, eol string) string {
	var b strings.Builder
	for _, r := range rules {
		fmt.Fprintf(&b, "%s- structs: %q%s%s  packages: %q%s%s  lifetime: %s%s",
			indent, r.structs, eol, indent, r.packages, eol, indent, r.lifetime, eol)
	}
	return b.String()
}

func spliceRules(before string, root, seq *yaml.Node, rules []layerRule) ([]byte, error) {
	lines := strings.SplitAfter(before, "\n")
	if strings.Contains(strings.ReplaceAll(before, "\r\n", ""), "\r") {
		return nil, errors.New("cannot insert rules in YAML with bare carriage returns")
	}
	eol := "\n"
	if strings.Contains(before, "\r\n") {
		eol = "\r\n"
	}
	unsupported := errors.New("cannot insert rules here: use a block mapping and a block list for rules")
	if seq == nil {
		if root.Style&yaml.FlowStyle != 0 {
			return nil, unsupported
		}
		// Prefer inserting after a single-line version, preserving its
		// leading comments. Leave validation of that value to newman.
		key := root.Content[0]
		at := key.Line - 1
		for i := 0; i < len(root.Content); i += 2 {
			k, v := root.Content[i], root.Content[i+1]
			if k.Value == "version" && v.Kind == yaml.ScalarNode && v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 && k.Line == v.Line {
				at = v.Line
				break
			}
		}
		if at > len(lines) {
			return nil, unsupported
		}
		indent := strings.Repeat(" ", key.Column-1)
		head := strings.Join(lines[:at], "")
		if !strings.HasSuffix(head, "\n") {
			head += eol
		}
		return []byte(head + indent + "rules:" + eol +
			ruleLines(rules, indent+"  ", eol) + strings.Join(lines[at:], "")), nil
	}
	var key *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i+1] == seq {
			key = root.Content[i]
			break
		}
	}
	at := key.Line - 1
	if at >= len(lines) || seq.Line > len(lines) {
		return nil, unsupported
	}
	indent := strings.Repeat(" ", key.Column+1)
	if seq.Style&yaml.FlowStyle != 0 {
		seqLine := seq.Line - 1
		line := lines[seqLine]
		runes := []rune(line)
		if seq.Column > len(runes) || runes[seq.Column-1] != '[' {
			return nil, unsupported
		}
		open := len(string(runes[:seq.Column-1]))
		tail := line[open+1:]
		end := strings.IndexByte(tail, ']')
		if root.Style&yaml.FlowStyle == 0 && len(seq.Content) == 0 &&
			seqLine == at && end >= 0 && strings.TrimSpace(tail[:end]) == "" {
			// Keep a trailing comment on the key when expanding rules: [].
			lines[at] = strings.TrimRight(line[:open], " \t") + tail[end+1:]
		} else {
			var items []string
			for _, r := range rules {
				items = append(items, fmt.Sprintf("{structs: %q, packages: %q, lifetime: %s}", r.structs, r.packages, r.lifetime))
			}
			insert := strings.Join(items, ", ")
			if len(seq.Content) != 0 {
				insert += ", "
			}
			lines[seqLine] = line[:open+1] + insert + tail
			return []byte(strings.Join(lines, "")), nil
		}
	} else {
		// Block sequences may be indented or aligned with their key.
		first := seq.Line - 1
		prefix := strings.TrimLeft(lines[first], " ")
		if first <= at || !strings.HasPrefix(prefix, "-") {
			return nil, unsupported
		}
		indent = lines[first][:len(lines[first])-len(prefix)]
	}
	head := strings.Join(lines[:at+1], "")
	if !strings.HasSuffix(head, "\n") {
		head += eol
	}
	return []byte(head + ruleLines(rules, indent, eol) + strings.Join(lines[at+1:], "")), nil
}
