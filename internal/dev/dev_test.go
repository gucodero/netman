package dev

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/project"
	"github.com/gucodero/netman/internal/testmod"
)

// syncBuffer is a bytes.Buffer for several goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestRun serves the application of netman init and changes it: the body
// of a handler, a new route, a route that does not compile until its body
// is fixed, and code that does not compile.
func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application several times")
	}
	dir := t.TempDir()
	testmod.Prepare(t, dir)
	if err := project.Init(context.Background(), project.Options{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	for file, source := range map[string]string{
		"internal/orders/usecase/doc.go":  "package usecase\n",
		"internal/orders/domain/order.go": "package domain\nimport _ \"net/http\"\ntype Order struct { ID int `json:\"id\"` }\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	var log syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	ran := make(chan error, 1)
	go func() {
		ran <- Run(ctx, Options{Dir: dir, Listener: ln, Poll: 50 * time.Millisecond, Log: &log, Stderr: io.Discard})
	}()
	defer func() {
		cancel()
		<-ran
	}()

	client := &http.Client{Timeout: 60 * time.Second}
	get := func(path string) (int, string) {
		resp, err := client.Get(base + path)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(90 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s\n%s", what, log.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	logs := func(s string) func() bool { return func() bool { return strings.Count(log.String(), s) > 0 } }
	staging := t.TempDir()
	mod := time.Now().Add(-time.Hour).Truncate(time.Second)
	write := func(path string, src []byte) {
		t.Helper()
		mod = mod.Add(time.Second)
		writeWatchedFile(t, staging, path, src, mod)
	}
	edit := func(file, old, new string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(file))
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte(old)) {
			t.Fatalf("%s has no %q: %v", file, old, err)
		}
		write(p, bytes.Replace(b, []byte(old), []byte(new), 1))
	}

	// The requests made before the first start wait on the socket.
	if code, body := get("/hello/ada"); code != 200 || !strings.Contains(body, "Hello, ada!") {
		t.Fatalf("first request: %d %s\n%s", code, body, log.String())
	}

	for _, code := range []string{"NT401", "NT402"} {
		if !strings.Contains(log.String(), "("+code+")") {
			t.Errorf("startup did not log %s\n%s", code, log.String())
		}
	}

	const source = "internal/hello/data/datasource/greeting_local.go"
	const controller = "internal/hello/api/hello_controller.go"
	edit(source, `"Hello, "`, `"Hi, "`)
	waitFor("the new body", func() bool { _, b := get("/hello/ada"); return strings.Contains(b, "Hi, ada!") })
	if !strings.Contains(log.String(), "only the bodies of functions changed") {
		t.Errorf("a new body generated the code\n%s", log.String())
	}

	edit(controller, "// Greet returns", `// Bye says goodbye.
//
//netman:get /bye/{name}
func (c *HelloController) Bye(ctx context.Context, in GreetIn) (GreetingOut, error) {
	return GreetingOut{Message: "Bye, " + in.Name}, nil
}

// Greet returns`)
	waitFor("the new route", func() bool { code, _ := get("/hello/bye/ada"); return code == 200 })
	if strings.Count(log.String(), "generated the code") < 2 {
		t.Errorf("a new route did not generate the code\n%s", log.String())
	}

	// A warning of the generators has its lines in the log, apart from the
	// messages of netman dev.
	yaml, err := os.ReadFile(filepath.Join(dir, "newman.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "newman.yaml"), append(yaml, "  - structs: \"*Nothing\"\n    lifetime: auto\n"...))
	waitFor("the warning of the rule", logs("(NM603)\nnetman dev: generated the code"))

	// A route whose body does not compile is not generated, and fixing the
	// body alone generates it.
	edit(controller, "// Greet returns", `// Later says goodbye too.
//
//netman:get /later/{name}
func (c *HelloController) Later(ctx context.Context, in GreetIn) (GreetingOut, error) {
	return GreetingOut{Message: missing + in.Name}, nil
}

// Greet returns`)
	waitFor("the failed generation", logs("the code was not generated"))
	started := strings.Count(log.String(), "started in")
	edit(controller, `missing + in.Name`, `"Later, " + in.Name`)
	waitFor("the route of the fixed body", func() bool {
		code, _ := get("/hello/later/ada")
		return code == 200 && strings.Count(log.String(), "started in") > started
	})

	// A name that a test of main declares changes the generated code, which
	// may not give it to an import.
	client0, err := os.ReadFile(filepath.Join(dir, "cmd", "server", "netman_gen_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	mainTest, err := os.ReadFile(filepath.Join(dir, "cmd", "server", "main_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	started = strings.Count(log.String(), "started in")
	write(filepath.Join(dir, "cmd", "server", "main_test.go"), append(mainTest, "\nfunc url() string { return \"\" }\n"...))
	// The cycle ends before the next change, which would cancel it.
	waitFor("the code generated for the name of the test", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "cmd", "server", "netman_gen_test.go"))
		return err == nil && !bytes.Equal(b, client0) && strings.Count(log.String(), "started in") > started
	})

	logOffset := len(log.String())
	edit(source, `"Hi, "`, `undefined + "Hi, "`)
	waitFor("the failed build", func() bool {
		recent := log.String()[logOffset:]
		return strings.Contains(recent, "the build failed") || strings.Contains(recent, "the code was not generated")
	})
	if !strings.Contains(log.String()[logOffset:], "the build failed") {
		t.Fatalf("the body edit failed in generation instead of the build\n%s", log.String())
	}
	if _, body := get("/hello/ada"); !strings.Contains(body, "Hi, ada!") {
		t.Errorf("the previous version stopped serving: %s", body)
	}

	cancel()
	if err := <-ran; err != nil {
		t.Errorf("Run: %v", err)
	}
	ran <- nil // for the deferred function
	if code, _ := get("/hello/ada"); code != 0 {
		t.Errorf("the application still serves after Run: %d", code)
	}
	if strings.Contains(log.String(), "killed") {
		t.Errorf("an application that stops on SIGTERM was killed\n%s", log.String())
	}
}

// TestSupported checks that netman dev refuses to run on Windows, where it
// cannot pass its socket, instead of failing in every cycle.
func TestSupported(t *testing.T) {
	if err := supported("windows"); err == nil || !strings.Contains(err.Error(), "does not run on Windows") {
		t.Errorf("on windows: %v", err)
	}
	for _, goos := range []string{"darwin", "linux", "freebsd"} {
		if err := supported(goos); err != nil {
			t.Errorf("on %s: %v", goos, err)
		}
	}
}

// TestGenerated checks that the files that scan leaves out are the Go
// files that the generators write. One that it does not know would pass
// for a change of the user: every cycle would cancel itself and run twice.
func TestGenerated(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators on the example")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "basic"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := gen.Run(context.Background(), gen.Config{Dir: dir, Patterns: []string{"./..."}, NoVerify: true})
	if err != nil || !res.OK() {
		t.Fatalf("generating examples/basic: %v\n%s", err, res.Diagnostics.Format(dir))
	}
	written := make(map[string]bool)
	for _, f := range res.Files {
		name := filepath.Base(f.Path)
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		written[name] = true
		if !generated[name] {
			t.Errorf("the generators write %s, which netman dev takes for a file of the user: add it to generated", name)
		}
	}
	for name := range generated {
		if !written[name] {
			t.Errorf("generated has %s, which the generators do not write in examples/basic", name)
		}
	}
}

// exclusive is a Writer that is not safe for several goroutines, and
// tells: it notes a Write that begins during another one, and one that is
// not whole lines.
type exclusive struct {
	busy                atomic.Bool
	overlapped, partial atomic.Bool
}

func (w *exclusive) Write(p []byte) (int, error) {
	if !w.busy.CompareAndSwap(false, true) {
		w.overlapped.Store(true)
	}
	if !bytes.HasSuffix(p, []byte("\n")) {
		w.partial.Store(true)
	}
	time.Sleep(100 * time.Microsecond)
	w.busy.Store(false)
	return len(p), nil
}

// TestLog checks what Options.Log promises: the cycle and the goroutine
// that waits for the application write one at a time, whole lines.
func TestLog(t *testing.T) {
	var w exclusive
	d := &runner{o: Options{Log: &w}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 20 {
				d.logf("generated the code (%d files changed)", 0)
				d.print("newman.yaml:6:5: newman: warning: a rule matches no type (NM603)")
			}
		})
	}
	wg.Wait()
	if w.overlapped.Load() {
		t.Error("two goroutines wrote to Log at the same time")
	}
	if w.partial.Load() {
		t.Error("a Write to Log did not end its line")
	}
}

