package dev

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	edit := func(old, new string) {
		t.Helper()
		p := filepath.Join(dir, "hello", "hello.go")
		b, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(b, []byte(old)) {
			t.Fatalf("hello.go has no %q: %v", old, err)
		}
		if err := os.WriteFile(p, bytes.Replace(b, []byte(old), []byte(new), 1), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The requests made before the first start wait on the socket.
	if code, body := get("/hello/ada"); code != 200 || !strings.Contains(body, "Hello, ada!") {
		t.Fatalf("first request: %d %s\n%s", code, body, log.String())
	}

	edit(`"Hello, "`, `"Hi, "`)
	waitFor("the new body", func() bool { _, b := get("/hello/ada"); return strings.Contains(b, "Hi, ada!") })
	if !strings.Contains(log.String(), "only the bodies of functions changed") {
		t.Errorf("a new body generated the code\n%s", log.String())
	}

	edit("// Greet returns", `// Bye says goodbye.
//
//netman:get /bye/{name}
func (c *HelloController) Bye(ctx context.Context, in GreetIn) (Greeting, error) {
	return Greeting{Message: "Bye, " + in.Name}, nil
}

// Greet returns`)
	waitFor("the new route", func() bool { code, _ := get("/bye/ada"); return code == 200 })
	if strings.Count(log.String(), "generated the code") < 2 {
		t.Errorf("a new route did not generate the code\n%s", log.String())
	}

	// A route whose body does not compile is not generated, and fixing the
	// body alone generates it.
	edit("// Greet returns", `// Later says goodbye too.
//
//netman:get /later/{name}
func (c *HelloController) Later(ctx context.Context, in GreetIn) (Greeting, error) {
	return Greeting{Message: missing + in.Name}, nil
}

// Greet returns`)
	waitFor("the failed generation", logs("the code was not generated"))
	edit(`missing + in.Name`, `"Later, " + in.Name`)
	waitFor("the route of the fixed body", func() bool { code, _ := get("/later/ada"); return code == 200 })

	// A name that a test of main declares changes the generated code, which
	// may not give it to an import.
	client0, err := os.ReadFile(filepath.Join(dir, "netman_gen_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	mainTest, err := os.ReadFile(filepath.Join(dir, "main_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	started := strings.Count(log.String(), "started in")
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), append(mainTest, "\nfunc url() string { return \"\" }\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	// The cycle ends before the next change, which would cancel it.
	waitFor("the code generated for the name of the test", func() bool {
		b, err := os.ReadFile(filepath.Join(dir, "netman_gen_test.go"))
		return err == nil && !bytes.Equal(b, client0) && strings.Count(log.String(), "started in") > started
	})

	edit(`"Hi, "`, `undefined + "Hi, "`)
	waitFor("the failed build", logs("the build failed"))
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
	// A file that does not parse hashes as it is.
	if write("package a\n\nfunc F() {\n") == write("package a\n\nfunc F() {\n\n") {
		t.Error("a file with a syntax error did not change the shape")
	}
}
