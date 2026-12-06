package openapi

import (
	"go/types"
	"reflect"
	"regexp"
	"strconv"

	tagman "github.com/gucodero/tagman/gen"
)

func reflectTag(tag string) reflect.StructTag { return reflect.StructTag(tag) }

// keywords are the keywords of JSON Schema of the rules of a value. Every
// rule must hold, so a rule never replaces the keyword of another: of two
// bounds the stricter one stays, and any other keyword that is given twice
// goes under allOf.
type keywords struct {
	set object
	all []any
}

// add sets a keyword.
func (k *keywords) add(key string, v any) {
	if _, taken := k.set[key]; taken {
		k.all = append(k.all, object{key: v})
		return
	}
	k.set[key] = v
}

// atLeast sets a lower bound, like minLength.
func (k *keywords) atLeast(key string, v any) { k.bound(key, v, 1) }

// atMost sets an upper bound, like maxLength.
func (k *keywords) atMost(key string, v any) { k.bound(key, v, -1) }

func (k *keywords) bound(key string, v any, sign float64) {
	old, taken := k.set[key]
	if !taken {
		k.set[key] = v
		return
	}
	a, aok := float(v)
	b, bok := float(old)
	switch {
	case !aok || !bok:
		k.all = append(k.all, object{key: v})
	case sign*(a-b) > 0:
		k.set[key] = v
	}
}

