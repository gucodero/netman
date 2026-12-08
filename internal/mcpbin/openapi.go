package mcpbin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/textproto"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/dispatch"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

type openAPIPin struct {
	OperationID string          `yaml:"operationId"`
	ID          string          `yaml:"id"`
	Name        string          `yaml:"name"`
	Description *string         `yaml:"description"`
	Annotations *openAPIEffects `yaml:"annotations"`
}

type openAPIEffects struct {
	ReadOnly    *bool  `yaml:"readOnlyHint"`
	Destructive *bool  `yaml:"destructiveHint"`
	Idempotent  bool   `yaml:"idempotentHint"`
	OpenWorld   *bool  `yaml:"openWorldHint"`
	Title       string `yaml:"title"`
}

type apiObject = map[string]any

type apiImport struct {
	doc             apiObject
	budget          *contractBudget
	v30             bool
	securityHeaders map[string]bool
	securityQueries map[string]bool
}

type apiOperation struct {
	method, path    string
	item, operation apiObject
}

var apiVersion = regexp.MustCompile(`^3\.[01]\.[0-9]+$`)
var apiSegment = regexp.MustCompile(`^\{([\pL_][\pL\pN_]*)\}$`)
var apiMethods = []string{"get", "head", "post", "put", "patch", "delete", "options", "trace", "connect"}

func importOpenAPI(data []byte, pins []openAPIPin, prefix string) ([]descriptor, error) {
	budget := &contractBudget{remaining: maxContractWork}
	var node yaml.Node
	// YAML also checks duplicate mapping keys, including in JSON documents.
	d := yaml.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(&node); err != nil {
		return nil, err
	}
	if d.Decode(new(yaml.Node)) != io.EOF {
		return nil, errors.New("expected one OpenAPI document")
	}
	if err := budget.checkYAML(&node, 0); err != nil {
		return nil, err
	}
	var doc apiObject
	if err := node.Decode(&doc); err != nil {
		return nil, err
	}
	if json.Valid(data) {
		// Keep JSON numbers exact for schema bounds and enum values.
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&doc); err != nil {
			return nil, err
		}
	}
	version, _ := doc["openapi"].(string)
	if !apiVersion.MatchString(version) {
		return nil, errors.New("expected OpenAPI 3.0 or 3.1")
	}
	if doc["jsonSchemaDialect"] != nil &&
		doc["jsonSchemaDialect"] != "https://spec.openapis.org/oas/3.1/dialect/base" &&
		doc["jsonSchemaDialect"] != "https://json-schema.org/draft/2020-12/schema" {
		return nil, errors.New("unsupported OpenAPI schema dialect")
	}
	a := apiImport{doc: doc, budget: budget, v30: strings.HasPrefix(version, "3.0."), securityHeaders: map[string]bool{}, securityQueries: map[string]bool{}}
	components, _ := doc["components"].(apiObject)
	schemes, _ := components["securitySchemes"].(apiObject)
	for _, name := range slices.Sorted(maps.Keys(schemes)) {
		scheme, err := a.resolve(schemes[name], "securitySchemes")
		if err != nil {
			return nil, fmt.Errorf("security scheme %q: %w", name, err)
		}
		if scheme["type"] == "apiKey" && (scheme["in"] == "header" || scheme["in"] == "query") {
			header, ok := scheme["name"].(string)
			if !ok || header == "" {
				return nil, fmt.Errorf("security scheme %q: missing api key name", name)
			}
			if err := budget.spend(len(header) / 64); err != nil {
				return nil, fmt.Errorf("security scheme %q: %w", name, err)
			}
			if scheme["in"] == "header" {
				a.securityHeaders[textproto.CanonicalMIMEHeaderKey(header)] = true
			} else {
				a.securityQueries[header] = true
			}
		}
	}

	index := make(map[string][]apiOperation)
	paths, _ := doc["paths"].(apiObject)
	for path, raw := range paths {
		item, _ := raw.(apiObject)
		for _, method := range apiMethods {
			op, _ := item[method].(apiObject)
			if id, ok := op["operationId"].(string); ok && id != "" {
				index[id] = append(index[id], apiOperation{strings.ToUpper(method), path, item, op})
			}
		}
	}
	ids, names := make(map[string]bool), make(map[string]bool)
	operations := make(map[string]bool)
	routes := make([]descriptor, 0, len(pins))
	var diagnostics []error
	for _, pin := range pins {
		var err error
		switch {
		case !namePattern.MatchString(pin.ID) || ids[pin.ID]:
			err = fmt.Errorf("invalid or duplicate explicit route id %q", pin.ID)
		case operations[pin.OperationID]:
			err = errors.New("operation is already pinned")
		case len(index[pin.OperationID]) != 1:
			err = errors.New("operationId must identify exactly one operation in paths")
		default:
			var route descriptor
			route, err = a.route(index[pin.OperationID][0], pin)
			if err == nil && (!namePattern.MatchString(prefix+"."+route.Name) || strings.Contains(route.Name, ".") ||
				route.Name == "" || names[route.Name]) {
				err = fmt.Errorf("invalid or duplicate tool name %q", route.Name)
			}
			if err == nil {
				names[route.Name] = true
				routes = append(routes, route)
			}
		}
		if err != nil {
			diagnostics = append(diagnostics, fmt.Errorf("operationId %q: %w", pin.OperationID, err))
		}
		ids[pin.ID], operations[pin.OperationID] = true, true
	}
	return routes, errors.Join(diagnostics...)
}

