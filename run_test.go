package netman

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
)

// runEnv makes the test binary run Run, with nothing registered, instead of
// the tests: see TestRunExits.
const runEnv = "NETMAN_TEST_RUN"

func TestMain(m *testing.M) {
	if os.Getenv(runEnv) != "" {
		Run()
		os.Exit(3) // Run does not return
	}
	os.Exit(m.Run())
}

// fakeApp is an App whose functions record their calls and fail with the
// error of their name in fail.
type fakeApp struct {
	fail   map[string]error
	cfg    Config
	mu     sync.Mutex
	called []string
}

func (f *fakeApp) call(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, name)
	return f.fail[name]
}

func (f *fakeApp) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.called)
}

func (f *fakeApp) app() App {
	return App{
		Start: func() error { return f.call("Start") },
		Close: func() error { return f.call("Close") },
		Config: func() (Config, error) {
			if err := f.call("Config"); err != nil {
				return Config{}, err
			}
			return f.cfg, nil
		},
		Router: func() (http.Handler, error) {
			if err := f.call("Router"); err != nil {
				return nil, err
			}
			return http.NotFoundHandler(), nil
		},
	}
}

// logRecorder is a slog.Handler that keeps each record as "LEVEL msg",
// followed by " err=..." if the record has an error.
type logRecorder struct {
	mu        sync.Mutex
	lines     []string
	listening chan struct{} // closed when the server logs that it listens
	once      sync.Once
}

func (l *logRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (l *logRecorder) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *logRecorder) WithGroup(string) slog.Handler            { return l }

func (l *logRecorder) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "netman: listening" {
		l.once.Do(func() { close(l.listening) })
		return nil
	}
	line := r.Level.String() + " " + r.Message
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "err" {
			line += " err=" + a.Value.String()
		}
		return true
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	return nil
}

func (l *logRecorder) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

// recordLog captures the default slog output until the test ends.
func recordLog(t *testing.T) *logRecorder {
	t.Helper()
	rec := &logRecorder{listening: make(chan struct{})}
	def, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(rec))
	t.Cleanup(func() {
		slog.SetDefault(def)
		// SetDefault sends the log package to rec, and the default handler
		// does not take it back.
		log.SetOutput(out)
		log.SetFlags(flags)
	})
	return rec
}

// TestRunFails checks that run returns 1 when a step before serving fails,
// logs why, and closes the application.
func TestRunFails(t *testing.T) {
	boom, closing := errors.New("boom"), errors.New("cannot close")
	for _, tc := range []struct {
		name  string
		fail  map[string]error
		calls []string
		log   []string
	}{
		{
			name:  "start",
			fail:  map[string]error{"Start": boom},
			calls: []string{"Start", "Close"},
			log:   []string{"ERROR netman: starting the application err=boom"},
		},
		{
			name:  "config",
			fail:  map[string]error{"Config": boom},
			calls: []string{"Start", "Config", "Close"},
			log:   []string{"ERROR netman: configuring the server err=boom"},
		},
		{
			name:  "router",
			fail:  map[string]error{"Router": boom},
			calls: []string{"Start", "Config", "Router", "Close"},
			log:   []string{"ERROR netman: building the router err=boom"},
		},
		{
			name:  "start and close",
			fail:  map[string]error{"Start": boom, "Close": closing},
			calls: []string{"Start", "Close"},
			log: []string{
				"ERROR netman: starting the application err=boom",
				"ERROR netman: closing the application err=cannot close",
			},
		},
		{
			name:  "router and close",
			fail:  map[string]error{"Router": boom, "Close": closing},
			calls: []string{"Start", "Config", "Router", "Close"},
			log: []string{
				"ERROR netman: building the router err=boom",
				"ERROR netman: closing the application err=cannot close",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := recordLog(t)
			f := &fakeApp{fail: tc.fail}
			if code := run(f.app()); code != 1 {
				t.Errorf("run returned %d, want 1", code)
			}
			if got := f.calls(); !slices.Equal(got, tc.calls) {
				t.Errorf("calls: %v, want %v", got, tc.calls)
			}
			if got := rec.all(); !slices.Equal(got, tc.log) {
				t.Errorf("log: %q, want %q", got, tc.log)
			}
		})
	}
}

// TestRunServerStopped checks that run returns 1 when the server cannot
// serve, and closes the application after it.
func TestRunServerStopped(t *testing.T) {
	t.Setenv(ListenerEnv, "")
	t.Setenv(ParentEnv, "")
	for _, tc := range []struct {
		name  string
		close error
		log   []string
	}{
		{"closes", nil, nil},
		{"close fails", errors.New("cannot close"), []string{"ERROR netman: closing the application err=cannot close"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := recordLog(t)
			f := &fakeApp{fail: map[string]error{"Close": tc.close}, cfg: Config{Addr: "127.0.0.1:-1"}}
			if code := run(f.app()); code != 1 {
				t.Errorf("run returned %d, want 1", code)
			}
			if got, want := f.calls(), []string{"Start", "Config", "Router", "Close"}; !slices.Equal(got, want) {
				t.Errorf("calls: %v, want %v", got, want)
			}
			got := rec.all()
			if len(got) == 0 || !strings.HasPrefix(got[0], "ERROR netman: the server stopped err=") {
				t.Fatalf("log: %q, want first the server that stopped", got)
			}
			if !slices.Equal(got[1:], tc.log) {
				t.Errorf("log after the server stopped: %q, want %q", got[1:], tc.log)
			}
		})
	}
}

