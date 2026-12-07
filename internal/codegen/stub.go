package codegen

import (
	"fmt"

	"github.com/gucodero/netman/internal/analysis"
)

// Stub returns a netman_gen.go for the package pkg that declares, without
// doing anything, every identifier of netman_gen.go that does not depend on
// the routes. tagman, newman and the analysis of netman load the
// application with it in the place of the real file, which does not exist
// yet or is out of date, so that the code of the application that calls
// netmanConfig compiles. It also declares serve so that a leftover
// reference gets NT011. It declares no init, which no code can name.
//
// Apart from serve, it must declare what Generate declares, with the same signatures:
// TestStub compares them.
func Stub(pkg string) []byte {
	return fmt.Appendf(nil, `%s

package %s

import (
	"net/http"

	"github.com/gucodero/netman"
)

func serve() int { return 0 }

func netmanConfig() (netman.Config, error) { return netman.Config{}, nil }

func netmanHandler() http.Handler { return nil }

func netmanRouter() (http.Handler, error) { return nil, nil }

func netmanOpenAPI(w http.ResponseWriter, r *http.Request) {}

const netmanOpenAPISpec = ""
`, analysis.Header, pkg)
}