// resolve supports the standard local component sections without fetching
// external documents or interpreting siblings of an OpenAPI Reference Object.
func (a apiImport) resolve(raw any, section string) (apiObject, error) {
	seen := make(map[string]bool)
	for {
		if err := a.budget.spend(1); err != nil {
			return nil, err
		}
		obj, ok := raw.(apiObject)
		if !ok {
			return nil, errors.New("expected an OpenAPI object")
		}
		ref, exists := obj["$ref"]
		if !exists {
			return obj, nil
		}
		value, _ := ref.(string)
		key, ok := strings.CutPrefix(value, "#/components/"+section+"/")
		if !ok || strings.ContainsAny(key, "/%") || seen[value] {
			return nil, fmt.Errorf("unsupported or cyclic reference %q", value)
		}
		if err := a.budget.spend(len(obj) + len(value)/64); err != nil {
			return nil, err
		}
		for k := range obj {
			if k != "$ref" && (section == "schemas" || k != "summary" && k != "description") {
				return nil, fmt.Errorf("unsupported sibling of reference %q", value)
			}
		}
		seen[value] = true
		key = strings.NewReplacer("~1", "/", "~0", "~").Replace(key)
		components, _ := a.doc["components"].(apiObject)
		items, _ := components[section].(apiObject)
		raw = items[key]
	}
}

func closedObject(properties apiObject, required []string) apiObject {
	obj := apiObject{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) != 0 {
		obj["required"] = required
	}
	return obj
}

