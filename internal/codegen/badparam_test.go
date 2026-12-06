package codegen

import (
	"errors"
	"go/types"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/analysis"
)

// TestBadParamTexts ties two texts that are written apart: what the
// generated code says of a parameter that cannot be read, a literal in
// netman_gen.go, and what the runtime says of the same value in the body.
// A client reads the same words for the same mistake wherever it is: only
// the range of an integer, which the body does not tell, is added.
func TestBadParamTexts(t *testing.T) {
	call := regexp.MustCompile(`\.BadParam\("query", "v", ("(?:[^"\\]|\\.)*")\)`)
	for _, c := range []struct {
		name string
		kind analysis.Kind
		elem types.BasicKind
		bits int
		into any    // a struct to read {"v":"x"} into
		more string // what the parameter adds
	}{
		{"bool", analysis.Bool, types.Bool, 0, new(struct{ V bool }), ""},
		{"float64", analysis.Float, types.Float64, 64, new(struct{ V float64 }), ""},
		{"float32", analysis.Float, types.Float32, 32, new(struct{ V float32 }), ""},
		{"int", analysis.Int, types.Int, 0, new(struct{ V int }), ""},
		{"int64", analysis.Int, types.Int64, 64, new(struct{ V int64 }), ""},
		{"int8", analysis.Int, types.Int8, 8, new(struct{ V int8 }), " from -128 to 127"},
		{"uint", analysis.Uint, types.Uint, 0, new(struct{ V uint }), " from 0"},
		{"uint16", analysis.Uint, types.Uint16, 16, new(struct{ V uint16 }), " from 0 to 65535"},
	} {
		g := newGenerator(&analysis.Program{Out: types.NewPackage("example.com/app", "main")})
		g.parse("out.V", analysis.Param{In: "query", Key: "v", Kind: c.kind, Elem: types.Typ[c.elem], Bits: c.bits}, "v")
		m := call.FindStringSubmatch(g.buf.String())
		if m == nil {
			t.Errorf("%s: the generated code has no BadParam:\n%s", c.name, g.buf.String())
			continue
		}
		ofParam, _ := strconv.Unquote(m[1])

		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"V":"x"}`))
		var p *netman.Problem
		if err := netman.DecodeJSON(r, c.into); !errors.As(err, &p) || len(p.Errors) != 1 {
			t.Errorf("%s: DecodeJSON returned %v, want a problem with one invalid value", c.name, err)
			continue
		}
		if ofBody := p.Errors[0].Detail; ofParam != ofBody+c.more {
			t.Errorf("%s: a parameter says %q, and the same value in the body, %q", c.name, ofParam, ofBody)
		}
	}
}
