package openapi

// problemSchema is the schema of netman.Problem: a problem of RFC 9457,
// with the invalid fields of a 400 or a 422. It is written by hand, and
// TestProblemSchema compares it with what the runtime writes.
func problemSchema() object {
	str := func(desc string) object { return object{"type": "string", "description": desc} }
	return object{
		"type":        "object",
		"description": "A problem of RFC 9457 (application/problem+json).",
		"required":    []string{"type", "title", "status"},
		"properties": object{
			"type":   object{"type": "string", "format": "uri-reference", "description": "Identifies the kind of problem; about:blank when the status says it all."},
			"title":  str("A short summary of the kind of problem."),
			"status": object{"type": "integer", "description": "The HTTP status."},
			"detail": str("What happened in this request."),
			"errors": object{
				"type":        "array",
				"description": "The values of the request that are wrong, one per field.",
				"items": object{
					"type":     "object",
					"required": []string{"in", "detail"},
					"properties": object{
						"in":      object{"type": "string", "enum": []string{"body", "path", "query", "header", "cookie"}},
						"name":    str("The name of the parameter, outside the body."),
						"pointer": str("A JSON Pointer to the value in the body, as #/items/2/sku."),
						"rule":    str("The rule of tagman that failed, as min."),
						"params":  object{"type": "array", "items": object{"type": "string"}, "description": "The parameters of the rule, as [\"1\"]."},
						"detail":  str("What is wrong with the value."),
					},
				},
			},
		},
	}
}