func (a apiImport) route(op apiOperation, pin openAPIPin) (descriptor, error) {
	if op.method == http.MethodTrace || op.method == http.MethodConnect {
		return descriptor{}, fmt.Errorf("unsupported HTTP method %s", op.method)
	}
	r := descriptor{RouteID: pin.ID, Name: pin.Name, Method: op.method, Pattern: op.path}
	if r.Name == "" {
		r.Name = pin.OperationID
	}
	r.Description, _ = op.operation["description"].(string)
	if r.Description == "" {
		r.Description, _ = op.operation["summary"].(string)
	}
	if pin.Description != nil {
		r.Description = *pin.Description
	}
	readOnly := op.method == http.MethodGet || op.method == http.MethodHead
	destructive := !readOnly
	effects := map[string]any{"readOnlyHint": readOnly, "destructiveHint": destructive}
	if e := pin.Annotations; e != nil {
		if e.ReadOnly != nil {
			effects["readOnlyHint"], effects["destructiveHint"] = *e.ReadOnly, !*e.ReadOnly
		}
		if e.Destructive != nil {
			effects["destructiveHint"] = *e.Destructive
		}
		if e.OpenWorld != nil {
			effects["openWorldHint"] = *e.OpenWorld
		}
		effects["idempotentHint"], effects["title"] = e.Idempotent, e.Title
	}
	if err := a.budget.spend(1 + (len(r.Description)+len(op.path))/64); err != nil {
		return r, err
	}
	r.Annotations, _ = json.Marshal(effects)

	if !strings.HasPrefix(op.path, "/") || strings.HasPrefix(op.path, "//") ||
		strings.ContainsAny(op.path, "?#%\\ \t\r\n") || !validPattern(op.method+" "+op.path) || op.item["$ref"] != nil {
		return r, errors.New("unsupported path template")
	}
	pathKeys := make(map[string]bool)
	for _, segment := range strings.Split(op.path[1:], "/") {
		if match := apiSegment.FindStringSubmatch(segment); match != nil {
			pathKeys[match[1]] = true
		} else if strings.ContainsAny(segment, "{}") || segment == "." || segment == ".." {
			return r, errors.New("unsupported path template")
		}
	}
	params, err := a.parameters(op)
	if err != nil {
		return r, err
	}
	properties := apiObject{}
	var required []string
	for _, group := range []struct {
		location, name string
		bindings       *map[string]string
	}{{"path", "path", &r.Bindings.Path}, {"query", "query", &r.Bindings.Query}, {"header", "headers", &r.Bindings.Headers}} {
		fields := apiObject{}
		var requiredFields []string
		for _, key := range slices.Sorted(maps.Keys(params[group.location])) {
			param := params[group.location][key]
			name := param["name"].(string)
			schema, err := a.parameterSchema(param, group.location, key)
			if err != nil {
				return r, fmt.Errorf("%s parameter %q: %w", group.location, name, err)
			}
			needed := param["required"] == true
			if group.location == "path" {
				if !pathKeys[name] || !needed {
					return r, fmt.Errorf("path parameter %q must be required and appear in the template", name)
				}
				delete(pathKeys, name)
			}
			if *group.bindings == nil {
				*group.bindings = make(map[string]string)
			}
			(*group.bindings)[name], fields[name] = name, schema
			if needed {
				requiredFields = append(requiredFields, name)
			}
		}
		if len(fields) != 0 {
			properties[group.name] = closedObject(fields, requiredFields)
		}
		if len(requiredFields) != 0 {
			required = append(required, group.name)
		}
	}
	if len(pathKeys) != 0 {
		return r, errors.New("missing path parameter binding")
	}
	if raw, exists := op.operation["requestBody"]; exists {
		body, err := a.resolve(raw, "requestBodies")
		if err != nil {
			return r, err
		}
		schema, err := a.mediaSchema(body)
		if err != nil {
			return r, fmt.Errorf("request body: %w", err)
		}
		if body["required"] == true {
			required = append(required, "body")
		}
		properties["body"], r.Bindings.Body = schema, "json"
	}
	status, output, err := a.response(op)
	if err != nil {
		return r, err
	}
	r.Status = status
	r.InputSchema, err = compileImportedSchema(closedObject(properties, required))
	if err != nil {
		return r, fmt.Errorf("input schema: %w", err)
	}
	r.OutputSchema, err = compileImportedSchema(output)
	if err != nil {
		return r, fmt.Errorf("output schema: %w", err)
	}
	return r, nil
}

func (a apiImport) parameters(op apiOperation) (map[string]map[string]apiObject, error) {
	result := make(map[string]map[string]apiObject)
	for _, source := range []apiObject{op.item, op.operation} {
		raw, exists := source["parameters"]
		if !exists {
			continue
		}
		list, ok := raw.([]any)
		if !ok {
			return nil, errors.New("parameters must be a list")
		}
		seen := make(map[[2]string]bool)
		for _, item := range list {
			param, err := a.resolve(item, "parameters")
			if err != nil {
				return nil, err
			}
			name, _ := param["name"].(string)
			location, _ := param["in"].(string)
			if name == "" || !slices.Contains([]string{"path", "query", "header"}, location) {
				return nil, fmt.Errorf("unsupported parameter %q in %q", name, location)
			}
			key := name
			if location == "header" {
				key = textproto.CanonicalMIMEHeaderKey(name)
			}
			if err := a.budget.spend(len(name) / 64); err != nil {
				return nil, err
			}
			pair := [2]string{location, key}
			if seen[pair] {
				return nil, fmt.Errorf("duplicate %s parameter %q", location, name)
			}
			seen[pair] = true
			if result[location] == nil {
				result[location] = make(map[string]apiObject)
			}
			result[location][key] = param
		}
	}
	return result, nil
}

