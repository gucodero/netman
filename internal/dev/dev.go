// Package dev serves an application of netman and restarts it on every
// change: netman dev.
package dev

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/gen"
	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
)

// Options says what to serve.
type Options struct {
	// Dir is where the generators and the application run: the directory
	// of the package main, or one above it, such as the root of the module,
	// with Patterns that take it.
	Dir      string
	Patterns []string
	Tags     []string
	// Listener is the socket to serve on; nil listens on Addr, and "" is
	// ":$PORT", or ":8080" without $PORT.
	Listener net.Listener
	Addr     string
	// Args are the arguments of the application.
	Args []string
	// Poll is how often the files are checked; 0 is 300ms.
	Poll time.Duration
	// Log receives the messages of netman dev; Stdout and Stderr, the output
	// of the application. Run writes to Log from several goroutines, one
	// Write at a time and a whole message in each.
	Log, Stdout, Stderr io.Writer
}

// StopTimeout is how long Run waits for the application to stop after
// SIGTERM before it kills it, and says so in Log: a bit more than the
// default ShutdownTimeout of netman. It does not follow the one that the
// application sets in its NetmanConfig.
var StopTimeout = 15 * time.Second

// Run generates the code, builds the application and serves it on a socket
// that it keeps open, so that requests wait while the application restarts.
// It builds the output package, the package main where the generators
// write netman_gen.go, wherever Dir is; in an application of netman v0.4
// whose output package is a library, it builds the package of Dir, which
// calls it. When a file changes it cancels the work in progress, generates
// the code again unless only the bodies of functions out of the files of a
// package main changed, builds and restarts. Of the tests, only what those
// of the output package declare is a change: the generators read it.
// A failed generation or build leaves the previous version serving, and a
// failed generation stays owed: the next change generates even if it only
// changes a body. Run returns when ctx is done. The application stops with
// Run, and also on its own if this process is killed (see
// netman.ParentEnv). On Windows Run fails before it does anything.
func Run(ctx context.Context, o Options) error {
	if err := supported(runtime.GOOS); err != nil {
		return err
	}
	if o.Poll == 0 {
		o.Poll = 300 * time.Millisecond
	}
	for _, w := range []*io.Writer{&o.Log, &o.Stdout, &o.Stderr} {
		if *w == nil {
			*w = io.Discard
		}
	}
	if len(o.Patterns) == 0 {
		o.Patterns = []string{"./..."}
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	root, err := moduleRoot(ctx, dir)
	if err != nil {
		return err
	}
	ln := o.Listener
	if ln == nil {
		addr := o.Addr
		if addr == "" {
			addr = ":8080"
			if port := os.Getenv("PORT"); port != "" {
				addr = ":" + port
			}
		}
		if ln, err = net.Listen("tcp", addr); err != nil {
			return err
		}
	}
	defer ln.Close()
	tcp, ok := ln.(*net.TCPListener)
	if !ok {
		return fmt.Errorf("netman dev serves on TCP, not on %T", ln)
	}
	socket, err := tcp.File()
	if err != nil {
		return err
	}
	defer socket.Close()
	bin, err := os.MkdirTemp("", "netman-dev")
	if err != nil {
		return err
	}
	defer os.RemoveAll(bin)

	d := &runner{o: o, dir: dir, out: dir, build: dir, socket: socket, bin: bin}
	defer d.stop()
	d.logf("serving on %s", ln.Addr())

	tick := time.NewTicker(o.Poll)
	defer tick.Stop()
	return watch(ctx, root, d.outDir, tick.C, d.cycle)
}

// supported reports whether netman dev runs on an operating system. Run
// hands its socket to the application as an inherited file and stops it
// with SIGTERM: Windows has neither, and each cycle would fail to start
// the application while the requests wait on the socket.
func supported(goos string) error {
	if goos == "windows" {
		return errors.New("netman dev does not run on Windows: it hands its socket to the application, which Windows does not allow; use WSL, or run go generate ./... and go run . after each change")
	}
	return nil
}

// watch is the scheduler of Run. It runs cycle once, generating, and then
// looks at the files of root on every tick: when one changed it cancels
// the cycle in progress and runs another one, which generates unless only
// the bodies of functions changed since the last cycle that generated (see
// shape). Of the tests, it looks only at those of mainDir, the directory of
// the output package, as the last cycle that generated found it, and only
// at what they declare: a change in the bodies of their functions starts
// nothing. When mainDir changes, the tests that it leaves and those that
// it takes are not a change: the generation that moved it read them.
// cycle reports whether it generated the code: a generation that failed or
// was cancelled stays owed to the next cycle. There is one cycle at a
// time. watch returns when ctx is done, after the cycle in progress, or
// with an error when a cycle panics.
func watch(ctx context.Context, root string, mainDir func() string, tick <-chan time.Time, cycle func(ctx context.Context, generate bool) (generated bool)) error {
	dir := mainDir()
	files := scan(root, dir)
	shapes := make(map[string][32]byte)
	for p := range files {
		shapes[p] = shape(p)
	}
	var (
		cur     *job // the cycle in progress
		needGen = true
		pending = true
	)
	defer func() {
		if cur != nil {
			cur.cancel()
			<-cur.done
		}
	}()
	for {
		if pending && cur == nil {
			cur = begin(ctx, needGen, cycle)
			pending, needGen = false, false
		}
		var done chan struct{}
		if cur != nil {
			done = cur.done
		}
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			cur.cancel()
			if cur.panicked != nil {
				return cur.panicked
			}
			// A generation that failed is still owed: the next change may
			// fix it without changing a declaration.
			needGen = needGen || cur.generate && !cur.generated
			cur = nil
		case <-tick:
			nd := mainDir()
			now := scan(root, nd)
			if nd != dir {
				// The generation that moved the output package read the
				// tests of nd: they are where the next changes start from.
				for p := range files {
					if isTestOf(p, dir) {
						delete(files, p)
						delete(shapes, p)
					}
				}
				for p, s := range now {
					if isTestOf(p, nd) {
						files[p] = s
						shapes[p] = shape(p)
					}
				}
				dir = nd
			}
			changed := diff(files, now)
			if len(changed) == 0 {
				continue
			}
			files = now
			stale := false
			for _, p := range changed {
				s, ok := shapes[p]
				ns := shape(p)
				decl := !ok || s != ns || !strings.HasSuffix(p, ".go")
				if decl {
					needGen = true
				}
				// A test is not part of the application: only what it
				// declares matters, to the generators.
				if decl || !strings.HasSuffix(p, "_test.go") {
					stale = true
				}
				shapes[p] = ns
				if _, exists := now[p]; !exists {
					delete(shapes, p)
				}
			}
			if !stale {
				continue
			}
			if cur != nil {
				cur.cancel() // what it does is stale; the next cycle redoes it
				needGen = needGen || cur.generate
			}
			pending = true
		}
	}
}

