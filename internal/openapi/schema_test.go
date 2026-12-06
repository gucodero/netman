package openapi

import (
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"testing"
	"unicode/utf8"
)

// checker checks JSON values against the schemas that the generator writes.
// It knows the keywords that the generator uses, and fails on any other: a
// new keyword needs its case here.
type checker struct {
	t *testing.T
	// schemas are the components, which $ref refers to.
	schemas any
}

// asJSON returns v as encoding/json reads what it writes for it: maps,
// slices, float64, strings, booleans and nil.
func asJSON(t *testing.T, v any) any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// valid reports whether v, a value read from JSON, is valid against
// schema, which is read from JSON too.
func (c checker) valid(schema, v any) bool {
	for key, arg := range schema.(map[string]any) {
		if !c.keyword(key, arg, v) {
			return false
		}
	}
	return true
}

func (c checker) keyword(key string, arg, v any) bool {
	c.t.Helper()
	str, isString := v.(string)
	num, isNumber := v.(float64)
	list, isArray := v.([]any)
	fields, isObject := v.(map[string]any)
	switch key {
	case "$ref":
		name := arg.(string)[len("#/components/schemas/"):]
		return c.valid(c.schemas.(map[string]any)[name], v)
	case "type":
		is := func(name any) bool {
			switch name {
			case "string":
				return isString
			case "number":
				return isNumber
			case "integer":
				return isNumber && num == math.Trunc(num)
			case "boolean":
				_, ok := v.(bool)
				return ok
			case "array":
				return isArray
			case "object":
				return isObject
			case "null":
				return v == nil
			}
			c.t.Fatalf("type %v is not known", name)
			return false
		}
		if names, ok := arg.([]any); ok {
			for _, name := range names {
				if is(name) {
					return true
				}
			}
			return false
		}
		return is(arg)
	case "const":
		return reflect.DeepEqual(arg, v)
	case "enum":
		for _, x := range arg.([]any) {
			if reflect.DeepEqual(x, v) {
				return true
			}
		}
		return false
	case "not":
		return !c.valid(arg, v)
	case "allOf":
		for _, s := range arg.([]any) {
			if !c.valid(s, v) {
				return false
			}
		}
		return true
	case "anyOf":
		for _, s := range arg.([]any) {
			if c.valid(s, v) {
				return true
			}
		}
		return false
	case "minLength":
		return !isString || float64(utf8.RuneCountInString(str)) >= arg.(float64)
	case "maxLength":
		return !isString || float64(utf8.RuneCountInString(str)) <= arg.(float64)
	case "pattern":
		return !isString || regexp.MustCompile(arg.(string)).MatchString(str)
	case "minimum":
		return !isNumber || num >= arg.(float64)
	case "maximum":
		return !isNumber || num <= arg.(float64)
	case "exclusiveMinimum":
		return !isNumber || num > arg.(float64)
	case "exclusiveMaximum":
		return !isNumber || num < arg.(float64)
	case "minItems":
		return !isArray || float64(len(list)) >= arg.(float64)
	case "maxItems":
		return !isArray || float64(len(list)) <= arg.(float64)
	case "minProperties":
		return !isObject || float64(len(fields)) >= arg.(float64)
	case "maxProperties":
		return !isObject || float64(len(fields)) <= arg.(float64)
	case "items":
		for _, x := range list {
			if !c.valid(arg, x) {
				return false
			}
		}
		return true
	case "additionalProperties":
		for _, x := range fields {
			if !c.valid(arg, x) {
				return false
			}
		}
		return true
	case "properties":
		for name, s := range arg.(map[string]any) {
			if x, has := fields[name]; has && !c.valid(s, x) {
				return false
			}
		}
		return true
	case "required":
		for _, name := range arg.([]any) {
			if _, has := fields[name.(string)]; isObject && !has {
				return false
			}
		}
		return true
	case "format", "contentEncoding", "x-tagman-rules", "description":
		return true // they say what the value is, and reject nothing here
	}
	c.t.Fatalf("keyword %s is not known", key)
	return false
}