func (a apiImport) parameterSchema(param apiObject, location, name string) (apiObject, error) {
	if location == "header" && (!dispatch.FunctionalHeader(name) || a.securityHeaders[name] || name == "Accept") {
		return nil, errors.New("reserved or security header")
	}
	if location == "query" && a.securityQueries[name] {
		return nil, errors.New("security query parameter")
	}
	style := "simple"
	if location == "query" {
		style = "form"
	}
	if v, set := param["style"]; set && v != style || param["allowReserved"] == true ||
		param["allowEmptyValue"] == true || param["content"] != nil {
		return nil, errors.New("unsupported parameter serialization")
	}
	schema, err := a.schema(param["schema"], 0)
	if err != nil {
		return nil, err
	}
	if scalarSchema(schema) {
		return schema, nil
	}
	explode, explicit := param["explode"]
	if location == "query" && schema["type"] == "array" && (!explicit || explode == true) {
		items, _ := schema["items"].(apiObject)
		if scalarSchema(items) {
			// A repeated query parameter cannot represent an empty array.
			minItems, exists := schema["minItems"]
			if !exists || fmt.Sprint(minItems) == "0" {
				schema["minItems"] = 1
			}
			return schema, nil
		}
	}
	return nil, errors.New("expected a scalar or a repeated query array of scalars")
}

func scalarSchema(schema apiObject) bool {
	t, _ := schema["type"].(string)
	return slices.Contains([]string{"boolean", "integer", "number", "string"}, t)
}

func (a apiImport) mediaSchema(obj apiObject) (apiObject, error) {
	content, _ := obj["content"].(apiObject)
	media, ok := content["application/json"].(apiObject)
	if !ok || media["encoding"] != nil {
		return nil, errors.New("expected application/json with a supported schema")
	}
	return a.schema(media["schema"], 0)
}

func (a apiImport) response(op apiOperation) (int, apiObject, error) {
	responses, _ := op.operation["responses"].(apiObject)
	if err := a.budget.spend(len(responses)); err != nil {
		return 0, nil, err
	}
	status := 0
	var response apiObject
	for _, key := range slices.Sorted(maps.Keys(responses)) {
		if key == "2XX" {
			return 0, nil, errors.New("expected an explicit 2xx response status")
		}
		code, err := strconv.Atoi(key)
		if err != nil || len(key) != 3 || code < 200 || code > 299 {
			continue
		}
		if status != 0 {
			return 0, nil, errors.New("expected exactly one 2xx response")
		}
		status = code
		response, err = a.resolve(responses[key], "responses")
		if err != nil {
			return 0, nil, err
		}
	}
	switch {
	case status == 0:
		return 0, nil, errors.New("missing 2xx response")
	case status == http.StatusNoContent || op.method == http.MethodHead:
		return status, closedObject(apiObject{"status": apiObject{"type": "integer", "const": status}}, []string{"status"}), nil
	default:
		schema, err := a.mediaSchema(response)
		if err != nil {
			return 0, nil, fmt.Errorf("response %d: %w", status, err)
		}
		return status, closedObject(apiObject{"data": schema}, []string{"data"}), nil
	}
}

func compileImportedSchema(schema apiObject) (json.RawMessage, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	const location = "https://netman.invalid/imported-schema"
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	// Compile the same representation the runtime will receive.
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if err := c.AddResource(location, value); err != nil {
		return nil, err
	}
	_, err = c.Compile(location)
	return raw, err
}
