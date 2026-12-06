package netman

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestServe checks that the shutdown waits for a request in progress.
func TestServe(t *testing.T) {
	got, err := stopWithRequest(t, Config{})
	if got != "\"done\"\n" {
		t.Errorf("request in progress: %q", got)
	}
	if err != nil {
		t.Errorf("serve: %v", err)
	}
}

// stopWithRequest serves with cfg, stops the server while a handler has a
// request, and returns what the client got and what serve returned.
func stopWithRequest(t *testing.T, cfg Config) (string, error) {
	t.Helper()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := &watched{Listener: tcp, closed: make(chan struct{})}
	started, release := make(chan struct{}), make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release // a request in progress during the shutdown
		_ = WriteJSON(w, 200, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg.Logger = slog.New(slog.DiscardHandler)
	served := make(chan error, 1)
	go func() { served <- serve(ctx, cfg.withDefaults(), ln, h) }()
	got := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			got <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	select {
	case <-started:
	case b := <-got:
		t.Fatalf("the request did not reach the handler: %s", b)
	}
	cancel()
	// The shutdown closes the listener first, and then waits.
	select {
	case <-ln.closed:
	case err := <-served:
		t.Fatalf("serve returned without closing the listener: %v", err)
	}
	select {
	case err := <-served:
		t.Errorf("serve returned with a request in progress: %v", err)
		served <- err
	default:
	}
	close(release)
	return <-got, <-served
}

// watched is a listener that tells when it is closed.
type watched struct {
	net.Listener
	once   sync.Once
	closed chan struct{}
}

func (l *watched) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

// TestWatchParent checks that the context of Serve is done when netman dev,
// which holds the other end of the pipe of ParentEnv, exits.
func TestWatchParent(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ctx, stop := watchParent(context.Background(), r, slog.New(slog.DiscardHandler))
	defer stop()
	select {
	case <-ctx.Done():
		t.Fatal("done while netman dev runs")
	case <-time.After(50 * time.Millisecond):
	}
	w.Close() // as the kernel does when netman dev exits
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("not done after netman dev exited")
	}

	if ctx, stop, err := withParent(context.Background(), nil); err != nil || ctx != context.Background() {
		t.Errorf("without the variable: %v, %v", ctx, err)
	} else {
		stop()
	}
	t.Setenv(ParentEnv, "x")
	bad, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = Serve(bad, Config{Addr: "127.0.0.1:0"}, http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "not a file descriptor") {
		t.Errorf("bad variable: %v", err)
	}
}