// TestBuildTags checks that the build has the tags that the generators
// saw: those of -tags and those of GOFLAGS, which an explicit -tags
// replaces.
func TestBuildTags(t *testing.T) {
	t.Setenv("GOFLAGS", "-tags=fromenv")
	d := &runner{o: Options{Tags: []string{"one", "two"}}, dir: t.TempDir()}
	if got, want := d.buildArgs("exe"), []string{"build", "-o", "exe", "-tags=one,two,fromenv", "."}; !slices.Equal(got, want) {
		t.Errorf("go %s, want go %s", strings.Join(got, " "), strings.Join(want, " "))
	}
	// Without -tags the go command reads GOFLAGS by itself.
	d.o.Tags = nil
	if got, want := d.buildArgs("exe"), []string{"build", "-o", "exe", "."}; !slices.Equal(got, want) {
		t.Errorf("without tags: go %s, want go %s", strings.Join(got, " "), strings.Join(want, " "))
	}
	// The output package, below dir: netman dev from the root of the
	// module, with main in cmd/app.
	d.out = filepath.Join(d.dir, "cmd", "app")
	if got, want := d.buildArgs("exe"), []string{"build", "-o", "exe", "./cmd/app"}; !slices.Equal(got, want) {
		t.Errorf("with the output package in cmd/app: go %s, want go %s", strings.Join(got, " "), strings.Join(want, " "))
	}
}

