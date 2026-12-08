package main

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/testmod"
)

func TestStandaloneLocalMCP(t *testing.T) {
	if testing.Short() {
		t.Skip("generates and compiles two commands")
	}
	for _, serverFirst := range []bool{true, false} {
		name := "mcp-first"
		if serverFirst {
			name = "server-first"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			testmod.Prepare(t, dir)
			write := func(name, src string) {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			read := func(name string) []byte {
				t.Helper()
				src, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return src
			}
			run := func(args ...string) {
				t.Helper()
				if code, stdout, stderr := netman(dir, args...); code != 0 {
					t.Fatalf("%v: exit %d\n%s%s", args, code, stdout, stderr)
				}
			}
			goRun := func(args ...string) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "go", args...)
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go %v: %v\n%s", args, err, out)
				}
			}
			const rules = `version: 1
rules:
  - structs: "OrdersMCP"
    lifetime: auto
  - structs: "OrdersController"
    lifetime: auto
  - funcs: "NewRepository"
    lifetime: singleton
  - funcs: "NewCallContext"
    lifetime: scoped
`
			write("newman.yaml", rules)
			write("cmd/server/main.go", `//netman:mcp /mcp
package main
import (
	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)
func main() { netman.Run() }
func NetmanMCP(*mcp.Config) error { return nil }
`)
			const apiFile = "internal/orders/api/orders.go"
			const api = `package api
import (
	"context"
	"errors"
	"net/http"
	"example.com/app/internal/platform"
)
type OrdersController struct { request *http.Request }

//netman:get /orders
//netman:mcp
func (*OrdersController) List(context.Context, struct{}) (string, error) { return "", nil }

type OrdersMCP struct { repo *platform.Repository; call *platform.CallContext }
type Input struct { Value string ` + "\x60" + `json:"value" validate:"required"` + "\x60" + ` }

//netman:tool
func (m *OrdersMCP) Read(ctx context.Context, in Input) (string, error) {
	if m.call.Context != ctx { return "", errors.New("wrong operation scope") }
	return m.repo.Prefix + in.Value, nil
}
`
			write(apiFile, api)
			write("internal/platform/repo.go", `package platform
import ("context"; "os")
type Repository struct { Prefix string }
var Closed int
func NewRepository() *Repository { return &Repository{Prefix: os.Getenv("MCP_PREFIX")} }
func (*Repository) Close() error { Closed++; return nil }
type CallContext struct { Context context.Context }
func NewCallContext(ctx context.Context) *CallContext { return &CallContext{Context: ctx} }
type Backend interface { Backend() }
`)
			const pinned = `{"x-generator":"netman","version":1,"routes":[]}`
			write("routes.json", pinned)
			goRun("mod", "edit", "-tool=github.com/gucodero/netman/cmd/netman")
			goRun("mod", "tidy")
			if serverFirst {
				run("./...")
				run("mcp", "init", "-remote", "-local", "-manifest", "routes.json", "./cmd/mcp")
			} else {
				// Enable local registration on an existing standalone scaffold.
				run("mcp", "init", "-remote", "-manifest", "routes.json", "./cmd/mcp")
				main := read("cmd/mcp/main.go")
				write("cmd/mcp/main.go", strings.Replace(string(main), "mcp generate -remote .", "mcp generate -remote -local .", 1))
				run("mcp", "generate", "-remote", "-local", "./cmd/mcp")
			}
			const aGraph = "cmd/server/newman_gen.go"
			const bGraph = "cmd/mcp/newman_gen.go"
			const shared = "internal/orders/api/newman_structs_gen.go"
			const local = "cmd/mcp/mcp_local_gen.go"
			const bMain = "cmd/mcp/main.go"
			b, constructors, adapters := read(bGraph), read(shared), read(local)
			if bytes.Contains(b, []byte("OrdersController")) {
				t.Fatal("the B graph contains the HTTP controller")
			}
			if !serverFirst {
				run("./...")
			}
			a := read(aGraph)
			run("mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
			if code, stdout, stderr := netman(dir, "-inspect", "./..."); code != 0 || !strings.Contains(stdout, "orders_read") {
				t.Fatalf("inspect did not show the local operation: %d %s %s", code, stdout, stderr)
			}
			if !bytes.Equal(a, read(aGraph)) || !bytes.Equal(b, read(bGraph)) ||
				!bytes.Equal(constructors, read(shared)) || !bytes.Equal(adapters, read(local)) {
				t.Fatal("a generation changed a sibling graph or shared output")
			}
			if string(read("cmd/mcp/mcp.pinned.json")) != pinned {
				t.Fatal("pinned manifest was changed")
			}
			goRun("build", "./cmd/server", "./cmd/mcp")
			if serverFirst {
				write("gateway/mcp.json", string(read("cmd/server/mcp.json")))
				write("gateway/gateway.yaml", `services:
  - name: orders
    url: https://orders.example
    prefix: orders
    manifest: mcp.json
`)
				run("mcp", "gateway", "generate", "./gateway")
				gateway := read("gateway/mcp_gateway_gen.go")
				if !bytes.Contains(gateway, []byte("OrdersControllerList")) || bytes.Contains(gateway, []byte("orders_read")) {
					t.Fatal("the gateway must import only the HTTP operation")
				}

				// The hook can reuse an importable singleton configured by B.
				configured := strings.Replace(string(read(bMain)), "import (", "import (\n\t\"encoding/json\"\n\t\"example.com/app/internal/platform\"", 1)
				configured = strings.Replace(configured, "NetmanMCP(c *mcp.Config)", "NetmanMCP(c *mcp.Config, repo *platform.Repository)", 1)
				configured = strings.Replace(configured, "return errors.New(", localTestHook+"\nreturn errors.New(", 1)
				write(bMain, configured)
				write("cmd/mcp/local_test.go", localLifecycleTest)
				run("mcp", "generate", "-remote", "-local", "./cmd/mcp")
				// Newman singletons live for one process lifetime.
				goRun("test", "./cmd/mcp", "-run", "^TestCallWithoutAPI$")
				goRun("test", "./cmd/mcp", "-run", "^TestUnconfiguredHook$")
				goRun("test", "./cmd/mcp", "-run", "^TestStandaloneAuthenticationRequired$")
				goRun("test", "./cmd/mcp", "-run", "^TestStandaloneHookCollision$")
				goRun("test", "./cmd/mcp", "-run", "^TestStandaloneAuthorizationRequired$")

				// Snapshot the whole fixture, including B, the shared generators,
				// the command entry points and the inputs as edited for each check.
				snapshot := func() map[string]string {
					t.Helper()
					files := map[string]string{}
					err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
						if err == nil && !entry.IsDir() {
							files[name] = string(read(name))
						}
						return err
					})
					if err != nil {
						t.Fatal(err)
					}
					return files
				}
				for _, tc := range []struct{ name, file, change, stale string }{
					{"newman rule", "newman.yaml", strings.Replace(rules, "lifetime: scoped", "lifetime: factory", 1), bGraph},
					{"pinned manifest", "cmd/mcp/mcp.pinned.json", string(read("cmd/server/mcp.json")), "mcp_client_gen.go"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						original := string(read(tc.file))
						defer write(tc.file, original)
						write(tc.file, tc.change)
						before := snapshot()
						code, _, stderr := netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
						if code != 1 || !strings.Contains(stderr, tc.stale+" is missing or out of date") {
							t.Fatalf("expected %s drift, got %d: %s", tc.stale, code, stderr)
						}
						if after := snapshot(); !maps.Equal(before, after) {
							t.Fatal("check changed the fixture")
						}
					})
				}

				write(bGraph, "package main\n")
				code, _, stderr := netman(dir, "mcp", "generate", "-remote", "-local", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "NT507") || !strings.Contains(stderr, bGraph) || string(read(bGraph)) != "package main\n" {
					t.Fatalf("foreign Newman destination changed, got %d: %s", code, stderr)
				}
				write(bGraph, string(b))
				run("mcp", "generate", "-remote", "-local", "./cmd/mcp")

				write("newman.yaml", strings.Replace(rules, "  - structs: \"OrdersMCP\"\n    lifetime: auto\n", "", 1))
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "newman: no module matches root *example.com/app/internal/orders/api.OrdersMCP (NM409)") ||
					!strings.Contains(stderr, apiFile+":14:6: netman: mcp receiver needs a struct module rule in newman.yaml (NT513)") {
					t.Fatalf("expected original NM409 and positioned NT513, got %d: %s", code, stderr)
				}
				write("newman.yaml", rules)
				current := read(local)
				write(apiFile, strings.Replace(api, "repo *platform.Repository", "repo *platform.Repository; request *http.Request", 1))
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
				original := regexp.MustCompile(`internal/orders/api/orders.go:14:[0-9]+: newman: no provider for \*http.Request, required by parameter request of .*OrdersMCP.* \(NM401\)`)
				if code != 1 || !original.MatchString(stderr) || !strings.Contains(stderr, "NT512") ||
					!strings.Contains(stderr, "dependency path:") || !strings.Contains(stderr, "parameter request") {
					t.Fatalf("expected NT512 with dependency chain, got %d: %s", code, stderr)
				}
				write(apiFile, strings.Replace(api, "repo *platform.Repository", "repo *platform.Repository; backend platform.Backend", 1))
				server := string(read("cmd/server/main.go"))
				write("cmd/server/main.go", strings.Replace(server, "import (", "import (\n\"example.com/app/internal/platform\"", 1)+`
type serverBackend struct{}
func (serverBackend) Backend() {}
func NewBackendSingleton() platform.Backend { return serverBackend{} }
`)
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "NT512") || !strings.Contains(stderr, "platform.Backend") || !strings.Contains(stderr, "OrdersMCP") {
					t.Fatalf("expected NT512 for the server-only provider, got %d: %s", code, stderr)
				}
				write("cmd/server/main.go", server)
				write(apiFile, strings.Replace(api, "//netman:tool\n", "", 1))
				write("internal/orders/api/tagged.go", `//go:build localextra

package api
import "context"

//netman:tool
func (*OrdersMCP) Extra(context.Context, Input) (string, error) { return "", nil }
`)
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "out of date") || !bytes.Equal(current, read(local)) {
					t.Fatalf("expected drift without changes, got %d: %s", code, stderr)
				}
				run("mcp", "generate", "-remote", "-local", "./cmd/mcp")
				if bytes.Contains(read(local), []byte("orders_read")) {
					t.Fatal("retired operation still registered")
				}
				t.Setenv("GOFLAGS", "-tags=localextra")
				run("mcp", "generate", "-remote", "-local", "./cmd/mcp")
				if !bytes.Contains(read(local), []byte("orders_extra")) {
					t.Fatal("effective build tag did not add the tagged operation")
				}
				t.Setenv("GOFLAGS", "")
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "-check", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "out of date") {
					t.Fatalf("expected build tag drift, got %d: %s", code, stderr)
				}
				write(local, "package main\n")
				code, _, stderr = netman(dir, "mcp", "generate", "-remote", "-local", "./cmd/mcp")
				if code != 1 || !strings.Contains(stderr, "NT507") || string(read(local)) != "package main\n" {
					t.Fatalf("foreign adapter destination changed, got %d: %s", code, stderr)
				}
			}
		})
	}
}