// register records app as Register does, and forgets it when the test
// ends.
func register(t *testing.T, app App) {
	t.Helper()
	unregister(t)
	Register(app)
}

// unregister forgets what is registered until the test ends.
func unregister(t *testing.T) {
	t.Helper()
	registerMu.Lock()
	saved := registered
	registered = nil
	registerMu.Unlock()
	t.Cleanup(func() {
		registerMu.Lock()
		registered = saved
		registerMu.Unlock()
	})
}

// panics returns what f panics with, or nil.
func panics(f func()) (v any) {
	defer func() { v = recover() }()
	f()
	return nil
}

// TestRegister checks that Register panics, as database/sql.Register does,
// when it is called twice or the App lacks a function.
func TestRegister(t *testing.T) {
	t.Run("twice", func(t *testing.T) {
		register(t, (&fakeApp{}).app())
		if got := panics(func() { Register((&fakeApp{}).app()) }); got != "netman: Register called twice" {
			t.Errorf("second Register: panic %v", got)
		}
	})
	for _, name := range []string{"Start", "Close", "Config", "Router"} {
		t.Run("without "+name, func(t *testing.T) {
			unregister(t)
			app := (&fakeApp{}).app()
			switch name {
			case "Start":
				app.Start = nil
			case "Close":
				app.Close = nil
			case "Config":
				app.Config = nil
			case "Router":
				app.Router = nil
			}
			want := fmt.Sprintf("netman: Register: App.%s is nil", name)
			if got := panics(func() { Register(app) }); got != want {
				t.Errorf("panic %v, want %q", got, want)
			}
			registerMu.Lock()
			defer registerMu.Unlock()
			if registered != nil {
				t.Error("Register recorded an App that lacks a function")
			}
		})
	}
}

// exitCode replaces exit until the test ends: the code that Run exits with
// goes to the channel, and Run returns.
func exitCode(t *testing.T) chan int {
	t.Helper()
	codes := make(chan int, 1)
	saved := exit
	exit = func(code int) { codes <- code }
	t.Cleanup(func() { exit = saved })
	return codes
}

// TestRun checks that Run exits with the status of run for what Register
// recorded, and with 1 when nothing is registered.
func TestRun(t *testing.T) {
	t.Run("registered", func(t *testing.T) {
		rec := recordLog(t)
		codes := exitCode(t)
		f := &fakeApp{fail: map[string]error{"Start": errors.New("boom")}}
		register(t, f.app())
		Run()
		if code := <-codes; code != 1 {
			t.Errorf("exit %d, want 1", code)
		}
		if got, want := f.calls(), []string{"Start", "Close"}; !slices.Equal(got, want) {
			t.Errorf("calls: %v, want %v", got, want)
		}
		if got, want := rec.all(), []string{"ERROR netman: starting the application err=boom"}; !slices.Equal(got, want) {
			t.Errorf("log: %q, want %q", got, want)
		}
	})
	t.Run("nothing registered", func(t *testing.T) {
		rec := recordLog(t)
		codes := exitCode(t)
		unregister(t)
		Run()
		if code := <-codes; code != 1 {
			t.Errorf("exit %d, want 1", code)
		}
		if got, want := rec.all(), []string{"ERROR " + noApp}; !slices.Equal(got, want) {
			t.Errorf("log: %q, want %q", got, want)
		}
	})
}

// TestRunExits checks, in a process of its own, that Run exits with 1 and
// says why when nothing is registered, as a binary built before
// go generate does.
func TestRunExits(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), runEnv+"=1")
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("the process ended with %v, want exit status 1\n%s", err, out)
	}
	if want := "ERROR " + noApp + "\n"; !strings.HasSuffix(string(out), want) {
		t.Errorf("the process printed %q, want a line that ends with %q", out, want)
	}
}

func TestRunCompose(t *testing.T) {
	f := &fakeApp{}
	calls := 0
	f.cfg.Middlewares = []Middleware{func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			next.ServeHTTP(w, r)
		})
	}}
	app := f.app()
	app.Compose = func(api http.Handler) (http.Handler, error) {
		_ = f.call("Compose")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if calls != 1 || w.Header().Get("X-Request-ID") == "" || w.Code != http.StatusNotFound {
			t.Errorf("composed API had %d middleware calls, headers %v and status %d", calls, w.Header(), w.Code)
		}
		return nil, errors.New("composition failed")
	}
	if got := run(app); got != 1 {
		t.Errorf("run exit = %d, want 1", got)
	}
	if got := f.calls(); !slices.Equal(got, []string{"Start", "Config", "Router", "Compose", "Close"}) {
		t.Errorf("calls = %v", got)
	}
}

func TestRunMCPClosesOnCompositionFailure(t *testing.T) {
	rec := recordLog(t)
	codes := exitCode(t)
	api := &fakeApp{}
	register(t, api.app())

	app := &fakeApp{}
	reg := app.app()
	reg.Compose = func(http.Handler) (http.Handler, error) {
		_ = app.call("Compose")
		return nil, errors.New("mcp policies unavailable")
	}
	RegisterMCP(reg)
	t.Cleanup(func() { registeredMCP = nil })

	RunMCP()
	if code := <-codes; code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if got, want := app.calls(), []string{"Start", "Config", "Router", "Compose", "Close"}; !slices.Equal(got, want) {
		t.Errorf("calls: %v, want %v", got, want)
	}
	if got := api.calls(); len(got) != 0 {
		t.Errorf("API graph started: %v", got)
	}
	if got := rec.all(); len(got) != 1 || !strings.Contains(got[0], "mcp policies unavailable") {
		t.Errorf("launch log: %q", got)
	}
}
