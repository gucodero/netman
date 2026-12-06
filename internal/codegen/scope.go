package codegen

import (
	"fmt"

	"github.com/gucodero/netman/internal/analysis"
)

// ScopeFilename is the name of the file with the NewmanScope that netman
// declares in the output package.
const ScopeFilename = "netman_scope_gen.go"

// Scope returns netman_scope_gen.go for the package pkg: NewmanScope, which
// tells newman what each request brings to its scope. Its content does not
// depend on the application, so the file that newman reads in the overlay
// is the one that netman writes, and the positions that newman reports in it
// are those of the file on disk. The imports take names reserved for netman
// (NT005), which no declaration of the package can take.
func Scope(pkg string) []byte {
	return fmt.Appendf(nil, `%s

package %s

import (
	netmancontext "context"
	netmanhttp "net/http"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with its context and the request.
func NewmanScope(ctx netmancontext.Context, r *netmanhttp.Request) {}
`, analysis.Header, pkg)
}

// AppScope returns netman_scope_gen.go for the package pkg when the
// application declares NewmanScope there (NT010): the header and the
// package clause, without NewmanScope. netman writes it instead of removing
// the file: go generate reads the files of the package after it runs netman
// in one of them, and fails on one that is gone. Its content does not depend
// on what was on disk, so -check gives the same with or without the file.
func AppScope(pkg string) []byte {
	return fmt.Appendf(nil, `%s

package %s

// The application declares NewmanScope (NT010): netman declares it here
// once that one is deleted.
`, analysis.Header, pkg)
}
