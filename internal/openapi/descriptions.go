package openapi

import (
	"go/types"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/diag"
)

func setDescription(schema object, doc analysis.Description) {
	if doc.Text != "" {
		schema["description"] = doc.Text
	}
}

// tags documents the tags of the operations that made it into OpenAPI.
// Each controller contributes once, and the first description wins.
func (g *generator) tags(routes []*analysis.Route, operations map[string]*analysis.Route, diags *diag.List) []object {
	var tags []object
	seen := make(map[*types.TypeName]bool)
	described := make(map[string]*types.TypeName)
	for _, r := range routes {
		controller := r.Type.Obj()
		if operations[r.Method+" "+openapiPath(r.Pattern)] != r || seen[controller] {
			continue
		}
		seen[controller] = true
		doc := g.docs.Lookup(controller)
		if doc.Text == "" {
			continue
		}
		name := tag(controller.Name())
		if first := described[name]; first != nil {
			if doc.Text != g.docs.Lookup(first).Text {
				firstName := types.TypeString(first.Type(), types.RelativeTo(controller.Pkg()))
				diags.Report(diag.TagConflict, doc.Pos, "openapi tag %q has different descriptions in %s and %s", name, firstName, controller.Name()).
					Details = []string{"openapi.json keeps the description of " + firstName}
			}
			continue
		}
		described[name] = controller
		tags = append(tags, object{"name": name, "description": doc.Text})
	}
	return tags
}