// isTestOf reports whether p is a test of the package of dir.
func isTestOf(p, dir string) bool {
	return strings.HasSuffix(p, "_test.go") && filepath.Dir(p) == dir
}

// job is a cycle in progress.
type job struct {
	cancel   context.CancelFunc
	done     chan struct{}
	generate bool
	// generated says, once done is closed, that the cycle wrote the
	// generated code.
	generated bool
	// panicked is the panic of the cycle, if it did.
	panicked error
}

// begin starts a cycle. A panic of the cycle, which is a bug of netman or
// of a generator, would end the process at once, leaving the application
// and the directory of its builds behind: it goes to the job instead, for
// Run to return it after stopping the application.
func begin(ctx context.Context, generate bool, cycle func(context.Context, bool) bool) *job {
	cctx, cancel := context.WithCancel(ctx)
	j := &job{cancel: cancel, done: make(chan struct{}), generate: generate}
	go func() {
		defer close(j.done)
		defer func() {
			if r := recover(); r != nil {
				j.panicked = fmt.Errorf("netman dev: internal error: panic: %v\n\n%s\nplease report it at https://github.com/gucodero/netman/issues", r, debug.Stack())
			}
		}()
		j.generated = cycle(cctx, generate)
	}()
	return j
}

type runner struct {
	o      Options
	dir    string
	socket *os.File
	bin    string
	builds int

	mu   sync.Mutex
	app  *exec.Cmd
	exit chan struct{}
	// out is the directory of the output package, where the last cycle that
	// generated wrote netman_gen.go, and build the one of the package that
	// is built: out, if the output package is a package main, and dir
	// otherwise. Both are dir until then.
	out, build string

	logMu sync.Mutex
}

// logf writes a message of netman dev to Log, with its prefix.
func (d *runner) logf(format string, args ...any) {
	d.print(fmt.Sprintf("netman dev: "+format, args...))
}

