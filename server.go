package netman

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// Config configures the server. Its zero value serves on :8080, or on the
// port in $PORT, with the defaults below. In its limit and its timeouts, 0
// is the default and a negative value is none.
type Config struct {
	// Addr is the address to listen on: "" is ":$PORT", or ":8080" without
	// $PORT.
	Addr string
	// MaxBodyBytes limits the body of a request: a larger one is a 413.
	// 0 is 1 MiB; a negative value removes the limit.
	MaxBodyBytes int64
	// The timeouts of http.Server; 0 is the default in parentheses, and a
	// negative value removes the timeout.
	ReadHeaderTimeout time.Duration // (5s)
	ReadTimeout       time.Duration // (30s)
	WriteTimeout      time.Duration // (30s)
	IdleTimeout       time.Duration // (2m)
	// ShutdownTimeout is how long Serve waits for the requests in progress
	// once its context is done; when it runs out, Serve returns an error.
	// 0 is 10s; a negative value waits for them without a limit.
	ShutdownTimeout time.Duration
	// Logger logs each request; nil is slog.Default().
	Logger *slog.Logger
	// Middlewares wrap every route, the first outermost, inside the request
	// ID, the log and the recovery from panics of Handler.
	Middlewares []Middleware
}

// withDefaults returns c with the default in place of each zero value. A
// negative value stays: who reads the field takes it for no limit.
func (c Config) withDefaults() Config {
	if c.Addr == "" {
		c.Addr = ":8080"
		if port := os.Getenv("PORT"); port != "" {
			c.Addr = ":" + port
		}
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&c.ReadHeaderTimeout, 5*time.Second)
	def(&c.ReadTimeout, 30*time.Second)
	def(&c.WriteTimeout, 30*time.Second)
	def(&c.IdleTimeout, 2*time.Minute)
	def(&c.ShutdownTimeout, 10*time.Second)
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = 1 << 20
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	return c
}

// serveApplication serves h until the process gets SIGINT or SIGTERM, and returns the
// exit status: 0, or 1 if the server stops with an error, which it logs.
func serveApplication(cfg Config, h http.Handler) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serveHandler(ctx, cfg, h); err != nil {
		cfg.withDefaults().Logger.Error("netman: the server stopped", "err", err)
		return 1
	}
	return 0
}

// ListenerEnv names the variable with which netman dev passes its socket to
// the process it starts: the number of an open file descriptor. Serve takes
// requests on it instead of listening on cfg.Addr, so that they wait while
// the process restarts. The first call to Serve takes the socket, closes
// that descriptor and unsets the variable, so that the processes that the
// application starts do not see it: a later call listens on its cfg.Addr.
const ListenerEnv = "NETMAN_LISTENER_FD"

// Serve listens on cfg.Addr, or on the socket of netman dev (see
// ListenerEnv), and serves h, wrapped by Handler, until ctx is done; then it
// stops taking requests and waits up to cfg.ShutdownTimeout for those in
// progress: it returns an error if they are not done by then.
func Serve(ctx context.Context, cfg Config, h http.Handler) error {
	return serveHandler(ctx, cfg, Handler(cfg, h))
}

func serveHandler(ctx context.Context, cfg Config, h http.Handler) error {
	cfg = cfg.withDefaults()
	ctx, stop, err := withParent(ctx, cfg.Logger)
	if err != nil {
		return err
	}
	defer stop()
	ln, err := listen(cfg.Addr)
	if err != nil {
		return err
	}
	return serve(ctx, cfg, ln, h)
}

func listen(addr string) (net.Listener, error) {
	fd := os.Getenv(ListenerEnv)
	if fd == "" {
		return net.Listen("tcp", addr)
	}
	n, err := strconv.Atoi(fd)
	if err != nil || n < 3 {
		return nil, fmt.Errorf("netman: %s=%q is not a file descriptor", ListenerEnv, fd)
	}
	_ = os.Unsetenv(ListenerEnv) // not for the processes it starts
	f := os.NewFile(uintptr(n), "netman-listener")
	defer f.Close() // FileListener has its own copy
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, fmt.Errorf("netman: the socket of %s: %w", ListenerEnv, err)
	}
	return ln, nil
}

// ParentEnv names the variable with which netman dev passes the read end of
// a pipe that it holds open and never writes to: the number of an open file
// descriptor. The pipe is closed when netman dev exits, also when it is
// killed and cannot stop the process it started: Serve then stops, as if
// its context were done, instead of serving on the socket forever.
const ParentEnv = "NETMAN_PARENT_FD"

// withParent returns a context that is also done when the pipe of ParentEnv
// is closed.
func withParent(ctx context.Context, log *slog.Logger) (context.Context, context.CancelFunc, error) {
	fd := os.Getenv(ParentEnv)
	if fd == "" {
		return ctx, func() {}, nil
	}
	n, err := strconv.Atoi(fd)
	if err != nil || n < 3 {
		return nil, nil, fmt.Errorf("netman: %s=%q is not a file descriptor", ParentEnv, fd)
	}
	_ = os.Unsetenv(ParentEnv) // not for the processes it starts
	ctx, stop := watchParent(ctx, os.NewFile(uintptr(n), "netman-parent"), log)
	return ctx, stop, nil
}

// watchParent returns a context that is also done when pipe, which nobody
// writes to, is closed at its other end. It closes pipe.
func watchParent(ctx context.Context, pipe *os.File, log *slog.Logger) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		defer pipe.Close()
		if _, err := pipe.Read(make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
			log.Warn("netman: cannot tell when netman dev exits", "err", err)
			return
		}
		log.Warn("netman: netman dev exited; stopping")
		cancel()
	}()
	return ctx, cancel
}

// serve serves h on ln until ctx is done. cfg has its defaults already:
// see withDefaults.
func serve(ctx context.Context, cfg Config, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(cfg.Logger.Handler(), slog.LevelWarn),
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	cfg.Logger.Info("netman: listening", "addr", ln.Addr().String())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown := context.Background()
	if cfg.ShutdownTimeout >= 0 {
		var cancel context.CancelFunc
		shutdown, cancel = context.WithTimeout(shutdown, cfg.ShutdownTimeout)
		defer cancel()
	}
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("netman: shutting down: %w", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
