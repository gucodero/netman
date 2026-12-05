package netman

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Config configures the server. Its zero value serves on :8080, or on the
// port in $PORT, with the defaults below.
type Config struct {
	// Addr is the address to listen on: "" is ":$PORT", or ":8080" without
	// $PORT.
	Addr string
	// MaxBodyBytes limits the body of a request: a larger one is a 413.
	// 0 is 1 MiB; a negative value removes the limit.
	MaxBodyBytes int64
	// The timeouts of http.Server; 0 is the default in parentheses.
	ReadHeaderTimeout time.Duration // (5s)
	ReadTimeout       time.Duration // (30s)
	WriteTimeout      time.Duration // (30s)
	IdleTimeout       time.Duration // (2m)
	// ShutdownTimeout is how long Serve waits for the requests in progress
	// once its context is done (10s).
	ShutdownTimeout time.Duration
	// Logger logs each request; nil is slog.Default().
	Logger *slog.Logger
}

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

// Main serves h until the process gets SIGINT or SIGTERM, and returns the
// exit status: the serve function that netman generates returns it from
// main.
func Main(cfg Config, h http.Handler) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := Serve(ctx, cfg, h); err != nil {
		cfg.withDefaults().Logger.Error("netman: the server stopped", "err", err)
		return 1
	}
	return 0
}

// Serve listens on cfg.Addr and serves h, wrapped by Handler, until ctx is
// done; then it stops taking requests and waits up to cfg.ShutdownTimeout for
// those in progress.
func Serve(ctx context.Context, cfg Config, h http.Handler) error {
	cfg = cfg.withDefaults()
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	return serve(ctx, cfg, ln, h)
}

func serve(ctx context.Context, cfg Config, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           Handler(cfg, h),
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
	shutdown, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("netman: shutting down: %w", err)
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
