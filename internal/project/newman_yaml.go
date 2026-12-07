package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type layerRule struct {
	structs, packages, lifetime string
	targetPackage               string
}

func rulesFor(module, feature, kind string) []layerRule {
	rule := func(structs, layer, lifetime string) layerRule {
		return layerRule{structs, module + "/internal/*/" + layer, lifetime, module + "/internal/" + feature + "/" + layer}
	}
	switch kind {
	case "usecase":
		return []layerRule{rule("*UseCase", "usecase", "auto")}
	case "controller":
		return []layerRule{rule("*Controller", "api", "auto")}
	default:
		return []layerRule{
			rule("*Repository", "data", "auto"),
			rule("*DataSource", "data/datasource", "singleton"),
		}
	}
}

func yamlFields(node *yaml.Node) (map[string]*yaml.Node, error) {
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: expected a mapping", node.Line)
	}
	out := make(map[string]*yaml.Node, len(node.Content)/2)
	for i := 0; i < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if out[key.Value] != nil {
			return nil, fmt.Errorf("line %d: key %q appears twice", key.Line, key.Value)
		}
		out[key.Value] = value
	}
	return out, nil
}

func addRules(before []byte, rules []layerRule) ([]byte, error) {
	if before == nil {
		return []byte("version: 1\nrules:\n" + ruleLines(rules, "  ", "\n")), nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(before))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("reading YAML: %w", err)
	}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("expected one YAML document")
	}
	root := doc.Content[0]
	fields, err := yamlFields(root)
	if err != nil {
		return nil, err
	}
	rules = slices.Clone(rules)
	seq := fields["rules"]
	if seq != nil {
		if seq.Kind != yaml.SequenceNode {
			return nil, errors.New("rules must be a list")
		}
		for _, item := range seq.Content {
			r, err := yamlFields(item)
			if err != nil {
				return nil, err
			}
			if st, pkg := r["structs"], r["packages"]; st != nil && st.Kind == yaml.ScalarNode {
				rules = slices.DeleteFunc(rules, func(want layerRule) bool {
					if st.Value != want.structs {
						return false
					}
					return pkg == nil || pkg.Kind == yaml.ScalarNode && matchesPackage(pkg.Value, want.targetPackage)
				})
			}
		}
	}
	if len(rules) == 0 {
		return nil, nil
	}
	body, bom := strings.CutPrefix(string(before), "\ufeff")
	after, err := spliceRules(body, root, seq, rules)
	if err != nil {
		return nil, err
	}
	var updated yaml.Node
	if err := yaml.Unmarshal(after, &updated); err != nil {
		return nil, fmt.Errorf("cannot insert rules: %w", err)
	}
	if bom {
		after = append([]byte("\ufeff"), after...)
	}
	return after, nil
}

// matchesPackage follows newman's package patterns for scoped rules.
func matchesPackage(pattern, pkg string) bool {
	if dir, ok := strings.CutSuffix(pattern, "/..."); ok {
		return pkg == dir || strings.HasPrefix(pkg, dir+"/")
	}
	ok, _ := path.Match(pattern, pkg)
	return ok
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
