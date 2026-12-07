package netman

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestServe checks that the shutdown waits for a request in progress.
func TestServe(t *testing.T) {
	s := stopInFlight(t, Config{})
	select {
	case err := <-s.served:
		t.Fatalf("serve returned with a request in progress: %v", err)
	default:
	}
	close(s.release)
	if got := <-s.got; got != "\"done\"\n" {
		t.Errorf("request in progress: %q", got)
	}
	if err := <-s.served; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// TestShutdownTimeout checks what the shutdown does with a request that
// takes longer than Config.ShutdownTimeout, and that a negative one is no
// limit, as in the other timeouts.
func TestShutdownTimeout(t *testing.T) {
	t.Run("runs out", func(t *testing.T) {
		s := stopInFlight(t, Config{ShutdownTimeout: time.Nanosecond})
		if err := <-s.served; err == nil || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "shutting down") {
			t.Errorf("serve: %v, want the error of a shutdown that ran out of time", err)
		}
		close(s.release)
		<-s.got
	})
	t.Run("negative", func(t *testing.T) {
		s := stopInFlight(t, Config{ShutdownTimeout: -1})
		select {
		case err := <-s.served:
			t.Fatalf("serve returned with a request in progress: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		close(s.release)
		if got := <-s.got; got != "\"done\"\n" {
			t.Errorf("request in progress: %q", got)
		}
		if err := <-s.served; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
}

// inFlight is a server that is shutting down while its handler has a
// request.
type inFlight struct {
	release chan struct{} // closed, lets the handler answer
	got     chan string   // what the client got, or the error of its request
	served  chan error    // what serve returned
}

// stopInFlight serves with cfg, waits until a request is in the handler
// and stops the server. It returns once the shutdown began.
func stopInFlight(t *testing.T, cfg Config) *inFlight {
	t.Helper()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := &watched{Listener: tcp, closed: make(chan struct{})}
	s := &inFlight{release: make(chan struct{}), got: make(chan string, 1), served: make(chan error, 1)}
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-s.release
		_ = WriteJSON(w, 200, "done")
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg.Logger = slog.New(slog.DiscardHandler)
	go func() { s.served <- serve(ctx, cfg.withDefaults(), ln, Handler(cfg, h)) }()
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			s.got <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		s.got <- string(b)
	}()
	select {
	case <-started:
	case got := <-s.got:
		t.Fatalf("the request did not reach the handler: %s", got)
	}
	cancel()
	// The shutdown closes the listener first, and then waits.
	select {
	case <-ln.closed:
	case err := <-s.served:
		select {
		case <-ln.closed: // both were ready: serve closed the listener and returned
			s.served <- err
		default:
			t.Fatalf("serve returned without closing the listener: %v", err)
		}
	}
	return s
}

// TestWithDefaults checks the value that each field of a Config gets.
func TestWithDefaults(t *testing.T) {
	defaults := Config{
		Addr: ":8080", MaxBodyBytes: 1 << 20,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second,
		IdleTimeout: 2 * time.Minute, ShutdownTimeout: 10 * time.Second,
		Logger: slog.Default(),
	}
	with := func(change func(*Config)) Config {
		c := defaults
		change(&c)
		return c
	}
	logger := slog.New(slog.DiscardHandler)
	set := Config{
		Addr: "127.0.0.1:9000", MaxBodyBytes: 64,
		ReadHeaderTimeout: 1, ReadTimeout: 2, WriteTimeout: 3, IdleTimeout: 4, ShutdownTimeout: 5,
		Logger: logger,
	}
	none := Config{MaxBodyBytes: -1, ReadHeaderTimeout: -1, ReadTimeout: -1, WriteTimeout: -1, IdleTimeout: -1, ShutdownTimeout: -1}
	for _, tt := range []struct {
		desc, port string
		in, want   Config
	}{
		{"zero value", "", Config{}, defaults},
		{"$PORT", "9000", Config{}, with(func(c *Config) { c.Addr = ":9000" })},
		{"Addr over $PORT", "9000", Config{Addr: ":7000"}, with(func(c *Config) { c.Addr = ":7000" })},
		{"values that are set", "9000", set, set},
		{"negative values", "", none, with(func(c *Config) {
			c.MaxBodyBytes, c.ReadHeaderTimeout, c.ReadTimeout, c.WriteTimeout, c.IdleTimeout, c.ShutdownTimeout = -1, -1, -1, -1, -1, -1
		})},
	} {
		t.Run(tt.desc, func(t *testing.T) {
			t.Setenv("PORT", tt.port)
			if got := tt.in.withDefaults(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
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

// TestServeAddr checks that Serve, without the socket of netman dev,
// listens on the address of its Config and serves through Handler until
// its context is done.
func TestServeAddr(t *testing.T) {
	t.Setenv(ListenerEnv, "")
	t.Setenv(ParentEnv, "")
	log := make(logLines, 16)
	cfg := Config{Addr: "127.0.0.1:0", Logger: slog.New(slog.NewTextHandler(log, nil))}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { Respond(w, r, 200, "ok") })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, cfg, h) }()
	var url string
	select {
	case line := <-log:
		_, addr, ok := strings.Cut(strings.TrimSpace(line), "addr=")
		if !ok || !strings.Contains(line, "netman: listening") {
			t.Fatalf("the first line of the log does not say where it listens: %s", line)
		}
		url = "http://" + addr + "/"
	case err := <-served:
		t.Fatalf("Serve: %v", err)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "\"ok\"\n" || resp.Header.Get("X-Request-ID") == "" {
		t.Errorf("response: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	if line := <-log; !strings.Contains(line, "msg=request method=GET path=/ status=200") {
		t.Errorf("the log of the request: %s", line)
	}
	cancel()
	if err := <-served; err != nil {
		t.Errorf("Serve: %v", err)
	}
}

// logLines gets each line that a logger writes.
type logLines chan string

func (l logLines) Write(p []byte) (int, error) {
	l <- string(p)
	return len(p), nil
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
