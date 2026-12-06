package netman

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/gucodero/tagman"
)

func TestProblemJSON(t *testing.T) {
	for _, tt := range []struct {
		p    *Problem
		want string
	}{
		{NotFound("user %d does not exist", 7), `{"type":"about:blank","title":"Not Found","status":404,"detail":"user 7 does not exist"}`},
		{&Problem{Status: 409, Type: "https://example.com/dup", Title: "Duplicate"}, `{"type":"https://example.com/dup","title":"Duplicate","status":409}`},
		{BadParam("query", "limit", "must be an integer"), `{"type":"about:blank","title":"Bad Request","status":400,"detail":"the request has a malformed query parameter","errors":[{"in":"query","name":"limit","detail":"must be an integer"}]}`},
	} {
		t.Run(tt.p.title(), func(t *testing.T) {
			got, err := json.Marshal(tt.p)
			if err != nil || string(got) != tt.want {
				t.Errorf("JSON = %s, %v\nwant %s", got, err, tt.want)
			}
		})
	}
	cause := errors.New("db down")
	p := Conflict("taken").WithCause(cause)
	if !errors.Is(p, cause) || p.Error() != "409 Conflict: taken: db down" {
		t.Errorf("WithCause: %v", p)
	}
}

// TestProblemByValue checks that a Problem that is not a pointer is written
// as the body of its response too, without its cause.
func TestProblemByValue(t *testing.T) {
	p := Conflict("taken").WithCause(errors.New("db: private"))
	const want = `{"type":"about:blank","title":"Conflict","status":409,"detail":"taken"}`
	if got, err := json.Marshal(*p); err != nil || string(got) != want {
		t.Errorf("JSON = %s, %v\nwant %s", got, err, want)
	}
	got, err := json.Marshal(map[string][]Problem{"problems": {*p}})
	if err != nil || string(got) != `{"problems":[`+want+`]}` {
		t.Errorf("JSON = %s, %v\nwant it with %s", got, err, want)
	}
}

// TestProblemRoundTrip checks that encoding/json reads the body of a
// problem back into a Problem, as the client that netman generates for
// tests does: each member is named as its field.
func TestProblemRoundTrip(t *testing.T) {
	sent := &Problem{
		Status: 422, Type: "https://example.com/invalid", Title: "Invalid", Detail: "the request has invalid values",
		Errors: []InvalidParam{
			{In: "body", Pointer: "#/items/2/sku", Rule: "min", Params: []string{"1"}, Detail: "must be at least 1"},
			{In: "query", Name: "limit", Detail: "must be an integer"},
		},
		Cause: errors.New("private"),
	}
	body, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	var got Problem
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	want := *sent
	want.Cause = nil // it is not sent
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v\nfrom %s", got, want, body)
	}

	// The type and the title that a problem does not set come back as the
	// client saw them.
	body, _ = json.Marshal(NotFound("no user"))
	got = Problem{}
	if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, Problem{Status: 404, Type: "about:blank", Title: "Not Found", Detail: "no user"}) {
		t.Errorf("read %+v, %v\nfrom %s", got, err, body)
	}
}

// TestConstructors checks the status of the problem of each constructor.
func TestConstructors(t *testing.T) {
	for status, problem := range map[int]func(string, ...any) *Problem{
		400: BadRequest, 401: Unauthorized, 403: Forbidden, 404: NotFound,
		409: Conflict, 422: Unprocessable, 429: TooManyRequests,
	} {
		if p := problem("user %d", 7); p.Status != status || p.Detail != "user 7" {
			t.Errorf("%d: %+v", status, p)
		}
	}
	if p := NewProblem(418, "no %s", "coffee"); p.Status != 418 || p.Detail != "no coffee" || p.Error() != "418 I'm a teapot: no coffee" {
		t.Errorf("NewProblem: %+v", p)
	}
}

func TestInvalid(t *testing.T) {
	params := []Param{{Field: "ID", In: "path", Name: "id"}, {Field: "Body", In: "body"}, {Field: "Limit", In: "query", Name: "limit"}}
	var errs tagman.Errors
	errs.Add(tagman.Path{tagman.Field("ID")}, "min", []string{"1"}, errors.New("must be at least 1"))
	errs.Add(tagman.Path{tagman.Field("Body"), tagman.Field("items"), tagman.Index(2), tagman.Field("sku")}, "required", nil, errors.New("is required"))
	errs.Nested(nil, errors.New("end must be after start"))
	err := Invalid(errs, params)
	var p *Problem
	if !errors.As(err, &p) || p.Status != 422 {
		t.Fatalf("Invalid = %v", err)
	}
	got, _ := json.Marshal(p.Errors)
	want := `[{"in":"path","name":"id","rule":"min","params":["1"],"detail":"must be at least 1"},` +
		`{"in":"body","pointer":"#/items/2/sku","rule":"required","detail":"is required"},` +
		`{"in":"body","pointer":"#","detail":"end must be after start"}]`
	if string(got) != want {
		t.Errorf("errors:\n%s\nwant\n%s", got, want)
	}
	other := errors.New("other")
	if Invalid(other, params) != other {
		t.Error("Invalid changed an error that is not from tagman")
	}
}
