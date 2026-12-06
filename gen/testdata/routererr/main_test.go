package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/netman"
)

// TestMain runs main, which does not return, in the subprocess that
// TestRouterError starts: netman.Run exits the process.
func TestMain(m *testing.M) {
	if os.Getenv("FIXTURE_RUN_MAIN") == "1" {
		main()
	}
	os.Exit(m.Run())
}

func TestRouterError(t *testing.T) {
	if _, err := netmanRouter(); err == nil || !strings.Contains(err.Error(), "middleware BrokenMiddleware: ") || !strings.Contains(err.Error(), "no config") {
		t.Errorf("netmanRouter: %v", err)
	}
	// main, in the test binary as a subprocess, exits with 1 and logs why.
	// A main that starts serves until it is killed: the deadline fails it.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "FIXTURE_RUN_MAIN=1", "PORT=0")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("main did not exit: %v\n%s", err, out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "netman: building the router") || !strings.Contains(string(out), "no config") {
		t.Errorf("main: %v\n%s", err, out)
	}
	w := httptest.NewRecorder()
	netman.Handler(netman.Config{}, netmanHandler()).ServeHTTP(w, httptest.NewRequest("GET", "/a", nil))
	if w.Code != 500 {
		t.Errorf("netmanHandler: %d %s", w.Code, w.Body)
	}
	defer func() {
		if v := recover(); v == nil || !strings.Contains(v.(string), "no config") {
			t.Errorf("newNetmanClient: %v", v)
		}
	}()
	newNetmanClient()
}