func TestOutput(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "cmd", "app")
	file := func(dir, name, pkg string) gen.File {
		return gen.File{Path: filepath.Join(dir, name), Source: []byte("// Code generated by netman. DO NOT EDIT.\n\npackage " + pkg + "\n")}
	}
	for _, c := range []struct {
		name  string
		files []gen.File
		out   string
	}{
		{"main in cmd/app", []gen.File{file(app, "newman_gen.go", "main"), file(app, "netman_gen.go", "main"), file(app, "netman_scope_gen.go", "main")}, app},
		{"main in Dir", []gen.File{file(root, "netman_gen.go", "main")}, root},
		{"netman_gen.go removed elsewhere", []gen.File{{Path: filepath.Join(root, "netman_gen.go")}, file(app, "netman_gen.go", "main")}, app},
	} {
		out, ok := output(c.files)
		if !ok || out != c.out {
			t.Errorf("%s: output = %q, %t; want %q, true", c.name, out, ok, c.out)
		}
	}
	if _, ok := output([]gen.File{file(app, "newman_gen.go", "main")}); ok {
		t.Error("output found a netman_gen.go among files without one")
	}
}

// TestCycleError checks that an error of gen, which names its package,
// goes to the log with the prefix of netman dev alone.
func TestCycleError(t *testing.T) {
	var log bytes.Buffer
	d := &runner{o: Options{Log: &log, Patterns: []string{"./..."}}, dir: filepath.Join(t.TempDir(), "gone")}
	if d.cycle(context.Background(), true).generated {
		t.Error("the cycle generated the code of a directory that does not exist")
	}
	if got := log.String(); !strings.HasPrefix(got, "netman dev: loading packages: ") || strings.Count(got, "\n") != 1 {
		t.Errorf("the log is\n%s", got)
	}
}

func TestShape(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.go")
	write := func(src string) [32]byte {
		t.Helper()
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return shape(p)
	}
	const base = "// Package a does.\n//\n//netman:title A\npackage a\n\n// F does.\n//\n//netman:get /a\nfunc F() int {\n\treturn 1\n}\n\ntype T struct {\n\tX int `validate:\"min=1\"`\n}\n\nfunc (t *T) M() {}\n"
	a := write(base)
	edit := func(old, new string) string {
		t.Helper()
		if !strings.Contains(base, old) {
			t.Fatalf("the file has no %q", old)
		}
		return strings.Replace(base, old, new, 1)
	}
	// Only the bodies of functions and methods leave the shape as it is.
	for name, src := range map[string]string{
		"body":           edit("\treturn 1\n", "\t// two\n\treturn 2\n"),
		"body of method": edit("M() {}", "M() { t.X++ }"),
		"empty body":     edit("\treturn 1\n", ""),
	} {
		if write(src) != a {
			t.Errorf("%s changed the shape", name)
		}
	}
	// Everything else is what the generators may read.
	for name, src := range map[string]string{
		"directive":         edit("//netman:get /a", "//netman:get /b"),
		"tag":               edit("min=1", "min=2"),
		"signature":         edit("F() int {", "F() int64 {"),
		"package doc":       edit("// Package a does.", "// Package a does more."),
		"package directive": edit("//netman:title A", "//netman:title B"),
		"new directive":     edit("//netman:title A\n", "//netman:title A\n//netman:openapi /openapi.json\n"),
		"build constraint":  "//go:build linux\n\n" + base,
		"loose comment":     edit("\ntype T", "\n//netman:loose\n\ntype T"),
		"body into a decl":  edit("{\n\treturn 1\n}", "{\n}\n\nvar _ = 1"),
		"function literal":  edit("func (t *T) M() {}", "var G = func() int { return 1 }"),
	} {
		if write(src) == a {
			t.Errorf("%s did not change the shape", name)
		}
	}
	if write("//go:build linux\n\n"+base) == write("//go:build darwin\n\n"+base) {
		t.Error("the build constraint did not change the shape")
	}
	// In a package main the generators read the bodies too: main calls
	// netman.Run, and a use of serve is NT011.
	const main = "package main\n\nimport \"os\"\n\nfunc main() {\n\tos.Exit(serve())\n}\n"
	if write(main) == write(strings.Replace(main, "os.Exit(serve())", "netman.Run()", 1)) {
		t.Error("a body of a package main did not change the shape")
	}
	// Not in its tests, which are not part of the application: only what
	// they declare counts.
	test := filepath.Join(dir, "main_test.go")
	writeTest := func(src string) [32]byte {
		t.Helper()
		if err := os.WriteFile(test, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return shape(test)
	}
	const mainTest = "package main\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tt.Fatal(\"HELLO\")\n}\n"
	if writeTest(mainTest) != writeTest(strings.Replace(mainTest, "HELLO", "HELLO!", 1)) {
		t.Error("a body of a test of a package main changed the shape")
	}
	if writeTest(mainTest) == writeTest(mainTest+"\nfunc netmanF() {}\n") {
		t.Error("a declaration of a test of a package main did not change the shape")
	}
	// A file that does not parse hashes as it is.
	if write("package a\n\nfunc F() {\n") == write("package a\n\nfunc F() {\n\n") {
		t.Error("a file with a syntax error did not change the shape")
	}
}
