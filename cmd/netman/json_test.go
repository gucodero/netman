package main

import (
	"encoding"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman/gen"
)

var update = flag.Bool("update", false, "rewrite testdata/json.golden")

const jsonGolden = "testdata/json.golden"

// TestJSONShape compares the shape of the JSON of -json and -inspect, by
// the Go types that are encoded, with testdata/json.golden: the output is
// an interface for other programs, and nothing else tells when a renamed
// tag or a new version of newman or tagman changes it.
func TestJSONShape(t *testing.T) {
	got := "# The JSON of netman -json and -inspect: each field, its type and whether it\n" +
		"# may be missing. The README says what a change here asks for (CLI, \"La salida\n" +
		"# JSON\"); `go test ./cmd/netman -update` rewrites this file.\n" +
		strings.Join(jsonShape(reflect.TypeFor[jsonOutcome]()), "\n") + "\n"
	if *update {
		if err := os.WriteFile(jsonGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(jsonGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got == string(want) {
		return
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	var diff []string
	for _, l := range wantLines {
		if !slices.Contains(gotLines, l) {
			diff = append(diff, "- "+l)
		}
	}
	for _, l := range gotLines {
		if !slices.Contains(wantLines, l) {
			diff = append(diff, "+ "+l)
		}
	}
	t.Errorf("the JSON of -json and -inspect changed, or the order of its fields:\n%s\n\n"+
		"A field that is removed or renamed, or that changes its type, breaks whoever reads the output:\n"+
		"outside program.newman and program.tagman, which follow the versions of their modules, it asks\n"+
		"for a new jsonVersion. A new field does not. Then update %s with\n\n\tgo test ./cmd/netman -update",
		strings.Join(diff, "\n"), filepath.ToSlash(jsonGolden))
}

// TestJSONStatus pins the values of the status of a file, which are part
// of the JSON as much as the names of its fields.
func TestJSONStatus(t *testing.T) {
	got := []string{string(gen.UpToDate), string(gen.OutOfDate), string(gen.Missing), string(gen.Stale), statusWritten, statusRemoved}
	want := []string{"up-to-date", "out-of-date", "missing", "stale", "written", "removed"}
	if !slices.Equal(got, want) {
		t.Errorf("the statuses of a file are %q, want %q: other values ask for a new jsonVersion", got, want)
	}
	if jsonVersion != 1 {
		t.Errorf("jsonVersion is %d: say in the README what changed from 1, and update this test", jsonVersion)
	}
}

// jsonShape lists what encoding/json writes for a value of type t: a line
// for each field, with its path, its JSON type and whether it may be
// missing or null.
func jsonShape(t reflect.Type) []string {
	var out []string
	walkJSON(t, "", "", nil, func(path, kind string) {
		if path != "" {
			out = append(out, path+": "+kind)
		}
	})
	return out
}

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

// walkJSON calls visit for t, at path, and for what it contains. note is
// what the field of t says of it.
func walkJSON(t reflect.Type, path, note string, stack []reflect.Type, visit func(path, kind string)) {
	if t.Kind() == reflect.Pointer {
		if !strings.Contains(note, "optional") {
			note += ", or null"
		}
		t = t.Elem()
	}
	switch {
	case t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) ||
		t.Implements(textMarshaler) || reflect.PointerTo(t).Implements(textMarshaler):
		visit(path, "encoded by "+t.String()+note)
		return
	case slices.Contains(stack, t):
		visit(path, "as "+t.String()+", above"+note)
		return
	}
	stack = append(stack, t)
	switch t.Kind() {
	case reflect.Bool:
		visit(path, "boolean"+note)
	case reflect.String:
		visit(path, "string"+note)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		visit(path, "number"+note)
	case reflect.Interface:
		visit(path, "any"+note)
	case reflect.Slice, reflect.Array:
		if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 {
			visit(path, "string in base64"+note)
			return
		}
		visit(path, "array"+note)
		walkJSON(t.Elem(), path+"[]", "", stack, visit)
	case reflect.Map:
		visit(path, "object by key"+note)
		walkJSON(t.Elem(), path+"{}", "", stack, visit)
	case reflect.Struct:
		visit(path, "object"+note)
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			switch {
			case name == "-" && opts == "", !f.IsExported() && !f.Anonymous:
				continue
			case f.Anonymous && name == "" && indirect(f.Type).Kind() == reflect.Struct:
				// Its fields are those of the struct that embeds it.
				walkJSON(indirect(f.Type), path, "", stack, func(p, kind string) {
					if p != path {
						visit(p, kind)
					}
				})
				continue
			case name == "":
				name = f.Name
			}
			fieldNote := ""
			for opt := range strings.SplitSeq(opts, ",") {
				switch opt {
				case "omitempty", "omitzero":
					fieldNote = ", optional"
				case "string":
					fieldNote += ", in a string"
				}
			}
			sub := name
			if path != "" {
				sub = path + "." + name
			}
			walkJSON(f.Type, sub, fieldNote, stack, visit)
		}
	default:
		visit(path, "not JSON: "+t.String())
	}
}

func indirect(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

// checkJSONShape checks that out, which netman printed, has only fields of
// the shape, with their types: that the shape of the Go types is the one
// of the output. And that diagnostics is an array also when there are none:
// a null breaks whoever ranges over it.
func checkJSONShape(t *testing.T, out string) {
	t.Helper()
	shape := map[string]string{"": "object"}
	walkJSON(reflect.TypeFor[jsonOutcome](), "", "", nil, func(path, kind string) { shape[path] = kind })
	var v any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if top, _ := v.(map[string]any); top != nil {
		if _, ok := top["diagnostics"].([]any); !ok {
			t.Errorf("diagnostics is not an array in the output: %s", out)
		}
	}
	var check func(path string, v any)
	check = func(path string, v any) {
		kind, ok := shape[path]
		if !ok {
			t.Errorf("the output has %s, which is not in the shape", path)
			return
		}
		kind, _, _ = strings.Cut(kind, ",")
		is := func(want string) {
			if kind != want && kind != "any" {
				t.Errorf("%s is %s in the output and %s in the shape", path, want, kind)
			}
		}
		switch v := v.(type) {
		case nil:
			if !strings.Contains(shape[path], "or null") && kind != "array" && kind != "object by key" && kind != "any" {
				t.Errorf("%s is null in the output and %s in the shape", path, shape[path])
			}
		case bool:
			is("boolean")
		case float64:
			is("number")
		case string:
			if kind != "string in base64" && !strings.HasPrefix(kind, "encoded by ") {
				is("string")
			}
		case []any:
			is("array")
			for _, e := range v {
				check(path+"[]", e)
			}
		case map[string]any:
			if kind == "object by key" {
				for _, e := range v {
					check(path+"{}", e)
				}
				return
			}
			if strings.HasPrefix(kind, "as ") || strings.HasPrefix(kind, "encoded by ") || kind == "any" {
				return
			}
			is("object")
			for name, e := range v {
				if path != "" {
					name = path + "." + name
				}
				check(name, e)
			}
		}
	}
	check("", v)
}
