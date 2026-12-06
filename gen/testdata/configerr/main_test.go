package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestMain runs main, which does not return, in the subprocess that
// TestConfigError starts: netman.Run exits the process.
func TestMain(m *testing.M) {
	if os.Getenv("FIXTURE_RUN_MAIN") == "1" {
		main()
	}
	os.Exit(m.Run())
}

// TestConfigError runs main in the test binary, as a subprocess: it exits
// with 1 and logs the error of NetmanConfig.
func TestConfigError(t *testing.T) {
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
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "netman: configuring the server") || !strings.Contains(string(out), "no port") {
		t.Errorf("main: %v\n%s", err, out)
	}
	defer func() {
		if v := recover(); v == nil || !strings.Contains(v.(string), "configuring the server: no port") {
			t.Errorf("newNetmanClient: %v", v)
		}
	}()
	newNetmanClient()
}
