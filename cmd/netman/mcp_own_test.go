package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/project"
	"github.com/gucodero/netman/internal/testmod"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestOwnMCPGeneration(t *testing.T) {
	if testing.Short() {
		t.Skip("runs both generators and builds a scaffold")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(t.Context(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) string {
		t.Helper()
		code, stdout, stderr := netman(dir, args...)
		if code != want {
			t.Fatalf("%v: exit %d, stdout %s, stderr %s", args, code, stdout, stderr)
		}
		if want != 0 {
			return stderr
		}
		return stdout
	}
	path := func(p string) string { return filepath.Join(dir, p) }
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path(name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const target = "./cmd/mcp"
	const router = "cmd/mcp/netman_gen.go"
	const registry = "cmd/mcp/netman_mcp_gen.go"
	const scope = "cmd/mcp/netman_scope_gen.go"
	const mcpGraph = "cmd/mcp/newman_gen.go"
	const apiGraph = "cmd/server/newman_gen.go"
	const shared = "internal/hello/api/newman_structs_gen.go"
	const api = "internal/hello/api/hello_controller.go"

	golden, err := os.ReadFile("testdata/mcp-own.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := run(0, "mcp", "inspect", target); got != string(golden) {
		t.Fatalf("unexpected catalog:\n%s", got)
	}

	check := func(want int) { run(want, "mcp", "generate", "-check", target) }
	generate := func() { run(0, "mcp", "generate", target) }
	apiSource, initialRegistry, initialShared := read(api), read(registry), read(shared)
	files := []string{router, registry, scope, mcpGraph, apiGraph, shared}
	for _, apiFirst := range []bool{false, true} {
		for _, name := range files {
			if err := os.Remove(path(name)); err != nil {
				t.Fatal(err)
			}
		}
		check(1)
		if got := run(0, "mcp", "inspect", target); got != string(golden) {
			t.Fatalf("clean checkout catalog:\n%s", got)
		}
		for _, name := range files {
			if _, err := os.Stat(path(name)); !os.IsNotExist(err) {
				t.Fatalf("check or inspect touched %s: %v", name, err)
			}
		}
		if apiFirst {
			run(0, "./...")
			graph := read(apiGraph)
			generate()
			if !bytes.Equal(graph, read(apiGraph)) {
				t.Fatal("MCP changed the API graph")
			}
		} else {
			generate()
			graph := read(mcpGraph)
			run(0, "./...")
			if !bytes.Equal(graph, read(mcpGraph)) {
				t.Fatal("API changed the MCP graph")
			}
		}
		run(0, "-check", "./...")
		check(0)
		if !bytes.Equal(initialShared, read(shared)) || !bytes.Equal(initialRegistry, read(registry)) {
			t.Fatal("generated contents depend on generation order")
		}
	}

	write(api, bytes.ReplaceAll(apiSource, []byte("//netman:mcp\n"), nil))
	check(1)
	if !bytes.Equal(initialRegistry, read(registry)) {
		t.Fatal("check rewrote the registry")
	}
	generate()
	if bytes.Contains(read(registry), []byte("HelloControllerGreet")) {
		t.Fatal("removed operation is still registered")
	}
	write(api, apiSource)
	write(registry, []byte("package main\n"))
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "was not generated") {
		t.Fatalf("expected foreign-file rejection: %s", got)
	}
	if got := string(read(registry)); got != "package main\n" {
		t.Fatal("generation overwrote a foreign file")
	}
	write(registry, initialRegistry)
	check(0)

	fixture := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata/mcp-own", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	const operation = "internal/hello/api/hello_mcp.go"
	opSource := fixture("operation.txt")
	write(operation, opSource)
	scopedRoute := bytes.Replace(apiSource, []byte("type HelloController struct {"), []byte("type HelloController struct {\ncall *Call"), 1)
	scopedRoute = bytes.Replace(scopedRoute, []byte("greeting, err :="), []byte("if err := c.call.Wait(in.Name); err != nil { return GreetingOut{}, err }; greeting, err :="), 1)
	write(api, scopedRoute)
	const ownHook = "cmd/mcp/mcp.go"
	for _, tc := range []struct{ name, hook string }{
		{"missing", ""},
		{"invalid", "func NetmanMCP() {}"},
	} {
		t.Run(tc.name+" hook", func(t *testing.T) {
			write(ownHook, []byte("//netman:mcp /mcp\npackage main\n"+tc.hook+"\n"))
			if got := run(1, "-check", "./..."); !strings.Contains(got, "(NT511)") {
				t.Fatalf("expected NT511 without a valid destination: %s", got)
			}
		})
	}
	write(ownHook, fixture("hook.txt"))
	generate()
	run(0, "./...")
	write("cmd/mcp/session_test.go", fixture("session_test.go"))
	completeRegistry := read(registry)
	removeOwnGenerated(t, dir)
	catalog := run(0, "mcp", "inspect", target)
	const catalogGolden = "testdata/mcp-own-complete.json"
	if *update {
		if err := os.WriteFile(catalogGolden, []byte(catalog), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(catalogGolden); err != nil || catalog != string(want) {
		t.Fatalf("complete catalog differs from golden: %v\n%s", err, catalog)
	}
	write("cmd/mcp/catalog.json", []byte(catalog))
	generate()
	if !bytes.Equal(completeRegistry, read(registry)) {
		t.Fatal("clean generation changed the registry")
	}
	run(0, "./...")

	// Capture the actual descriptor arguments of the generated registration.
	instrument := strings.NewReplacer("netmanMCPRuntime.NewConfig(", "recordConfig(",
		"netmanMCPRuntime.RegisterStruct(", "recordStruct(")
	write(registry, []byte(instrument.Replace(string(completeRegistry))))
	write("cmd/mcp/record.go", fixture("record.txt"))
	if out, err := commandIn(t, dir, "test", "-v", "./..."); err != nil {
		t.Fatalf("scaffold tests: %v\n%s", err, out)
	}

	write(registry, completeRegistry)
	write("cmd/server/mcp.go", fixture("api_hook.txt"))
	write("cmd/server/mcp_test.go", fixture("api_hook_test.txt"))
	run(0, "./...")
	generate()
	run(0, "-check", "./...")
	check(0)
	for _, mount := range []struct{ file, path string }{
		{"cmd/server/mcp_gen.go", "/api-mcp"},
		{registry, "/mcp"},
	} {
		if !bytes.Contains(read(mount.file), []byte("NewConfig("+strconv.Quote(mount.path)+",")) {
			t.Fatalf("%s lost its mount %s", mount.file, mount.path)
		}
	}
	write(registry, []byte(instrument.Replace(string(read(registry)))))
	if out, err := commandIn(t, dir, "test", "./cmd/..."); err != nil {
		t.Fatalf("coexisting MCP commands: %v\n%s", err, out)
	}
	write(registry, completeRegistry)
	for _, name := range []string{"cmd/mcp/record.go", "cmd/mcp/session_test.go", "cmd/server/mcp.go", "cmd/server/mcp_test.go"} {
		if err := os.Remove(path(name)); err != nil {
			t.Fatal(err)
		}
	}
	write(api, apiSource)
	generate()

	const tagged = "internal/hello/api/tagged.go"
	write(tagged, []byte(`//go:build own_mcp_extra

package api

import "context"

// Tagged lists the additional operation.
//
//netman:get /tagged
func (*HelloController) Tagged(context.Context, struct{}) (string, error) { return "ok", nil }
`))
	t.Run("tags", func(t *testing.T) {
		t.Setenv("GOFLAGS", "-tags=own_mcp_extra")
		initial := read(registry)
		check(1)
		if !bytes.Equal(initial, read(registry)) {
			t.Fatal("tag drift check wrote the registry")
		}
		if got := run(0, "mcp", "inspect", target); !strings.Contains(got, "hello_tagged") {
			t.Fatalf("tagged route missing: %s", got)
		}
	})
	check(0)

	const repo = "internal/hello/data/greeting_repository.go"
	bound := read(repo)
	write(repo, bytes.ReplaceAll(bound, []byte("//newman:bind domain.GreetingRepository"), nil))
	initialGraph := read(mcpGraph)
	if got := run(1, "mcp", "generate", "-check", target); !strings.Contains(got, "(NT512)") {
		t.Errorf("missing binding was not reported: %s", got)
	}
	if !bytes.Equal(initialGraph, read(mcpGraph)) {
		t.Fatal("binding drift check wrote the graph")
	}
	write(repo, bound)

	const ownMain = "cmd/mcp/main.go"
	mainSource := read(ownMain)
	write(ownMain, append(bytes.Clone(mainSource), []byte("\nfunc NewmanApplication() {}\n")...))
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "(NT004)") {
		t.Errorf("expected NT004: %s", got)
	}
	write(ownMain, mainSource)

	withoutRule := bytes.ReplaceAll(opSource, []byte("HelloMCP"), []byte("HelloOperation"))
	write(operation, withoutRule)
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "(NT508)") {
		t.Errorf("expected NT508 for the invalid receiver: %s", got)
	}
	rules := read("newman.yaml")
	write(operation, opSource)
	write("newman.yaml", bytes.Replace(rules, []byte("*MCP"), []byte("*Unused"), 1))
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "(NT513)") || !strings.Contains(got, "(NM409)") {
		t.Errorf("expected NT513 and intact NM409: %s", got)
	}
	write("newman.yaml", rules)

	httpRoute := bytes.Replace(apiSource, []byte("\"context\""), []byte("\"context\"\n\"net/http\""), 1)
	httpRoute = bytes.Replace(httpRoute, []byte("type HelloController struct {"), []byte("type HelloController struct {\nrequest *http.Request"), 1)
	write(api, httpRoute)
	generate()
	if !bytes.Contains(read(mcpGraph), []byte("*http.Request")) {
		t.Fatal("the route graph is missing its HTTP input")
	}

	httpSource := bytes.Replace(opSource, []byte("\"errors\""), []byte("\"errors\"\n\"net/http\""), 1)
	httpSource = bytes.Replace(httpSource, []byte("ctx context.Context) *Call"), []byte("ctx context.Context, _ *http.Request) *Call"), 1)
	write(operation, httpSource)
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "(NT512)") ||
		!strings.Contains(got, "HelloMCP.call") || !strings.Contains(got, "*net/http.Request") {
		t.Errorf("expected a diagnostic with the HTTP dependency chain: %s", got)
	}
	write(operation, opSource)

	providerSource := bytes.Replace(apiSource, []byte("type HelloController struct {"), []byte(
		"type ServerSettings struct{}\n\ntype HelloController struct {\n settings *ServerSettings"), 1)
	write(api, providerSource)
	const serverMain = "cmd/server/main.go"
	server := read(serverMain)
	server = bytes.Replace(server, []byte("import \"github.com/gucodero/netman\""), []byte(
		"import (\"github.com/gucodero/netman\"; \"example.com/app/internal/hello/api\")"), 1)
	server = append(server, []byte("\nfunc NewServerSettingsSingleton() *api.ServerSettings { return &api.ServerSettings{} }\n")...)
	write(serverMain, server)
	if got := run(1, "mcp", "generate", target); !strings.Contains(got, "(NT512)") ||
		!strings.Contains(got, "(NM401)") || !strings.Contains(got, "dependency path:") {
		t.Errorf("expected NT512 and NM401 with the server-only dependency chain: %s", got)
	}

}