// print writes text to Log as lines of its own. Everything that goes to
// Log goes through here: the cycle and the goroutine that waits for the
// application write at the same time.
func (d *runner) print(text string) {
	d.logMu.Lock()
	defer d.logMu.Unlock()
	_, _ = io.WriteString(d.o.Log, text+"\n")
}

// cycle generates the code if generate, builds the application and
// restarts it. It reports whether it generated the code.
func (d *runner) cycle(ctx context.Context, generate bool) (generated bool) {
	start := time.Now()
	if generate {
		res, err := gen.Run(ctx, gen.Config{Dir: d.dir, Patterns: d.o.Patterns, Tags: d.o.Tags})
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			// The errors of gen name their package, as those of a library
			// do: here the prefix of netman dev takes its place.
			d.logf("%s", strings.TrimPrefix(err.Error(), "netman: "))
			return
		case !res.OK():
			d.logf("the code was not generated; the previous version keeps serving\n%s", res.Diagnostics.Format(d.dir))
			return
		}
		if len(res.Diagnostics) > 0 {
			d.print(res.Diagnostics.Format(d.dir)) // warnings
		}
		statuses, err := res.Check()
		if err == nil {
			err = res.Write()
		}
		if err != nil {
			d.logf("writing the generated code: %v", err)
			return
		}
		written := 0
		for _, s := range statuses {
			if s.Status != gen.UpToDate {
				written++
			}
		}
		d.logf("generated the code (%d files changed)", written)
		generated = true
		if out, build, ok := output(res.Files, d.dir); ok {
			d.mu.Lock()
			d.out, d.build = out, build
			d.mu.Unlock()
		}
	} else {
		d.logf("only the bodies of functions changed: not generating")
	}

	d.builds++
	exe := filepath.Join(d.bin, "app"+strconv.Itoa(d.builds))
	cmd := exec.CommandContext(ctx, "go", d.buildArgs(exe)...)
	cmd.Dir = d.dir
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		d.logf("the build failed; the previous version keeps serving\n%s", strings.TrimSpace(string(out)))
		return
	}
	d.stop()
	if err := d.start(exe); err != nil {
		d.logf("starting the application: %v", err)
		return
	}
	d.logf("started in %s", time.Since(start).Round(time.Millisecond))
	return generated
}

// output returns the directory of the output package, where files write
// netman_gen.go, and the one of the package to build: the output package,
// if it is a package main, and dir otherwise, in an application of netman
// v0.4 whose output package is a library that main, in dir, calls. It
// reports false if files do not write netman_gen.go.
func output(files []gen.File, dir string) (out, build string, ok bool) {
	for _, f := range files {
		if filepath.Base(f.Path) != analysis.Filename || f.Source == nil {
			continue
		}
		out, build = filepath.Dir(f.Path), dir
		if file, err := parser.ParseFile(token.NewFileSet(), f.Path, f.Source, parser.PackageClauseOnly); err == nil && file.Name.Name == "main" {
			build = out
		}
		return out, build, true
	}
	return "", "", false
}

// outDir returns the directory of the output package.
func (d *runner) outDir() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.out == "" {
		return d.dir
	}
	return d.out
}

// buildDir returns the directory of the package to build.
func (d *runner) buildDir() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.build == "" {
		return d.dir
	}
	return d.build
}

// buildArgs are the arguments of the go command that builds the package of
// buildDir into exe, from dir, with the build tags that the generators saw:
// an explicit -tags replaces the one of GOFLAGS, so it carries those too.
func (d *runner) buildArgs(exe string) []string {
	args := []string{"build", "-o", exe}
	if len(d.o.Tags) > 0 {
		args = append(args, analysis.TagsFlag(d.dir, d.o.Tags))
	}
	pkg := "."
	build := d.buildDir()
	if rel, err := filepath.Rel(d.dir, build); err != nil {
		pkg = build
	} else if rel != "." {
		pkg = "./" + filepath.ToSlash(rel)
	}
	return append(args, pkg)
}

func (d *runner) start(exe string) error {
	cmd := exec.Command(exe, d.o.Args...)
	cmd.Dir = d.dir
	cmd.Stdout, cmd.Stderr = d.o.Stdout, d.o.Stderr
	// The application watches a pipe that nobody writes to. This end of it
	// is closed when the application exits, or by the kernel when this
	// process does, however that happens: a process that is killed cannot
	// stop the application, which would keep the socket otherwise.
	alive, hold, err := os.Pipe()
	if err != nil {
		return err
	}
	defer alive.Close()
	cmd.ExtraFiles = []*os.File{d.socket, alive} // descriptors 3 and 4
	cmd.Env = append(os.Environ(), netman.ListenerEnv+"=3", netman.ParentEnv+"=4")
	if err := cmd.Start(); err != nil {
		hold.Close()
		return err
	}
	exit := make(chan struct{})
	d.mu.Lock()
	d.app, d.exit = cmd, exit
	d.mu.Unlock()
	go func() {
		err := cmd.Wait()
		hold.Close()
		close(exit)
		d.mu.Lock()
		current := d.app == cmd
		d.mu.Unlock()
		if current {
			d.logf("the application exited (%v); it starts again on the next change", errOrOK(err))
		}
	}()
	return nil
}

