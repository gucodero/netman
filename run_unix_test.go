//go:build unix

package netman

import (
	"errors"
	"net/http"
	"slices"
	"syscall"
	"testing"
	"time"
)

// TestRunSignal checks that run, once it serves, shuts down on SIGINT,
// closes the application and returns 0, or 1 if closing fails.
func TestRunSignal(t *testing.T) {
	t.Setenv(ListenerEnv, "")
	t.Setenv(ParentEnv, "")
	for _, tc := range []struct {
		name  string
		mcp   bool
		close error
		code  int
		log   []string
	}{
		{"closes", false, nil, 0, nil},
		{"mcp closes", true, nil, 0, nil},
		{"close fails", false, errors.New("cannot close"), 1, []string{"ERROR netman: closing the application err=cannot close"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := recordLog(t)
			f := &fakeApp{fail: map[string]error{"Close": tc.close}, cfg: Config{Addr: "127.0.0.1:0"}}
			app := f.app()
			var codes chan int
			if tc.mcp {
				app.Compose = func(h http.Handler) (http.Handler, error) { return h, f.call("Compose") }
				RegisterMCP(app)
				t.Cleanup(func() { registeredMCP = nil })
				codes = exitCode(t)
				go RunMCP()
			} else {
				codes = make(chan int, 1)
				go func() { codes <- run(app) }()
			}
			select {
			case <-rec.listening:
			case code := <-codes:
				t.Fatalf("run returned %d before serving; log: %q", code, rec.all())
			case <-time.After(10 * time.Second):
				t.Fatal("the server does not listen")
			}
			// The signal handler is installed before the server listens.
			if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			select {
			case code := <-codes:
				if code != tc.code {
					t.Errorf("run returned %d, want %d", code, tc.code)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("run did not return after SIGINT")
			}
			want := []string{"Start", "Config", "Router"}
			if tc.mcp {
				want = append(want, "Compose")
			}
			want = append(want, "Close")
			if got := f.calls(); !slices.Equal(got, want) {
				t.Errorf("calls: %v, want %v", got, want)
			}
			if got := rec.all(); !slices.Equal(got, tc.log) {
				t.Errorf("log: %q, want %q", got, tc.log)
			}
		})
	}
}
