package openapi

import (
	"go/types"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/tools/go/types/typeutil"

	tagman "github.com/gucodero/tagman/gen"
)

// field is a field that encoding/json writes for a struct.
type field struct {
	// name is its key in the object.
	name string
	typ  types.Type
	// quoted is set by the string option of the tag: the value is written
	// inside a string.
	quoted bool
	// check has its rules, when tagman checks it.
	check *tagman.Check
}

// fields returns the fields that encoding/json writes for the struct type
// t, by its rules: the name and the options of the json tag, the fields of
// the embedded structs without a name, and among the fields with the same
// name the least deep one, or the one of them that has a tag. Two fields
// that are still tied hide each other, and none is written.
func (g *generator) fields(t types.Type) []field {
	type candidate struct {
		field
		depth  int
		tagged bool
	}
	found := make(map[string][]candidate) // by name, the least deep first
	var names []string                    // in the order they are found
	var visited typeutil.Map
	// The structs of each depth, and how many times each is embedded there.
	level, count := []types.Type{t}, new(typeutil.Map)
	for depth := 0; len(level) > 0; depth++ {
		var next []types.Type
		nextCount := new(typeutil.Map)
		for _, t := range level {
			st, ok := t.Underlying().(*types.Struct)
			if !ok || visited.At(t) != nil {
				continue // type T struct{ *T }: once
			}
			visited.Set(t, true)
			checks := g.checksOf(t)
			for i := range st.NumFields() {
				f := st.Field(i)
				ft := types.Unalias(f.Type())
				if p, ok := ft.(*types.Pointer); ok {
					ft = types.Unalias(p.Elem())
				}
				_, isStruct := ft.Underlying().(*types.Struct)
				if !f.Exported() && !(f.Embedded() && isStruct) {
					continue // an embedded struct may have exported fields
				}
				tag, _ := lookupTag(st.Tag(i), "json")
				if tag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if !validName(name) {
					name = ""
				}
				if name == "" && f.Embedded() && isStruct {
					n, _ := nextCount.At(ft).(int)
					if n == 0 {
						next = append(next, ft)
					}
					nextCount.Set(ft, n+1)
					continue
				}
				c := candidate{field: field{name: name, typ: f.Type()}, depth: depth, tagged: name != ""}
				if !c.tagged {
					c.name = f.Name()
				}
				c.quoted = slices.Contains(strings.Split(opts, ","), "string") && quotable(ft)
				if check, ok := checks[f.Name()]; ok {
					c.check = &check
				}
				if found[c.name] == nil {
					names = append(names, c.name)
				}
				found[c.name] = append(found[c.name], c)
				if n, _ := count.At(t).(int); n > 1 {
					// A struct embedded twice at one depth: its fields
					// hide each other.
					found[c.name] = append(found[c.name], c)
				}
			}
		}
		level, count = next, nextCount
	}
	var fields []field
	for _, name := range names {
		all := found[name]
		best, tied := all[0], false
		for _, c := range all[1:] {
			if c.depth > best.depth {
				break
			}
			switch {
			case c.tagged == best.tagged:
				tied = true
			case c.tagged:
				best, tied = c, false
			}
		}
		if !tied {
			fields = append(fields, best.field)
		}
	}
	return fields
}

// validName reports whether a name of a json tag is one that encoding/json
// uses; with any other, the field keeps its name.
func validName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c) && !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			return false
		}
	}
	return true
}

// quotable reports whether the string option of a json tag applies to a
// value of type t: a string, a boolean or a number that does not encode
// itself.
func quotable(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsBoolean|types.IsInteger|types.IsFloat|types.IsString) != 0 && special(t) == nil
}

// quoted is the schema of a field with the string option, from the schema
// of its value: a string that holds the value, of which the rules of the
// value say nothing.
func quoted(value object) object {
	s := object{"type": "string"}
	if t, ok := value["type"].([]string); ok && slices.Contains(t, "null") {
		return nullable(s)
	}
	return s
}
