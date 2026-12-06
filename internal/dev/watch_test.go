package dev

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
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
	cycle := func(ctx context.Context, generate bool) bool {
		if running.Add(1) > 1 {
			t.Error("two cycles at the same time")
		}
		defer running.Add(-1)
		c := &fakeCycle{generate: generate, ctx: ctx, ret: make(chan bool)}
		select {
		case w.cycles <- c:
		case <-w.released:
			return false
		}
		select {
		case generated := <-c.ret:
			return generated
		case <-w.released:
			return false
		}
	}
	go func() {
		defer close(w.stopped)
		if err := watch(ctx, w.dir, w.tick, cycle); err != nil {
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

// write writes a file at once, by renaming it, since watch may be looking:
// a file half written does not parse, and that generates. The file has a
// modification time of its own, so that the change shows whatever the
// resolution of the file system.
func (w *watching) write(name, src string) {
	w.t.Helper()
	p := filepath.Join(w.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	tmp := filepath.Join(w.staging, "file")
	if err := os.WriteFile(tmp, []byte(src), 0o644); err != nil {
		w.t.Fatal(err)
	}
	w.mod = w.mod.Add(time.Second)
	if err := os.Chtimes(tmp, w.mod, w.mod); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		w.t.Fatal(err)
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
		"a_test.go", "netman_gen.go", "b/newman_gen.go", "b/newman_structs_gen.go", "b/tagman_gen.go", "openapi.json",
		"testdata/x.go", "vendor/v/v.go", "node_modules/n/n.go", ".git/x.go", "_tmp/x.go",
		"other/go.mod", "other/o.go",
	} {
		w.write(name, "package x\n")
	}
	w.look()
	w.idle("a file that is not watched")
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
	err := watch(context.Background(), t.TempDir(), nil, func(context.Context, bool) bool { panic("a bug of a generator") })
	if err == nil || !strings.Contains(err.Error(), "panic: a bug of a generator") || !strings.Contains(err.Error(), "watch_test.go") {
		t.Errorf("watch returned %v, want the panic and its stack", err)
	}
}
