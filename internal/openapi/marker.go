package openapi

import (
	"bytes"
	"encoding/json"
)

// The mark of netman in openapi.json: a specification extension at the root
// of the document, since JSON has no comment for the header that the
// generated Go files start with. gen replaces or removes only a file that
// has it, or one that IsLegacy knows.
const (
	generatorKey  = "x-generator"
	generatorName = "netman"
)

// IsGenerated reports whether src is an openapi.json that Generate wrote:
// a JSON object with the mark of netman.
func IsGenerated(src []byte) bool {
	var doc struct {
		Generator string `json:"x-generator"`
	}
	return json.Unmarshal(src, &doc) == nil && doc.Generator == generatorName
}

// legacyMembers are the members of the root of a document of netman v0.3.0
// or earlier, all of them, and legacyVersion is its "openapi".
var legacyMembers = [...]string{"openapi", "info", "paths", "components"}

const legacyVersion = "3.1.0"

// IsLegacy reports whether src is an openapi.json that netman v0.3.0 or
// earlier wrote. Those have no mark, and are known by what every one of
// them has: a JSON object with the members openapi, info, paths and
// components, and no other; "openapi": "3.1.0"; and, as
// components.schemas.Problem, the schema of netman.Problem, which is the
// same value in those versions and in this one. The format of the file and
// the order of its members do not count.
func IsLegacy(src []byte) bool {
	var doc map[string]any
	if json.Unmarshal(src, &doc) != nil || len(doc) != len(legacyMembers) {
		return false
	}
	for _, name := range legacyMembers {
		if _, ok := doc[name]; !ok {
			return false
		}
	}
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	// encoding/json writes the keys of both sorted.
	got, err := json.Marshal(schemas["Problem"])
	if err != nil {
		return false
	}
	want, err := json.Marshal(problemSchema())
	return err == nil && doc["openapi"] == legacyVersion && bytes.Equal(got, want)
}
