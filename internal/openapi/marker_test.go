package openapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestIsGenerated checks which files have the mark of netman: gen replaces
// those and the ones of TestIsLegacy, and takes any other openapi.json as
// one of the application.
func TestIsGenerated(t *testing.T) {
	marked, err := json.Marshal(object{"openapi": "3.1.0", generatorKey: generatorName})
	if err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]bool{
		string(marked):                           true,
		`{"x-generator": "netman", "paths": {}}`: true,
		`{"openapi": "3.1.0", "paths": {}}`:      false, // written by hand
		`{"x-generator": "another"}`:             false,
		`{"info": {"x-generator": "netman"}}`:    false,
		`{"x-generator": ["netman"]}`:            false,
		`["x-generator", "netman"]`:              false,
		`{"x-generator": "netman"`:               false,
		``:                                       false,
	} {
		if got := IsGenerated([]byte(src)); got != want {
			t.Errorf("IsGenerated(%s) = %v, want %v", src, got, want)
		}
	}
}

// TestIsLegacy checks that IsLegacy knows the documents that netman v0.3.0
// and earlier wrote, which have no mark, and no other. testdata/legacy has
// the openapi.json of examples/basic at the tags v0.1.0, the same one at
// v0.2.0, and v0.3.0. A change to the schema of Problem fails here: IsLegacy
// then needs its own copy of the schema of those versions, since an
// application that comes from one of them must still generate.
func TestIsLegacy(t *testing.T) {
	for _, name := range []string{"v0.1.0.json", "v0.3.0.json"} {
		src, err := os.ReadFile(filepath.Join("testdata", "legacy", name))
		if err != nil {
			t.Fatal(err)
		}
		if !IsLegacy(src) || IsGenerated(src) {
			t.Errorf("%s: IsLegacy = %v, IsGenerated = %v; want a document of netman without its mark", name, IsLegacy(src), IsGenerated(src))
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, src); err != nil {
			t.Fatal(err)
		}
		if !IsLegacy(compact.Bytes()) {
			t.Errorf("%s is not a document of netman without its indentation", name)
		}
	}
	// doc is the document of an application without routes, changed by
	// change.
	doc := func(change func(root, schemas object)) string {
		schemas := object{"Problem": problemSchema()}
		root := object{"openapi": "3.1.0", "info": object{"title": "app", "version": "0.0.0"}, "paths": object{}, "components": object{"schemas": schemas}}
		if change != nil {
			change(root, schemas)
		}
		src, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	edited := problemSchema()
	edited["description"] = "A problem."
	for _, c := range []struct {
		name, src string
		want      bool
	}{
		{"without routes", doc(nil), true},
		{"with more schemas", doc(func(_, schemas object) { schemas["User"] = object{"type": "object"} }), true},
		// The document of this version has one member more.
		{"with the mark", doc(func(root, _ object) { root[generatorKey] = generatorName }), false},
		{"with another member", doc(func(root, _ object) { root["servers"] = []object{{"url": "/"}} }), false},
		{"without info", doc(func(root, _ object) { delete(root, "info") }), false},
		{"a member less and another more", doc(func(root, _ object) { delete(root, "info"); root["servers"] = []object{} }), false},
		{"of OpenAPI 3.0", doc(func(root, _ object) { root["openapi"] = "3.0.3" }), false},
		{"without Problem", doc(func(_, schemas object) { delete(schemas, "Problem") }), false},
		{"with another Problem", doc(func(_, schemas object) { schemas["Problem"] = edited }), false},
		{"with problem in lower case", doc(func(_, schemas object) { schemas["problem"] = schemas["Problem"]; delete(schemas, "Problem") }), false},
		{"without schemas", doc(func(root, _ object) { root["components"] = object{} }), false},
		{"written by hand", `{"openapi": "3.1.0", "info": {"title": "Written by hand", "version": "1.0.0"}, "paths": {}}`, false},
		{"an array", `["openapi", "info", "paths", "components"]`, false},
		{"cut", doc(nil)[:40], false},
		{"empty", "", false},
	} {
		if got := IsLegacy([]byte(c.src)); got != c.want {
			t.Errorf("%s: IsLegacy = %v, want %v\n%s", c.name, got, c.want, c.src)
		}
	}
}
