package openapi

import (
	"go/types"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	tagman "github.com/gucodero/tagman/gen"
)

func reflectTag(tag string) reflect.StructTag { return reflect.StructTag(tag) }

// applyCheck adds the rules of check to schema, the schema of a value of
// type t, and reports whether the value is required.
func (g *generator) applyCheck(schema object, check tagman.Check, t types.Type) (required bool) {
	target := object{} // the keywords of the rules
	var custom []any
	var patterns []string
	kind := kindOf(t)
	for _, r := range check.Rules {
		if !r.Builtin {
			c := object{"rule": r.Name}
			if len(r.Params) > 0 {
				c["params"] = r.Params
			}
			custom = append(custom, c)
			continue
		}
		param := ""
		if len(r.Params) > 0 {
			param = r.Params[0]
		}
		switch r.Name {
		case "required":
			required = true
			switch kind {
			case "string":
				target["minLength"] = 1
			case "array":
				target["minItems"] = 1
			case "object":
				target["minProperties"] = 1
			case "number":
				target["not"] = object{"const": 0}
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
				target[keys[0]] = n
			}
			if r.Name != "min" {
				target[keys[1]] = n
			}
		case "gt":
			target["exclusiveMinimum"] = number(param)
		case "gte":
			target["minimum"] = number(param)
		case "lt":
			target["exclusiveMaximum"] = number(param)
		case "lte":
			target["maximum"] = number(param)
		case "eq":
			target["const"] = literal(param, kind)
		case "ne":
			target["not"] = object{"const": literal(param, kind)}
		case "oneof":
			var values []any
			for _, p := range r.Params {
				values = append(values, literal(p, kind))
			}
			target["enum"] = values
		case "email":
			target["format"] = "email"
		case "url":
			target["format"] = "uri"
		case "uuid":
			target["format"] = "uuid"
		case "ip":
			target["anyOf"] = []any{object{"format": "ipv4"}, object{"format": "ipv6"}}
		case "alpha":
			patterns = append(patterns, `^\p{L}*$`)
		case "alphanum":
			patterns = append(patterns, `^[\p{L}\p{Nd}]*$`)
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
			custom = append(custom, object{"rule": r.Name, "params": r.Params})
		}
	}
	switch len(patterns) {
	case 0:
	case 1:
		target["pattern"] = patterns[0]
	default:
		var all []any
		for _, p := range patterns {
			all = append(all, object{"pattern": p})
		}
		target["allOf"] = all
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
	if len(target) > 0 {
		if check.OmitEmpty {
			// The zero value skips every rule.
			target = object{"anyOf": []any{zero(kind), target}}
			required = false
		}
		_, isRef := schema["$ref"]
		if isRef || schema["anyOf"] != nil || check.OmitEmpty {
			all, _ := schema["allOf"].([]any)
			schema["allOf"] = append(all, target)
		} else {
			for k, v := range target {
				schema[k] = v
			}
		}
	}
	return required
}

// kindOf is the JSON kind of a value of type t: string, number, boolean,
// array or object.
func kindOf(t types.Type) string {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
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
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	switch u := t.Underlying().(type) {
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

// literal reads a value written in a tag as a value of kind.
func literal(s, kind string) any {
	switch kind {
	case "number":
		return number(s)
	case "boolean":
		if b, err := strconv.ParseBool(s); err == nil {
			return b
		}
	}
	return strings.Trim(s, `'"`)
}
