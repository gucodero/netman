package dev

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// fakeCycle is a cycle of watch that the test holds: it returns what the
// test sends on ret.
type fakeCycle struct {
	generate bool
	ctx      context.Context
	ret      chan bool
}

// watching is a watch on a directory, with a cycle that builds nothing and
// ticks that the test sends.
type watching struct {
	t   *testing.T
	dir string
	// staging is where write prepares a file, out of dir.
	staging string
	tick    chan time.Time
	cycles  chan *fakeCycle
	cancel  context.CancelFunc
	// main is the directory of the output package, if not dir.
	main atomic.Pointer[string]
	// released is closed when the test ends, for the cycles it left.
	released chan struct{}
	stopped  chan struct{}
	mod      time.Time
}

const watchTimeout = 30 * time.Second

func startWatch(t *testing.T, files map[string]string) *watching {
	t.Helper()
	w := &watching{
		t: t, dir: t.TempDir(), staging: t.TempDir(), tick: make(chan time.Time), cycles: make(chan *fakeCycle),
		released: make(chan struct{}), stopped: make(chan struct{}),
		mod: time.Now().Add(-time.Hour).Truncate(time.Second),
	}
	for name, src := range files {
		w.write(name, src)
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	var running atomic.Int32
	cycle := func(ctx context.Context, generate bool) cycleResult {
		if running.Add(1) > 1 {
			t.Error("two cycles at the same time")
		}
		defer running.Add(-1)
		c := &fakeCycle{generate: generate, ctx: ctx, ret: make(chan bool)}
		select {
		case w.cycles <- c:
		case <-w.released:
			return cycleResult{}
		}
		select {
		case generated := <-c.ret:
			return cycleResult{generated: generated}
		case <-w.released:
			return cycleResult{}
		}
	}
	go func() {
		defer close(w.stopped)
		mainDir := func() string {
			if m := w.main.Load(); m != nil {
				return *m
			}
			return w.dir
		}
		if err := watch(ctx, w.dir, mainDir, w.tick, cycle); err != nil {
			t.Errorf("watch: %v", err)
		}
	}()
	t.Cleanup(func() {
		cancel()
		close(w.released)
		<-w.stopped
	})
	return w
}

func (w *watching) write(name, src string) {
	w.t.Helper()
	p := filepath.Join(w.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	w.mod = w.mod.Add(time.Second)
	writeWatchedFile(w.t, w.staging, p, []byte(src), w.mod)
}

// writeWatchedFile replaces a file atomically, with a distinct modification
// time even on a filesystem with coarse timestamp resolution.
func writeWatchedFile(t *testing.T, staging, path string, src []byte, mod time.Time) {
	t.Helper()
	tmp := filepath.Join(staging, "file")
	if err := os.WriteFile(tmp, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, mod, mod); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// look makes watch look at the files, and returns once it has.
func (w *watching) look() {
	w.t.Helper()
	for range 2 { // watch takes the second tick after it is done with the first
		select {
		case w.tick <- time.Time{}:
		case <-time.After(watchTimeout):
			w.t.Fatal("watch does not take the tick")
		}
	}
}

// next returns the cycle that watch started, which must generate or not.
func (w *watching) next(generate bool) *fakeCycle {
	w.t.Helper()
	select {
	case c := <-w.cycles:
		if c.generate != generate {
			w.t.Fatalf("the cycle has generate=%t, want %t", c.generate, generate)
		}
		return c
	case <-time.After(watchTimeout):
		w.t.Fatal("no cycle started")
		return nil
	}
}

// finish ends a cycle that was not cancelled, and returns once watch knows:
// it cancels the context of a cycle when it is done with it.
func (w *watching) finish(c *fakeCycle, generated bool) {
	w.t.Helper()
	select {
	case c.ret <- generated:
	case <-time.After(watchTimeout):
		w.t.Fatal("the cycle does not end")
	}
	w.cancelled(c)
}

// idle checks that watch started no cycle.
func (w *watching) idle(why string) {
	w.t.Helper()
	select {
	case c := <-w.cycles:
		w.t.Fatalf("%s started a cycle (generate=%t)", why, c.generate)
	case <-time.After(20 * time.Millisecond):
	}
}

// cancelled waits for watch to cancel the cycle.
func (w *watching) cancelled(c *fakeCycle) {
	w.t.Helper()
	select {
	case <-c.ctx.Done():
	case <-time.After(watchTimeout):
		w.t.Fatal("the cycle in progress was not cancelled")
	}
}

const (
	watchedFile = "package a\n\n// F does.\nfunc F() int {\n\treturn 1\n}\n"
	newBody     = "package a\n\n// F does.\nfunc F() int {\n\treturn 2\n}\n"
	otherBody   = "package a\n\n// F does.\nfunc F() int {\n\treturn 3\n}\n"
	newDecl     = "package a\n\n// F does.\nfunc F() int64 {\n\treturn 2\n}\n"
)

// TestWatch checks when watch generates: at the start and when something
// other than the body of a function changed.
func TestWatch(t *testing.T) {
	w := startWatch(t, map[string]string{"go.mod": "module example.com/a\n", "a.go": watchedFile})
	w.finish(w.next(true), true)
	w.look()
	w.idle("no change")

	w.write("a.go", newBody)
	w.look()
	w.finish(w.next(false), false)

	w.write("a.go", newDecl)
	w.look()
	w.finish(w.next(true), true)

	for _, name := range []string{"newman.yaml", "go.mod", "go.sum", "b/b.go"} {
		w.write(name, "package b\n")
		w.look()
		w.finish(w.next(true), true)
	}
	if err := os.Remove(filepath.Join(w.dir, "b", "b.go")); err != nil {
		t.Fatal(err)
	}
	w.look()
	w.finish(w.next(true), true)
	w.look()
	w.idle("a file removed before")
	w.write("b/b.go", "package b\n") // as it was: it is a new file all the same
	w.look()
	w.finish(w.next(true), true)

	// What scan leaves out starts nothing.
	for _, name := range []string{
		"b/b_test.go", "netman_gen_test.go", "netman_gen.go", "b/newman_gen.go", "b/newman_structs_gen.go", "b/tagman_gen.go", "openapi.json",
		"testdata/x.go", "vendor/v/v.go", "node_modules/n/n.go", ".git/x.go", "_tmp/x.go",
		"other/go.mod", "other/o.go",
	} {
		w.write(name, "package x\n")
	}
	w.look()
	w.idle("a file that is not watched")
}

const (
	testFile     = "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tF()\n}\n"
	testBody     = "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tt.Log(F())\n}\n"
	testDecl     = "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tF()\n}\n\nfunc netmanF() {}\n"
	testDeclBody = "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tt.Log(F())\n}\n\nfunc netmanF() {}\n"
)

// TestWatchTests checks that a test of the output package, out of a
// package main, counts for what it declares, which the generators read, and
// not for the bodies of its functions, which are not part of the
// application.
func TestWatchTests(t *testing.T) {
	w := startWatch(t, map[string]string{"a.go": watchedFile})
	w.finish(w.next(true), true)

	w.write("a_test.go", testFile)
	w.look()
	w.finish(w.next(true), true)
	w.write("a_test.go", testBody)
	w.look()
	w.idle("the body of a test")

	// A generation that fails because of what the test declares is owed:
	// the body of the test does not pay it, what it declares does.
	w.write("a_test.go", testDecl)
	w.look()
	w.finish(w.next(true), false)
	w.write("a_test.go", testDeclBody)
	w.look()
	w.idle("the body of a test, with a generation owed")
	w.write("a_test.go", testBody)
	w.look()
	w.finish(w.next(true), true)

	// The body of a test leaves the cycle in progress alone.
	w.write("a.go", newBody)
	w.look()
	c := w.next(false)
	w.write("a_test.go", testFile)
	w.look()
	if c.ctx.Err() != nil {
		t.Fatal("the body of a test cancelled the cycle in progress")
	}
	w.finish(c, false)
	w.look()
	w.idle("the body of a test, during a cycle")

	if err := os.Remove(filepath.Join(w.dir, "a_test.go")); err != nil {
		t.Fatal(err)
	}
	w.look()
	w.finish(w.next(true), true)
}

// TestWatchMoves checks that the output package that the first generation
// finds out of Dir, as with netman dev from the root of the module and main
// in cmd/app, does not start another cycle: the tests that watch leaves,
// those of Dir, and those that it takes, those of cmd/app, are not a
// change. Then the tests of cmd/app count, and those of Dir do not.
func TestWatchMoves(t *testing.T) {
	const mainFile = "package main\n\nfunc main() {}\n"
	const mainTest = "package main\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {}\n"
	w := startWatch(t, map[string]string{
		"a.go": watchedFile, "a_test.go": testFile,
		"cmd/app/main.go": mainFile, "cmd/app/main_test.go": mainTest,
	})
	c := w.next(true)
	app := filepath.Join(w.dir, "cmd", "app")
	w.main.Store(&app)
	w.finish(c, true)
	w.look()
	w.idle("the output package in cmd/app")

	w.write("a_test.go", testDecl)
	w.look()
	w.idle("a test of Dir, out of the output package")
	w.write("cmd/app/main_test.go", strings.Replace(mainTest, "{}\n", "{\n\tt.Log(1)\n}\n", 1))
	w.look()
	w.idle("the body of a test of cmd/app")
	w.write("cmd/app/main_test.go", mainTest+"\nfunc netmanF() {}\n")
	w.look()
	w.finish(w.next(true), true)

	// Back to Dir: the same.
	w.main.Store(nil)
	w.look()
	w.idle("the output package back in Dir")
}

// TestScanTests checks that scan returns the tests of the directory of
// main and no other, with the root of the module as Run finds it: also
// when the path of the directory goes through a link.
func TestScanTests(t *testing.T) {
	parent := t.TempDir()
	mod := filepath.Join(parent, "real", "mod")
	for _, name := range []string{
		"go.mod", "root_test.go", "lib/lib.go", "lib/lib_test.go",
		"cmd/app/main.go", "cmd/app/main_test.go", "cmd/app/netman_gen.go", "cmd/app/netman_gen_test.go", "cmd/app/sub/sub_test.go",
	} {
		p := filepath.Join(mod, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("module example.com/a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, mod string) {
		dir := filepath.Join(mod, "cmd", "app")
		root, err := moduleRoot(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for p := range scan(root, dir) {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, filepath.ToSlash(rel))
		}
		slices.Sort(got)
		want := []string{"cmd/app/main.go", "cmd/app/main_test.go", "go.mod", "lib/lib.go"}
		if !slices.Equal(got, want) {
			t.Errorf("scan returned %v, want %v", got, want)
		}
	}
	t.Run("plain", func(t *testing.T) { check(t, mod) })
	t.Run("link", func(t *testing.T) {
		link := filepath.Join(parent, "link")
		if err := os.Symlink(filepath.Join(parent, "real"), link); err != nil {
			t.Skipf("no links here: %v", err)
		}
		check(t, filepath.Join(link, "mod"))
	})
}

// TestWatchOwed checks that a generation that failed is owed to the next
// cycle, even if only a body changes.
func TestWatchOwed(t *testing.T) {
	w := startWatch(t, map[string]string{"a.go": watchedFile})
	w.finish(w.next(true), false) // it failed
	w.look()
	w.idle("a failed generation")

	w.write("a.go", newBody)
	w.look()
	w.finish(w.next(true), false) // and again
	w.write("a.go", otherBody)
	w.look()
	w.finish(w.next(true), true)

	w.write("a.go", newBody)
	w.look()
	w.finish(w.next(false), false)
	// A cycle that did not have to generate owes nothing.
	w.write("a.go", otherBody)
	w.look()
	w.finish(w.next(false), false)
}

// TestWatchCancel checks that a change cancels the cycle in progress, and
// that the next one generates if the cancelled one had to.
func TestWatchCancel(t *testing.T) {
	w := startWatch(t, map[string]string{"a.go": watchedFile})
	first := w.next(true)
	w.write("a.go", newBody)
	w.look()
	w.cancelled(first)
	w.idle("a cycle that is still running")
	first.ret <- false
	second := w.next(true) // the generation of the first one
	// Cancelled after it generated, it is generated again all the same:
	// the files changed meanwhile.
	w.write("a.go", otherBody)
	w.look()
	w.cancelled(second)
	second.ret <- true
	w.finish(w.next(true), true)

	w.write("a.go", newBody)
	w.look()
	third := w.next(false)
	w.write("a.go", otherBody)
	w.look()
	w.cancelled(third)
	third.ret <- false
	w.finish(w.next(false), false) // nothing was owed

	// A declaration that changes during a cycle that does not generate.
	w.write("a.go", newBody)
	w.look()
	fourth := w.next(false)
	w.write("a.go", newDecl)
	w.look()
	w.cancelled(fourth)
	fourth.ret <- false
	w.finish(w.next(true), true)
}

// TestWatchCompletedDuringScan lets the first job finish after watch selects
// a tick, but before it handles the body edit seen on that tick.
func TestWatchCompletedDuringScan(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  string
		fails bool
	}{
		{name: "valid edit", edit: newBody},
		{name: "invalid edit", edit: strings.Replace(watchedFile, "return 1", "return missing", 1), fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, staging := t.TempDir(), t.TempDir()
			path := filepath.Join(dir, "a.go")
			mod := time.Now().Truncate(time.Second)
			writeWatchedFile(t, staging, path, []byte(watchedFile), mod)

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				tick := make(chan time.Time)
				scanning, resume := make(chan struct{}), make(chan struct{})
				finish := make(chan struct{})
				cycles := make(chan bool, 2)
				firstScan, firstCycle := true, true
				serving := ""
				mainDir := func() string {
					if firstScan {
						firstScan = false
					} else {
						close(scanning)
						<-resume
					}
					return dir
				}
				go func() {
					if err := watch(ctx, dir, mainDir, tick, func(ctx context.Context, generate bool) cycleResult {
						if firstCycle {
							firstCycle = false
							cycles <- generate
							select {
							case <-finish:
								return cycleResult{generated: generate, restart: func() { serving = "first" }}
							case <-ctx.Done():
								return cycleResult{}
							}
						}

						if serving != "first" {
							t.Error("the first binary was not published before the next build")
						}
						cycles <- generate
						if tc.fails {
							return cycleResult{}
						}
						return cycleResult{restart: func() { serving = "second" }}
					}); err != nil {
						t.Error(err)
					}
				}()
				if !<-cycles {
					t.Error("the first cycle did not generate")
				}
				writeWatchedFile(t, staging, path, []byte(tc.edit), mod.Add(time.Second))
				tick <- time.Now()
				<-scanning
				close(finish)
				synctest.Wait()
				close(resume)
				synctest.Wait()
				select {
				case generate := <-cycles:
					if generate {
						t.Error("a body edit repeated a completed generation")
					}
				default:
					t.Fatal("the body edit did not start another build")
				}
				want := "second"
				if tc.fails {
					want = "first"
				}
				if serving != want {
					t.Errorf("serving %q after the second build, want %q", serving, want)
				}
			})
		})
	}
}

// TestWatchDone checks that watch returns when its context is done, after
// the cycle in progress.
func TestWatchDone(t *testing.T) {
	w := startWatch(t, map[string]string{"a.go": watchedFile})
	c := w.next(true)
	w.cancel()
	w.cancelled(c)
	select {
	case <-w.stopped:
		t.Fatal("watch returned before the cycle in progress")
	case <-time.After(20 * time.Millisecond):
	}
	c.ret <- false
	select {
	case <-w.stopped:
	case <-time.After(watchTimeout):
		t.Fatal("watch did not return")
	}
}

// TestWatchPanic checks that a cycle that panics ends watch with an error,
// so that Run stops the application and cleans up, instead of ending the
// process at once.
func TestWatchPanic(t *testing.T) {
	err := watch(context.Background(), t.TempDir(), func() string { return "" }, nil, func(context.Context, bool) cycleResult { panic("a bug of a generator") })
	if err == nil || !strings.Contains(err.Error(), "panic: a bug of a generator") || !strings.Contains(err.Error(), "watch_test.go") {
		t.Errorf("watch returned %v, want the panic and its stack", err)
	}
}
