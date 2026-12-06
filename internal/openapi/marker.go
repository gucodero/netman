package openapi

import "encoding/json"

// The mark of netman in openapi.json: a specification extension at the root
// of the document, since JSON has no comment for the header that the
// generated Go files start with. gen replaces only a file that has it.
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