// removeOwnGenerated leaves the scaffold and its inputs, as in a clean checkout.
func removeOwnGenerated(t *testing.T, dir string) {
	t.Helper()
	for _, path := range ownGeneratedFiles(t, dir) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func ownGeneratedFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name := entry.Name()
		if strings.HasSuffix(name, "_gen.go") || strings.HasSuffix(name, "_gen_test.go") ||
			name == "openapi.json" || name == "mcp.json" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

const excludedMCPPath = "internal/excluded/excluded.go"

const excludedMCPSource = `package excluded

import "context"

//netman:mcp
type ExcludedController struct{}

//netman:get /excluded
func (*ExcludedController) Get(context.Context, struct{}) (string, error) {
	return "excluded", nil
}
`

func TestOwnMCPDirectives(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go generate from clean checkouts")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(t.Context(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(excludedMCPPath, []byte(excludedMCPSource))
	hook, err := os.ReadFile("testdata/mcp-own/api_hook.txt")
	if err != nil {
		t.Fatal(err)
	}
	write("cmd/server/mcp.go", hook)
	const server = "cmd/server/main.go"
	selected := bytes.Replace(read(server), []byte("../../..."), []byte(". ../../internal/hello/..."), 1)
	write(server, selected)
	shared := map[string][]byte{}
	for _, name := range []string{"tagman_gen.go", "newman_structs_gen.go"} {
		path := "internal/hello/api/" + name
		shared[path] = read(path)
	}
	// The tagged method reuses existing types and dependencies, so the
	// shared generated files cannot expose an omitted operation.
	write("internal/hello/api/tagged.go", []byte(`//go:build only_api

package api

import "context"

// Tagged serves the extra greeting when the API selects only_api.
//
//netman:mcp
//netman:get /tagged/{name}
func (*HelloController) Tagged(context.Context, GreetIn) (GreetingOut, error) {
	return GreetingOut{}, nil
}
`))

	generate := func() (string, error) {
		cmd := exec.CommandContext(t.Context(), "go", "generate", "./...")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	mcpDir := "cmd/mcp"
	for _, apiFirst := range []bool{false, true} {
		removeOwnGenerated(t, dir)
		if apiFirst {
			if err := os.Rename(filepath.Join(dir, mcpDir), filepath.Join(dir, "cmd/z-mcp")); err != nil {
				t.Fatal(err)
			}
			mcpDir = "cmd/z-mcp"
		}
		write(server, bytes.Replace(selected, []byte("netman ."), []byte("netman -tags only_api ."), 1))
		if out, err := generate(); err != nil {
			t.Fatalf("api first %t: %v\n%s", apiFirst, err, out)
		}
		for path, original := range shared {
			if !bytes.Equal(read(path), original) {
				t.Fatalf("tagged route changed shared output %s", path)
			}
		}
		for _, name := range []string{"cmd/server/mcp.json", "cmd/server/mcp_gen.go", mcpDir + "/netman_mcp_gen.go"} {
			if data := read(name); bytes.Contains(data, []byte("ExcludedController")) || !bytes.Contains(data, []byte("HelloControllerGreet")) || !bytes.Contains(data, []byte("HelloControllerTagged")) {
				t.Fatalf("wrong routes in %s", name)
			}
		}
		code, out, stderr := netman(dir, "mcp", "inspect", "./"+mcpDir)
		if code != 0 || strings.Contains(out, "ExcludedController") || !strings.Contains(out, "HelloControllerGreet") || !strings.Contains(out, "HelloControllerTagged") {
			t.Fatalf("wrong inspect output %d: %s\n%s", code, out, stderr)
		}
	}
	if code, out, stderr := netman(dir, "new", "usecase", "hello", "ReviewGreeting"); code != 0 {
		t.Fatalf("new: %d\n%s\n%s", code, out, stderr)
	}
	for _, name := range []string{"cmd/server/netman_gen.go", "cmd/server/mcp_gen.go", mcpDir + "/netman_mcp_gen.go"} {
		data := read(name)
		if bytes.Contains(data, []byte("ExcludedController")) || !bytes.Contains(data, []byte("HelloControllerTagged")) {
			t.Fatalf("wrong routes after new in %s", name)
		}
	}
	beforeCheck := newSnapshot(t, dir)
	cmd := exec.CommandContext(t.Context(), "go", "run", "github.com/gucodero/netman/cmd/netman", "mcp", "dev")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "own-mcp-selection-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "check"})
	closeErr := session.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	check, ok := result.StructuredContent.(map[string]any)
	if result.IsError || !ok || check["ok"] != true {
		t.Fatalf("check reported drift after new: %+v", result)
	}
	if !reflect.DeepEqual(beforeCheck, newSnapshot(t, dir)) {
		t.Fatal("check wrote to the module")
	}
	// Simulate an abandoned command whose graph came from a different owner.
	const orphan = "cmd/abandoned/"
	router := bytes.Replace(read(mcpDir+"/netman_gen.go"), []byte(mcpDir+"/"), []byte(orphan), 1)
	foreignGraph := read(mcpDir + "/newman_gen.go")
	write(orphan+"netman_gen.go", router)
	write(orphan+"newman_gen.go", foreignGraph)
	if code, _, stderr := netman(dir, "mcp", "generate", "./"+mcpDir); code != 0 {
		t.Fatal(stderr)
	}
	if !bytes.Equal(foreignGraph, read(orphan+"newman_gen.go")) {
		t.Fatal("cleanup changed another command's graph")
	}
	if _, err := os.Stat(filepath.Join(dir, orphan+"netman_gen.go")); !os.IsNotExist(err) {
		t.Fatalf("obsolete owned router was not removed: %v", err)
	}
}

func commandIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