const localTestHook = `if mode := os.Getenv("MCP_TEST_ENABLED"); mode == "1" || mode == "authenticate-only" {
		if repo.Prefix == "" {
			return errors.New("missing process configuration")
		}
		c.Authenticate = func(r *http.Request) (mcp.Principal, string, error) {
			return mcp.Principal{Actor:r.Header.Get("Authorization")}, "", nil
		}
        if mode == "authenticate-only" {
            c.Authorize = nil
            return nil
        }
		c.Authorize = func(_ context.Context, p mcp.Principal, _ mcp.Operation) bool {
			return p.Actor == "Bearer local"
		}
		if os.Getenv("MCP_TEST_COLLISION") == "1" {
			return c.AddTool(mcp.Tool{
				Name: "orders_read", Authorize: c.Authorize,
				InputSchema: []byte("{}"), OutputSchema: []byte("{}"),
				Handler: func(context.Context, mcp.Principal, json.RawMessage) (any, error) { return nil, nil },
			})
		}
		return nil
	}
	if os.Getenv("MCP_TEST_ENABLED") == "oauth-only" {
		c.OAuth = &mcp.OAuthConfig{}
		return nil
	}`

const localLifecycleTest = `package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/app/internal/platform"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestUnconfiguredHook(t *testing.T) {
	err := servePinnedMCP(func(http.Handler) error {
		t.Fatal("the unconfigured server started")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "configure local MCP authentication") || platform.Closed != 1 {
		t.Fatalf("unexpected startup result: %v, close count %d", err, platform.Closed)
	}
}

func TestStandaloneAuthenticationRequired(t *testing.T) {
	t.Setenv("MCP_TEST_ENABLED", "oauth-only")
	err := servePinnedMCP(func(http.Handler) error {
		t.Fatal("server started without local authentication")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "local authenticate and authorize") {
		t.Fatalf("unexpected startup result: %v", err)
	}
}

func TestStandaloneAuthorizationRequired(t *testing.T) {
    t.Setenv("MCP_TEST_ENABLED", "authenticate-only")
    t.Setenv("MCP_PREFIX", "standalone:")
    err := servePinnedMCP(func(http.Handler) error {
        t.Fatal("server started without local authorization")
        return nil
    })
    if err == nil || !strings.Contains(err.Error(), "local authenticate and authorize") {
        t.Fatalf("unexpected startup result: %v", err)
    }
}

func TestStandaloneHookCollision(t *testing.T) {
	t.Setenv("MCP_TEST_ENABLED", "1")
	t.Setenv("MCP_PREFIX", "standalone:")
	t.Setenv("MCP_TEST_COLLISION", "1")
	err := servePinnedMCP(func(http.Handler) error {
		t.Fatal("server started despite a duplicate hook registration")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "orders_read") {
		t.Fatalf("unexpected startup result: %v", err)
	}
}

type localTransport func(*http.Request) (*http.Response, error)
func (f localTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCallWithoutAPI(t *testing.T) {
	t.Setenv("MCP_TEST_ENABLED", "1")
	t.Setenv("MCP_PREFIX", "standalone:")
	err := servePinnedMCP(func(handler http.Handler) error {
		for _, actor := range []string{"local", "denied"} {
			client := &http.Client{Transport: localTransport(func(req *http.Request) (*http.Response, error) {
				req.Header.Set("Authorization", "Bearer "+actor)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				return w.Result(), nil
			})}
			cs, err := sdk.NewClient(&sdk.Implementation{Name:"test", Version:"1"}, nil).Connect(t.Context(),
				&sdk.StreamableClientTransport{Endpoint:"http://example.test/mcp", HTTPClient:client, DisableStandaloneSSE:true, MaxRetries:-1}, nil)
			if err != nil { t.Fatal(err) }
			defer cs.Close()
			list, err := cs.ListTools(t.Context(), nil)
			if err != nil { t.Fatal(err) }
			res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name:"orders_read", Arguments:map[string]any{"value":"order"}})
			if actor == "denied" {
				if len(list.Tools) != 0 || err == nil { t.Fatalf("unauthorized list or call: %+v, %v", list.Tools, err) }
				continue
			}
			if err != nil || len(list.Tools) != 1 || res.IsError { t.Fatalf("tools: %+v call: %+v %v", list.Tools, res, err) }
			got, err := json.Marshal(res.StructuredContent)
			if err != nil || string(got) != ` + "`" + `{"data":"standalone:order"}` + "`" + ` {
				t.Fatalf("unexpected result: %s (%v)", got, err)
			}
		}
		return nil
	})
	if err != nil || platform.Closed != 1 { t.Fatalf("serve: %v, close count %d", err, platform.Closed) }
}
`
