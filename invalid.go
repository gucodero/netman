package netman

import (
	"errors"
	"net/http"

	"github.com/gucodero/tagman"
)

// Param says where a field of a request struct comes from: the field named
// Field in the paths of tagman (its JSON name, or its Go name without one),
// read In the body, path, query, headers or cookies as Name. Generated code
// declares the params of each route, for Invalid.
type Param struct {
	Field string
	In    string
	Name  string
}

// Invalid turns err, returned by the Validate method of a request struct
// whose fields are params, into a 422 Problem with one InvalidParam per field
// that failed. An error that does not come from tagman is returned as it is.
// Generated code calls it.
func Invalid(err error, params []Param) error {
	var errs tagman.Errors
	if !errors.As(err, &errs) {
		return err
	}
	p := &Problem{Status: http.StatusUnprocessableEntity, Detail: "the request has invalid values"}
	for _, fe := range errs {
		p.Errors = append(p.Errors, invalidParam(fe, params))
	}
	return p
}

// invalidParam places fe in the request: a field of the body at its JSON
// Pointer, or a parameter by its name. An error without a field of the
// request, from its validate method, is placed at the root of the body.
func invalidParam(fe *tagman.FieldError, params []Param) InvalidParam {
	ip := InvalidParam{In: "body", Pointer: "#" + fe.Path.Pointer(), Rule: fe.Rule, Params: fe.Params, Detail: fe.Err.Error()}
	if len(fe.Path) == 0 || fe.Path[0].Kind != tagman.FieldSegment {
		return ip
	}
	for _, param := range params {
		switch {
		case fe.Path[0].Name != param.Field:
		case param.In == "body":
			ip.Pointer = "#" + fe.Path[1:].Pointer()
			return ip
		default:
			ip.In, ip.Name, ip.Pointer = param.In, param.Name, ""
			return ip
		}
	}
	return ip
}

// BadParam is the 400 of a parameter In the path, query, headers or
// cookies, called name, that cannot be read: want says what it must be, as
// in "must be an integer". Generated code calls it.
func BadParam(in, name, want string) *Problem {
	return &Problem{
		Status: http.StatusBadRequest,
		Detail: "the request has a malformed " + in + " parameter",
		Errors: []InvalidParam{{In: in, Name: name, Detail: want}},
	}
}
