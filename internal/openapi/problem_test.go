package openapi

import (
	"errors"
	"go/types"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gucodero/tagman"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/analysis"
)

// The schema Problem and the error responses of an operation are written
// here by hand, apart from the runtime that answers them. These tests tie
// the two: they fail when the runtime writes what openapi.json does not say.

// fullProblem is a problem with every field set, which a test checks: a new
// field of netman.Problem or of netman.InvalidParam has to be set here, and
// then it has to be in the schema.
func fullProblem() *netman.Problem {
	return &netman.Problem{
		Status: http.StatusUnprocessableEntity,
		Type:   "https://example.com/problems/invalid",
		Title:  "Invalid request",
		Detail: "the request has invalid values",
		Errors: []netman.InvalidParam{{In: "body", Name: "limit", Pointer: "#/items/2/sku", Rule: "min", Params: []string{"1"}, Detail: "must be 1 or more"}},
		Cause:  errors.New("the cause"),
	}
}

func keys(v any) []string { return slices.Sorted(maps.Keys(v.(map[string]any))) }

func strs(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	slices.Sort(out)
	return out
}

// TestProblemSchema compares the schema Problem with what the runtime
// writes for a netman.Problem: its properties are the fields of a problem
// that has them all, and the required ones, those of a problem that has
// only its status.
func TestProblemSchema(t *testing.T) {
	full := fullProblem()
	for _, v := range []reflect.Value{reflect.ValueOf(*full), reflect.ValueOf(full.Errors[0])} {
		for i := range v.NumField() {
			if v.Field(i).IsZero() {
				t.Fatalf("fullProblem does not set %s.%s", v.Type().Name(), v.Type().Field(i).Name)
			}
		}
	}
	schema := asJSON(t, problemSchema()).(map[string]any)
	item := schema["properties"].(map[string]any)["errors"].(map[string]any)["items"].(map[string]any)
	written := asJSON(t, full).(map[string]any)
	least := asJSON(t, &netman.Problem{Status: http.StatusNotFound})
	for _, c := range []struct {
		name        string
		schema      map[string]any
		full, least any
	}{
		{"Problem", schema, written, least},
		{"InvalidParam", item, written["errors"].([]any)[0], asJSON(t, netman.InvalidParam{})},
	} {
		if got, want := keys(c.schema["properties"]), keys(c.full); !slices.Equal(got, want) {
			t.Errorf("%s: the schema has the properties %q; the runtime writes %q", c.name, got, want)
		}
		if got, want := strs(c.schema["required"]), keys(c.least); !slices.Equal(got, want) {
			t.Errorf("%s: the schema requires %q; the runtime always writes %q", c.name, got, want)
		}
	}
	check := checker{t, nil}
	for _, v := range []any{written, least} {
		if !check.valid(schema, v) {
			t.Errorf("%s is not valid against the schema Problem", asJSONText(v))
		}
	}
}

// TestProblemResponses compares the error responses of an operation with
// the problems of the runtime for what its route reads: BadParam for a
// parameter, DecodeJSON for the body and Invalid for the Validate method.
// Each of those problems is valid against the schema Problem.
func TestProblemResponses(t *testing.T) {
	schema := asJSON(t, problemSchema())
	// status is the status of the problem that err is, as the key of its
	// response.
	status := func(err error) string {
		t.Helper()
		var p *netman.Problem
		if !errors.As(err, &p) {
			t.Fatalf("%v is not a problem", err)
		}
		if written := asJSON(t, p); !(checker{t, nil}).valid(schema, written) {
			t.Errorf("%s is not valid against the schema Problem", asJSONText(written))
		}
		return strconv.Itoa(p.Status)
	}
	decode := func(contentType, body string) error {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", contentType)
		r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 32)
		var v struct {
			N int `json:"n"`
		}
		return netman.DecodeJSON(r, &v)
	}
	ofParam := []string{status(netman.BadParam("query", "limit", "must be an integer"))}
	ofBody := []string{
		status(decode("text/plain", `{}`)),
		status(decode("application/json", `{"n":1}`+strings.Repeat(" ", 64))),
		status(decode("application/json", ``)),
		status(decode("application/json", `{"n":`)),
		status(decode("application/json", `{"n":1}{}`)),
		status(decode("application/json", `{"n":"x"}`)),
		status(decode("application/json", `{"m":1}`)),
	}
	ofValidate := []string{status(netman.Invalid(tagman.Errors{
		{Path: tagman.Path{tagman.Field("limit")}, Rule: "min", Params: []string{"1"}, Err: errors.New("must be 1 or more")},
		{Path: tagman.Path{tagman.Field("Body"), tagman.Field("name")}, Rule: "required", Err: errors.New("is required")},
		{Err: errors.New("is not valid")},
	}, []netman.Param{{Field: "limit", In: "query", Name: "limit"}, {Field: "Body", In: "body"}}))}

	pkg := types.NewPackage("example.com/app", "main")
	controller := types.NewNamed(types.NewTypeName(0, pkg, "UsersController", nil), types.NewStruct(nil, nil), nil)
	param := analysis.Param{Field: analysis.Field{Name: "Limit", Type: types.Typ[types.Int]}, In: "query", Key: "limit", Kind: analysis.Int, Elem: types.Typ[types.Int]}
	body := &analysis.Field{Name: "Body", Type: types.Typ[types.String]}
	for _, c := range []struct {
		name  string
		route analysis.Route
		want  [][]string
	}{
		{"reads nothing", analysis.Route{}, nil},
		{"a parameter", analysis.Route{Params: []analysis.Param{param}}, [][]string{ofParam}},
		{"a body", analysis.Route{Body: body}, [][]string{ofBody}},
		{"a body with Validate", analysis.Route{Body: body, BodyValidate: true}, [][]string{ofBody, ofValidate}},
		{"a request with Validate", analysis.Route{Validate: true}, [][]string{ofValidate}},
		{"all of it", analysis.Route{Params: []analysis.Param{param}, Body: body, Validate: true}, [][]string{ofParam, ofBody, ofValidate}},
	} {
		r := c.route
		r.Method, r.Pattern, r.Func, r.Type = "POST", "/users", "UsersControllerCreate", controller
		r.In, r.Out, r.Status = types.NewStruct(nil, nil), types.Typ[types.String], http.StatusCreated
		responses := newGenerator(nil).operation(&r)["responses"].(object)
		var got []string
		for key := range responses {
			if key != "default" && key != strconv.Itoa(r.Status) {
				got = append(got, key)
			}
		}
		slices.Sort(got)
		want := slices.Concat(c.want...)
		slices.Sort(want)
		if want = slices.Compact(want); !slices.Equal(got, want) {
			t.Errorf("%s: the operation has the error responses %q; the runtime answers %q", c.name, got, want)
		}
	}
}