func errOrOK(err error) string {
	if err == nil {
		return "status 0"
	}
	return err.Error()
}

// stop stops the application, if it runs: SIGTERM, then SIGKILL after
// StopTimeout, which it logs: the application was cut in the middle of
// stopping.
func (d *runner) stop() {
	d.mu.Lock()
	cmd, exit := d.app, d.exit
	d.app = nil
	d.mu.Unlock()
	if cmd == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-exit:
	case <-time.After(StopTimeout):
		_ = cmd.Process.Kill()
		<-exit
		d.logf("the application did not stop in the %s that netman dev waits after SIGTERM: killed", StopTimeout)
	}
	_ = os.Remove(cmd.Path)
}

func moduleRoot(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "env", "GOMOD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" || gomod == os.DevNull {
		return "", errors.New("netman dev runs in a module: there is no go.mod")
	}
	return filepath.Dir(gomod), nil
}

// stamp tells whether a file changed.
type stamp struct {
	mod  time.Time
	size int64
}

// generated are the files that netman, newman and tagman write: they change
// because of the others.
var generated = map[string]bool{
	analysis.Filename: true, codegen.TestFilename: true, codegen.ScopeFilename: true,
	newman.DefaultFilename: true, newman.StructsFilename: true, tagman.Filename: true,
}

// scan returns the files that make the application: its .go files, except
// tests and generated files, newman.yaml, go.mod and go.sum. It returns
// the tests of mainDir too, the directory of the package main: the
// generators read what they declare. mainDir is under root as text, as Run
// finds them: the go command, which runs in mainDir, does not resolve the
// links of its path.
func scan(root, mainDir string) map[string]stamp {
	out := make(map[string]stamp)
	_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := e.Name()
		if e.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			if p != root {
				if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
					return filepath.SkipDir // another module
				}
			}
			return nil
		}
		watched := name == "newman.yaml" || name == "go.mod" || name == "go.sum" ||
			strings.HasSuffix(name, ".go") && !generated[name] && (!strings.HasSuffix(name, "_test.go") || filepath.Dir(p) == mainDir)
		if !watched {
			return nil
		}
		if info, err := e.Info(); err == nil {
			out[p] = stamp{info.ModTime(), info.Size()}
		}
		return nil
	})
	return out
}

func diff(old, now map[string]stamp) []string {
	var out []string
	for p, s := range now {
		if old[p] != s {
			out = append(out, p)
		}
	}
	for p := range old {
		if _, ok := now[p]; !ok {
			out = append(out, p)
		}
	}
	return out
}

// shape hashes a Go file without the bodies of its functions, which the
// generators do not read out of the files of a package main: the rest (the
// declarations, every comment, the build constraints) may change what they
// generate. In a package main they read the bodies too: main calls
// netman.Run, which marks the output package, and a use of serve is NT011.
// Its tests are not part of the application: what they declare is all that
// changes the code, and a change in their bodies would restart it for
// nothing. A file of a package main that is not a test, one that cannot be
// parsed, or one that is not Go, hashes its bytes.
func shape(p string) [32]byte {
	src, err := os.ReadFile(p)
	if err != nil || !strings.HasSuffix(p, ".go") {
		return sha256.Sum256(src)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, p, src, parser.SkipObjectResolution)
	if err != nil || f.Name.Name == "main" && !strings.HasSuffix(p, "_test.go") {
		return sha256.Sum256(src)
	}
	h := sha256.New()
	last := 0
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		// The braces stay, so that what was inside cannot pass for what
		// is outside.
		open, end := fset.Position(fd.Body.Lbrace).Offset+1, fset.Position(fd.Body.Rbrace).Offset
		if open < last || end < open || end > len(src) {
			return sha256.Sum256(src)
		}
		h.Write(src[last:open])
		last = end
	}
	h.Write(src[last:])
	return [32]byte(h.Sum(nil))
}
