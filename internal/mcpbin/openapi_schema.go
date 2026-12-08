package mcpbin

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Each branch is copied so normalization cannot alter a shared component.
func (a apiImport) schema(raw any, depth int) (apiObject, error) {
	if depth > 48 {
		return nil, errors.New("recursive or excessively complex schema")
	}
	source, err := a.resolve(raw, "schemas")
	if err != nil {
		return nil, err
	}
	if err := a.budget.spend(len(source)); err != nil {
		return nil, err
	}
	out := make(apiObject, len(source))
	for _, key := range slices.Sorted(maps.Keys(source)) {
		value := source[key]
		if key != "properties" && key != "items" && key != "additionalProperties" {
			if err := a.budget.chargeValue(value); err != nil {
				return nil, err
			}
		}
		switch key {
		case "properties":
			props, ok := value.(apiObject)
			if !ok {
				return nil, errors.New("properties must be an object")
			}
			converted := make(apiObject, len(props))
			for _, name := range slices.Sorted(maps.Keys(props)) {
				if err := a.budget.spend(1 + len(name)/64); err != nil {
					return nil, err
				}
				child, err := a.schema(props[name], depth+1)
				if err != nil {
					return nil, fmt.Errorf("property %q: %w", name, err)
				}
				converted[name] = child
			}
			out[key] = converted
		case "additionalProperties":
			if _, ok := value.(bool); ok {
				out[key] = value
				continue
			}
			fallthrough
		case "items":
			child, err := a.schema(value, depth+1)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			out[key] = child
		case "exclusiveMinimum", "exclusiveMaximum":
			if a.v30 {
				exclusive, ok := value.(bool)
				if !ok {
					return nil, fmt.Errorf("%s must be a boolean in OpenAPI 3.0", key)
				}
				if exclusive {
					bound := "minimum"
					if key == "exclusiveMaximum" {
						bound = "maximum"
					}
					if source[bound] == nil {
						return nil, fmt.Errorf("%s needs %s", key, bound)
					}
					out[key] = source[bound]
				}
				continue
			}
			out[key] = value
		case "type":
			if a.v30 {
				if typ, ok := value.(string); !ok || typ == "null" {
					return nil, errors.New("OpenAPI 3.0 requires a non-null type string")
				}
			}
			out[key] = value
		case "enum", "required", "title", "description", "default", "format", "deprecated",
			"minimum", "maximum", "multipleOf", "minLength", "maxLength", "pattern",
			"minItems", "maxItems", "uniqueItems", "minProperties", "maxProperties":
			out[key] = value
		case "const", "examples":
			if a.v30 {
				return nil, fmt.Errorf("unsupported OpenAPI 3.0 schema keyword %q", key)
			}
			out[key] = value
		case "example", "externalDocs":
			// Documentation keywords have no validation semantics.
		case "nullable":
			if _, ok := value.(bool); !a.v30 || !ok {
				return nil, errors.New("nullable requires an OpenAPI 3.0 boolean")
			}
		case "readOnly", "writeOnly":
			if value != false {
				return nil, fmt.Errorf("unsupported directional schema keyword %q", key)
			}
		default:
			return nil, fmt.Errorf("unsupported schema keyword %q", key)
		}
	}
	if a.v30 {
		if source["exclusiveMinimum"] == true {
			delete(out, "minimum")
		}
		if source["exclusiveMaximum"] == true {
			delete(out, "maximum")
		}
		if source["nullable"] == true {
			typ, ok := out["type"].(string)
			if !ok {
				return nil, errors.New("nullable needs an explicit type")
			}
			out["type"] = []string{typ, "null"}
		}
	}
	return out, nil
}