func float(v any) (float64, bool) {
	switch v := v.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

// applyCheck adds the rules of check to schema, the schema of a value of
// type t, and reports whether the value is required.
func (g *generator) applyCheck(schema object, check tagman.Check, t types.Type) (required bool) {
	k := keywords{set: object{}}
	var custom []any
	var patterns []string
	kind := kindOf(t)
	_, isPtr := types.Unalias(t).(*types.Pointer)
	// notNil is set by a rule about the pointer itself, and exact by the
	// rules whose keywords say which values are valid, null or not.
	notNil, exact := false, false
	for _, r := range check.Rules {
		if !r.Builtin {
			custom = append(custom, customRule(r))
			continue
		}
		param := ""
		if len(r.Params) > 0 {
			param = r.Params[0]
		}
		switch r.Name {
		case "required":
			if isPtr && !r.Deref {
				// The pointer is not nil; what it points to may be zero.
				required, notNil = true, true
				break
			}
			required = !isPtr
			switch kind {
			case "string":
				k.atLeast("minLength", 1)
			case "array":
				k.atLeast("minItems", 1)
			case "object":
				// A zero struct has its fields: only a map says it here.
				if _, isMap := deref(t).Underlying().(*types.Map); isMap {
					k.atLeast("minProperties", 1)
				}
			case "number":
				k.add("not", object{"const": 0})
			case "boolean":
				k.add("const", true)
			}
		case "min", "max", "len":
			n := number(param)
			keys := map[string][2]string{
				"number": {"minimum", "maximum"}, "string": {"minLength", "maxLength"},
				"array": {"minItems", "maxItems"}, "object": {"minProperties", "maxProperties"},
			}[kind]
			if keys[0] == "" {
				break
			}
			if r.Name != "max" {
				k.atLeast(keys[0], n)
			}
			if r.Name != "min" {
				k.atMost(keys[1], n)
			}
		case "gt":
			k.atLeast("exclusiveMinimum", number(param))
		case "gte":
			k.atLeast("minimum", number(param))
		case "lt":
			k.atMost("exclusiveMaximum", number(param))
		case "lte":
			k.atMost("maximum", number(param))
		case "eq":
			k.add("const", literal(param, kind))
			exact = true
		case "ne":
			k.add("not", object{"const": literal(param, kind)})
		case "oneof":
			var values []any
			for _, p := range r.Params {
				values = append(values, literal(p, kind))
			}
			k.add("enum", values)
			exact = true
		case "email":
			k.add("format", "email")
		case "url":
			k.add("format", "uri")
		case "uuid":
			k.add("format", "uuid")
		case "ip":
			k.add("anyOf", []any{object{"format": "ipv4"}, object{"format": "ipv6"}})
		case "alpha":
			patterns = append(patterns, `^\p{L}+$`)
		case "alphanum":
			patterns = append(patterns, `^[\p{L}\p{Nd}]+$`)
		case "numeric":
			patterns = append(patterns, `^[-+]?[0-9]+(\.[0-9]+)?$`)
		case "lowercase":
			patterns = append(patterns, `^[^\p{Lu}]*$`)
		case "uppercase":
			patterns = append(patterns, `^[^\p{Ll}]*$`)
		case "contains":
			patterns = append(patterns, regexp.QuoteMeta(param))
		case "startswith":
			patterns = append(patterns, "^"+regexp.QuoteMeta(param))
		case "endswith":
			patterns = append(patterns, regexp.QuoteMeta(param)+"$")
		default:
			// A rule of a tagman newer than this file: as one of the user.
			custom = append(custom, customRule(r))
		}
	}
	if len(patterns) == 1 {
		k.set["pattern"] = patterns[0]
	} else {
		for _, p := range patterns {
			k.all = append(k.all, object{"pattern": p})
		}
	}
	target := k.set
	if len(k.all) > 0 {
		target["allOf"] = k.all
	}
	if len(custom) > 0 {
		target["x-tagman-rules"] = custom
	}
	if check.Elems != nil {
		elem := elemType(t)
		for _, key := range []string{"items", "additionalProperties"} {
			if sub, ok := schema[key].(object); ok && elem != nil {
				g.applyCheck(sub, *check.Elems, elem)
			}
		}
	}
	// A nil pointer skips the rules of what it points to, and with
	// omitempty also those of the pointer.
	nilOK := isPtr && (check.OmitEmpty || !notNil)
	if isPtr && !nilOK {
		notNull(schema)
	}
	if check.OmitEmpty {
		required = false
	}
	if len(target) > 0 {
		var skip object // the value that skips every rule
		switch {
		case nilOK && exact:
			skip = object{"type": "null"} // the other keywords accept null
		case check.OmitEmpty && !isPtr:
			skip = zero(kind)
		}
		if skip != nil {
			target = object{"anyOf": []any{skip, target}}
		}
		_, isRef := schema["$ref"]
		if isRef || schema["anyOf"] != nil || skip != nil {
			all, _ := schema["allOf"].([]any)
			schema["allOf"] = append(all, target)
		} else {
			for key, v := range target {
				schema[key] = v
			}
		}
	}
	return required
}

// customRule is a rule in x-tagman-rules, which says its name and its
// parameters and not what it means.
func customRule(r tagman.Rule) object {
	c := object{"rule": r.Name}
	if len(r.Params) > 0 {
		c["params"] = r.Params
	}
	return c
}

// notNull undoes nullable, for a pointer that a rule requires.
func notNull(s object) {
	if t, ok := s["type"].([]string); ok && len(t) == 2 && t[1] == "null" {
		s["type"] = t[0]
	}
	if any, ok := s["anyOf"].([]any); ok && len(any) == 2 {
		if r, ok := any[0].(object); ok && r["$ref"] != nil {
			delete(s, "anyOf")
			s["$ref"] = r["$ref"]
		}
	}
}

// deref is the type that t points to, or t.
func deref(t types.Type) types.Type {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		return types.Unalias(p.Elem())
	}
	return t
}

// kindOf is the JSON kind of a value of type t: string, number, boolean,
// array or object.
func kindOf(t types.Type) string {
	t = deref(t)
	if s := special(t); s != nil {
		if s["type"] == "string" {
			return "string"
		}
		return ""
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsString != 0:
			return "string"
		case u.Info()&types.IsBoolean != 0:
			return "boolean"
		case u.Info()&types.IsNumeric != 0:
			return "number"
		}
	case *types.Slice, *types.Array:
		return "array"
	case *types.Map, *types.Struct:
		return "object"
	}
	return ""
}

func elemType(t types.Type) types.Type {
	switch u := deref(t).Underlying().(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	}
	return nil
}

func zero(kind string) object {
	switch kind {
	case "string":
		return object{"const": ""}
	case "number":
		return object{"const": 0}
	case "boolean":
		return object{"const": false}
	case "array":
		return object{"maxItems": 0}
	case "object":
		return object{"maxProperties": 0}
	}
	return object{"type": "null"}
}

// number reads the parameter of a rule as a JSON number.
func number(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

// literal reads a parameter of a rule as a value of kind. tagman already
// took the quotes that group the words of a parameter.
func literal(s, kind string) any {
	switch kind {
	case "number":
		return number(s)
	case "boolean":
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	}
	return s
}
