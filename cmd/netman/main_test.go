package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gucodero/netman/internal/project"
	"github.com/gucodero/netman/internal/testmod"
)

// repo returns the path of a directory of this repository: the tests run
// in the directory of their package.
func repo(t *testing.T, elem ...string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join(append([]string{"..", ".."}, elem...)...))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// netman runs the command in dir and returns its exit status and what it
// printed.
func netman(dir string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(dir, args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestGenerateMissingMCPChecksums(t *testing.T) {
	if testing.Short() {
		t.Skip("initializes an application and runs the generators")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(t.Context(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	edit := func(t *testing.T, name, before, after string) {
		t.Helper()
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), before) {
			t.Fatalf("%s does not contain %q", name, before)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(src), before, after, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit(t, "cmd/server/main.go", "package main", "//netman:mcp /mcp\npackage main")
	edit(t, "internal/hello/api/hello_controller.go", "//netman:get /{name}", "//netman:get /{name}\n//netman:mcp id=PublishedGreeting")
	guide, err := os.ReadFile(repo(t, "site", "src", "content", "docs", "mcp", "exponer-rutas.mdx"))
	if err != nil {
		t.Fatal(err)
	}
	_, afterFence, found := strings.Cut(string(guide), "```go\n")
	hook, _, closed := strings.Cut(afterFence, "\n```")
	if !found || !closed {
		t.Fatal("the MCP guide must start with the minimal Go hook")
	}
	if err := os.WriteFile(filepath.Join(dir, "cmd", "server", "mcp.go"), []byte(hook+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The netman tool now imports the SDK, so Init already records its sums.
	// Remove those sums to exercise the diagnostic for an incomplete go.sum.
	sumPath := filepath.Join(dir, "go.sum")
	sums, err := os.ReadFile(sumPath)
	if err != nil {
		t.Fatal(err)
	}
	var remaining strings.Builder
	for line := range strings.SplitAfterSeq(string(sums), "\n") {
		if !strings.HasPrefix(line, "github.com/modelcontextprotocol/go-sdk ") {
			remaining.WriteString(line)
		}
	}
	if remaining.Len() == len(sums) {
		t.Fatal("init did not record MCP SDK checksums")
	}
	if err := os.WriteFile(sumPath, []byte(remaining.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	const message = "missing go.sum entries; run go mod tidy in the application module"
	if code, stdout, stderr := netman(dir, "./..."); code != 1 || stdout != "" || stderr != "netman: "+message+"\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr := netman(dir, "-json", "./...")
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != 1 || stderr != "" ||
		out.OK || out.Error != message || len(out.Diagnostics) != 0 || len(out.Files) != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q, decode error %v", code, stdout, stderr, err)
	}

	tidy := exec.CommandContext(t.Context(), "go", "mod", "tidy")
	tidy.Dir = dir
	if output, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, output)
	}
	if code, _, stderr := netman(dir, "./..."); code != 0 {
		t.Fatalf("after go mod tidy: exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "cmd", "server", "mcp_gen.go")); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "cmd", "server", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Routes []struct{ RouteID string }
	}
	if err := json.Unmarshal(manifest, &contract); err != nil ||
		len(contract.Routes) != 1 || contract.Routes[0].RouteID != "PublishedGreeting" {
		t.Fatalf("manifest route ID: %v, %s", err, manifest)
	}
	if code, _, stderr := netman(dir, "mcp", "init", "-remote", "./cmd/remote"); code != 0 {
		t.Fatalf("mcp init: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := netman(dir, "mcp", "generate", "-remote", "-check", "./cmd/remote"); code != 0 {
		t.Fatalf("mcp generate -check: exit %d, stderr %q", code, stderr)
	}
	client, err := os.ReadFile(filepath.Join(dir, "cmd", "remote", "mcp_client_gen.go"))
	if err != nil || !bytes.Contains(client, []byte("PublishedGreeting")) {
		t.Fatalf("compiled route ID: %v, %s", err, client)
	}
	if code, _, stderr := netman(dir, "-check", "./..."); code != 0 {
		t.Fatalf("API check with standalone command: exit %d, stderr %q", code, stderr)
	}
	build := exec.CommandContext(t.Context(), "go", "test", "./cmd/remote")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("standalone build: %v\n%s", err, output)
	}
	t.Run("standalone shutdown", func(t *testing.T) {
		testStandaloneShutdown(t, dir, edit)
	})
}

func testStandaloneShutdown(t *testing.T, dir string, edit func(*testing.T, string, string, string)) {
	if runtime.GOOS == "windows" {
		t.Skip("requires SIGTERM and an inherited listener")
	}
	edit(t, "cmd/remote/main.go", `"errors"`, "\"errors\"\n\t\"net/http\"")
	edit(t, "cmd/remote/main.go", `return errors.New("configure the standalone MCP authentication and delegation")`, `
		c.Remote.AcceptAudience = func(context.Context, mcp.Principal, mcp.Destination, string) bool { return true }
		c.Authorize = func(context.Context, mcp.Principal, mcp.Operation) bool { return true }
		c.Authenticate = func(*http.Request) (mcp.Principal, string, error) {
			slog.Info("request entered")
			var release [1]byte
			_, err := os.Stdin.Read(release[:])
			if err != nil { return mcp.Principal{}, "", err }
			return mcp.Principal{}, "", errors.New("test access denied")
		}
		return nil`)
	binary := filepath.Join(t.TempDir(), "standalone")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "./cmd/remote")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("standalone build: %v\n%s", err, output)
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback listener denied: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	file, err := ln.File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	cmd.ExtraFiles = []*os.File{file}
	cmd.Env = append(os.Environ(), "NETMAN_LISTENER_FD=3",
		"NETMAN_API_URL=https://service.test", "NETMAN_POLICY_URL=https://service.test/mcp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	entered := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if strings.Contains(scanner.Text(), "request entered") {
				close(entered)
			}
		}
		done <- cmd.Wait()
	}()
	addr := ln.Addr().String()
	_ = file.Close()
	_ = ln.Close()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if _, err := fmt.Fprint(conn, "GET /mcp HTTP/1.1\r\nHost: "+addr+"\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("server exited before the request entered: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		probe, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if errors.Is(err, syscall.ECONNREFUSED) {
			break
		}
		if err == nil {
			_ = probe.Close()
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := io.WriteString(stdin, "x"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("in-flight response status = %d", resp.StatusCode)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

}

// TestCheckJSON runs -check -json on the example, which is up to date, and
// on fixtures with errors: with -check, the day that fixture has no errors
// the command still writes nothing in testdata.
func TestCheckJSON(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the example and on fixtures")
	}
	code, stdout, stderr := netman(repo(t, "examples", "basic"), "-check", "-json", "./...")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || !out.OK || out.Version != 1 || len(out.Files) != 7 {
		t.Errorf("%v: %s", err, stdout)
	}
	checkJSONShape(t, stdout)

	for fixture, diagnostic := range map[string]string{
		"guards":      "NT301",
		"servecalled": "NT011",
		"servetest":   "NT011",
	} {
		t.Run(fixture, func(t *testing.T) {
			code, stdout, stderr := netman(repo(t, "gen", "testdata", fixture), "-check", "-json", "./...")
			if code != 1 || stderr != "" {
				t.Fatalf("exit %d, want 1: %s", code, stderr)
			}
			var out jsonOutcome
			if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.OK || len(out.Files) != 0 ||
				!strings.Contains(stdout, `"code": "`+diagnostic+`"`) || !strings.Contains(stdout, `"severity": "error"`) {
				t.Errorf("%v: %s", err, stdout)
			}
			checkJSONShape(t, stdout)
		})
	}
}

// TestInspect checks that -inspect describes the routes.
func TestInspect(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the example")
	}
	code, stdout, stderr := netman(repo(t, "examples", "basic"), "-inspect", "-check", "./...")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Program == nil || len(out.Program.Routes) != 4 ||
		out.Program.Routes[0].Client != "netmanClient.UsersControllerGet" || out.Program.Newman == nil || out.Program.Tagman == nil {
		t.Errorf("%v: %s", err, stdout)
	}
	checkJSONShape(t, stdout)
}

// TestGenerate follows the generated files of a new application through
// the command without -json: what it writes and removes, what -check finds
// and what each one prints.
func TestGenerate(t *testing.T) {
	if testing.Short() {
		t.Skip("generates the code of an application several times")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(context.Background(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	path := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(path(name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(path(name))
		return err == nil
	}
	// Ignore the init example's unused MCP rule warning when comparing file reports.
	const warning = "newman.yaml:7:5: newman: warning: rule structs: \"*MCP\" of newman.yaml matches no type of the scanned packages (NM603)\n"
	expect := func(what string, wantCode int, wantReport string, args ...string) string {
		t.Helper()
		code, stdout, stderr := netman(dir, args...)
		stderr = strings.TrimPrefix(stderr, warning)
		if code != wantCode || filepath.ToSlash(stderr) != filepath.ToSlash(wantReport) {
			t.Fatalf("%s: netman %s exited with %d and printed\n%swant %d and\n%s", what, strings.Join(args, " "), code, stderr, wantCode, wantReport)
		}
		return stdout
	}

	// A missing file is written, and nothing else is reported.
	generated := read("cmd/server/netman_gen.go")
	if err := os.Remove(path("cmd/server/netman_gen.go")); err != nil {
		t.Fatal(err)
	}
	if out := expect("a missing file", 0, "netman: written cmd/server/netman_gen.go\n", "./..."); out != "" {
		t.Errorf("stdout of a run that writes: %s", out)
	}
	if read("cmd/server/netman_gen.go") != generated {
		t.Error("netman_gen.go is not what netman init generated")
	}
	expect("up to date", 0, "", "generate", "-check", "-tags", "one, two", "./...")

	// One file of each kind that -check reports: with other content,
	// missing, and one that is no longer generated, in another package.
	// The openapi.json has the mark: without it, it would be a file of the
	// application (NT009).
	const oldSpec = "{\"x-generator\": \"netman\"}\n"
	header, _, _ := strings.Cut(generated, "\n")
	spec, client := read("cmd/server/openapi.json"), read("cmd/server/netman_gen_test.go")
	write("cmd/server/openapi.json", oldSpec)
	if err := os.Remove(path("cmd/server/netman_gen_test.go")); err != nil {
		t.Fatal(err)
	}
	write("internal/hello/api/netman_gen.go", header+"\n\npackage api\n")
	stale := "netman: cmd/server/openapi.json is out-of-date; run go generate\n" +
		"netman: cmd/server/netman_gen_test.go is missing; run go generate\n" +
		"netman: " + filepath.FromSlash("internal/hello/api/netman_gen.go") + " is stale; run go generate\n"
	expect("-check", 1, stale, "-check", "./...")

	// -dry-run prints the files and leaves the directory as it is.
	out := expect("-dry-run", 0, "", "-dry-run", "./...")
	for _, name := range []string{"cmd/server/netman_gen.go", "cmd/server/openapi.json", "cmd/server/netman_gen_test.go", "cmd/server/netman_scope_gen.go", "cmd/server/newman_gen.go", "internal/hello/api/tagman_gen.go"} {
		if !strings.Contains(out, "// netman: "+path(name)+"\n\n") {
			t.Errorf("-dry-run does not print %s", name)
		}
	}
	if !strings.Contains(out, generated) || !strings.Contains(out, spec) || !strings.Contains(out, client) {
		t.Error("-dry-run does not print the sources of netman")
	}
	if strings.Contains(out, path("internal/hello/api/netman_gen.go")) {
		t.Error("-dry-run prints a file that is not generated")
	}
	if read("cmd/server/openapi.json") != oldSpec || exists("cmd/server/netman_gen_test.go") || !exists("internal/hello/api/netman_gen.go") {
		t.Error("-dry-run changed the files")
	}
	expect("-check after -dry-run", 1, stale, "-check", "./...")

	// Without flags, it writes the two files and removes the third.
	expect("writing", 0, "netman: written cmd/server/openapi.json\nnetman: written cmd/server/netman_gen_test.go\nnetman: removed "+filepath.FromSlash("internal/hello/api/netman_gen.go")+"\n", "./...")
	if read("cmd/server/openapi.json") != spec || read("cmd/server/netman_gen_test.go") != client || exists("internal/hello/api/netman_gen.go") {
		t.Error("the files are not those of netman init")
	}

	// And then there is nothing to do: no file is written again.
	before, err := os.Stat(path("cmd/server/netman_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := netman(dir, "-json", "./...")
	if code != 0 || stderr != "" {
		t.Fatalf("a second time: exit %d: %s", code, stderr)
	}
	var res jsonOutcome
	if err := json.Unmarshal([]byte(out), &res); err != nil || !res.OK || len(res.Files) != 12 || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != "NM603" {
		t.Fatalf("%v: %s", err, out)
	}
	checkJSONShape(t, out)
	for _, f := range res.Files {
		if f.Status != "up-to-date" {
			t.Errorf("%s is %s after generating", f.File, f.Status)
		}
	}
	if after, err := os.Stat(path("cmd/server/netman_gen.go")); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("netman_gen.go was written again: %v", err)
	}

	// A generated file that cannot be read stops netman, as it stops
	// -check: it does not write over what it could not compare.
	if os.Geteuid() > 0 { // not root, which reads it anyway, nor Windows
		if err := os.Chmod(path("cmd/server/openapi.json"), 0); err != nil {
			t.Fatal(err)
		}
		expect("a file that cannot be read", 1, "netman: open "+path("cmd/server/openapi.json")+": permission denied\n", "./...")
		if info, err := os.Stat(path("cmd/server/openapi.json")); err != nil || info.Mode().Perm() != 0 {
			t.Errorf("netman wrote over the file that it could not read: %v", err)
		}
		if err := os.Chmod(path("cmd/server/openapi.json"), 0o644); err != nil {
			t.Fatal(err)
		}
		expect("readable again", 0, "", "-check", "./...")
	}
}

// TestHelp checks the help of each command: -h prints it and is not an
// error, the one of netman names the other commands and says that -inspect
// writes and that -dry-run does not go with it, and the README documents
// every flag that the help lists. It does where it documents the command,
// not wherever it names the flag: those of generate have each a line in the
// block of "CLI", and those of init and dev are in the usage line of the
// command.
func TestHelp(t *testing.T) {
	readme, err := os.ReadFile(repo(t, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	flagLine := regexp.MustCompile(`(?m)^  -([a-z-]+)`)
	generate := []string{"usage: netman [generate] [flags] [packages]", "netman init [-dir d]", "netman new -h", "netman dev [-addr a]", "-inspect change what it prints, not what it does", "-dry-run does not go with -check, -json or", "add -check to only look"}
	// The block of "CLI" has a line for each flag of generate, which starts
	// with two spaces and the flag.
	cli := regexp.MustCompile("(?s)\n### CLI\n\n```\n(.*?)\n```\n").FindSubmatch(readme)
	if cli == nil {
		t.Fatal("the README has no block of code under the title CLI")
	}
	for _, c := range []struct {
		args  []string
		flags int
		want  []string
		// doc is where the README documents the flags of the command, and
		// before is what it has there before the name of each one.
		doc    []byte
		before string
	}{
		{[]string{"-h"}, 6, generate, cli[1], `(?m)^  -`},
		{[]string{"generate", "-help"}, 6, generate, cli[1], `(?m)^  -`},
		{[]string{"init", "-h"}, 1, []string{"usage: netman init [-dir d] [module path]", "it can be run again"}, readme, `netman init [^\n]*\[-`},
		{[]string{"new", "-h"}, 0, []string{"usage: netman new feature [-dry-run]", "netman new repository [-dry-run] --source", "without writing files"}, readme, ""},
		{[]string{"catalog", "-h"}, 4, []string{"usage: netman catalog [-md] [-check] [-out file] [-tags t]", "at the module root"}, readme, `netman catalog [^\n]*\[-`},
		{[]string{"dev", "-h"}, 2, []string{"usage: netman dev [-addr a] [-tags t]", "kills it if it has not stopped 15s later", "not on Windows"}, readme, `netman dev [^\n]*\[-`},
	} {
		name := "netman " + strings.Join(c.args, " ")
		code, stdout, stderr := netman(t.TempDir(), c.args...)
		if code != 0 || stdout != "" {
			t.Errorf("%s: exit %d, stdout %q", name, code, stdout)
		}
		for _, want := range c.want {
			if !strings.Contains(stderr, want) {
				t.Errorf("%s does not say %q:\n%s", name, want, stderr)
			}
		}
		flags := flagLine.FindAllStringSubmatch(stderr, -1)
		if len(flags) != c.flags {
			t.Errorf("%s lists %d flags, want %d:\n%s", name, len(flags), c.flags, stderr)
		}
		for _, f := range flags {
			if !regexp.MustCompile(c.before + f[1] + `\b`).Match(c.doc) {
				t.Errorf("the README does not document -%s of %s where it documents the command", f[1], name)
			}
		}
	}
}

// TestErrorPrefix checks that an error has the prefix of netman once,
// whether the package it comes from puts it, as gen does, or not, as
// internal/project, and that the JSON has the error without it.
func TestErrorPrefix(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	code, stdout, stderr := netman(gone, "./...")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "netman: loading packages: ") || strings.Count(stderr, "netman: ") != 1 {
		t.Errorf("an error of gen: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = netman(gone, "-json", "./...")
	var out jsonOutcome
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || code != 1 || stderr != "" || !strings.HasPrefix(out.Error, "loading packages: ") {
		t.Errorf("an error of gen with -json: %v, exit %d, stderr %q: %s", err, code, stderr, stdout)
	}
	checkJSONShape(t, stdout)
	t.Setenv("GOFLAGS", "")
	code, _, stderr = netman(t.TempDir(), "init")
	if code != 1 || stderr != "netman: there is no go.mod: give the module path, as netman init example.com/app\n" {
		t.Errorf("an error of init: exit %d, stderr %q", code, stderr)
	}
}

// TestDiagnosticsText checks that the errors of the code go to stderr with
// their codes, and that nothing is written.
func TestDiagnosticsText(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on a fixture")
	}
	dir := repo(t, "gen", "testdata", "guards")
	code, stdout, stderr := netman(dir, "./...")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "(NT301)") || strings.Contains(stderr, dir) {
		t.Errorf("exit %d, stdout %q, stderr:\n%s", code, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "netman_gen.go")); err == nil {
		t.Error("netman_gen.go written with errors")
	}
}

// TestFlags checks the flags that netman rejects before it runs.
func TestFlags(t *testing.T) {
	for _, c := range []struct {
		args   []string
		stderr string
	}{
		{[]string{"-dry-run", "-check"}, "-dry-run does not go with"},
		{[]string{"-dry-run", "-json"}, "-dry-run does not go with"},
		{[]string{"-dry-run", "-inspect"}, "-dry-run does not go with"},
		{[]string{"generate", "-check", "-dry-run", "./..."}, "-dry-run does not go with"},
		{[]string{"-nope"}, "flag provided but not defined"},
		{[]string{"generate", "-nope"}, "flag provided but not defined"},
		{[]string{"-explain", "NT999"}, "unknown code NT999"},
	} {
		// The directory has no module: a run would fail with 1.
		code, stdout, stderr := netman(t.TempDir(), c.args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, c.stderr) {
			t.Errorf("netman %s: exit %d, stdout %q, stderr %q", strings.Join(c.args, " "), code, stdout, stderr)
		}
	}
}

func TestExplain(t *testing.T) {
	code, stdout, stderr := netman(t.TempDir(), "-explain", "nt201")
	if code != 0 || !strings.HasPrefix(stdout, "NT201 (error)") {
		t.Errorf("exit %d: %s%s", code, stdout, stderr)
	}
	code, stdout, stderr = netman(t.TempDir(), "-explain", "NT003")
	if code != 0 || !strings.HasPrefix(stdout, "NT003 (retired)") {
		t.Errorf("exit %d: %s%s", code, stdout, stderr)
	}
	if code, _, _ := netman(t.TempDir(), "-explain", "NM401"); code != 2 {
		t.Errorf("exit %d for a code of newman", code)
	}
}

// TestInitCommand checks the arguments of netman init; internal/project
// tests what it writes.
func TestInitCommand(t *testing.T) {
	code, _, stderr := netman(t.TempDir(), "init", "a", "b")
	if code != 2 || !strings.Contains(stderr, "usage: netman init") {
		t.Errorf("two modules: %d %s", code, stderr)
	}
	t.Setenv("GOFLAGS", "")
	// Without a module to write, it does not make the directory.
	dir := t.TempDir()
	code, _, stderr = netman(dir, "init", "-dir", "app")
	if code != 1 || !strings.Contains(stderr, "give the module path") {
		t.Errorf("without go.mod: %d %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "app")); err == nil {
		t.Errorf("init -dir app made the directory in %s and wrote nothing in it", dir)
	}
	// -dir is relative to the directory netman runs in.
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = netman(dir, "init", "-dir", "app")
	if code != 1 || !strings.Contains(stderr, "netman: "+app+" already has main.go") {
		t.Errorf("in a directory with a main.go: %d %s", code, stderr)
	}
	if code, _, stderr := netman(t.TempDir(), "init", "-dir", t.TempDir()); code != 1 || !strings.Contains(stderr, "give the module path") {
		t.Errorf("without go.mod, in an absolute directory: %d %s", code, stderr)
	}
}

// TestDevCommand checks the arguments of netman dev; internal/dev tests
// what it does.
func TestDevCommand(t *testing.T) {
	code, _, stderr := netman(t.TempDir(), "dev", "-nope")
	if code != 2 || !strings.Contains(stderr, "usage: netman dev") {
		t.Errorf("unknown flag: %d %s", code, stderr)
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	code, _, stderr = netman(t.TempDir(), "dev", "-addr", "127.0.0.1:0", "-tags", "one", "./...", "--", "-flag-of-the-application")
	if code != 1 || !strings.Contains(stderr, "netman: netman dev runs in a module") {
		t.Errorf("without go.mod: %d %s", code, stderr)
	}
}
