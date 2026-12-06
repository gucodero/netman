//go:build unix

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// signalsEnv makes the test binary play the process of TestSecondSignal
// instead of running the tests.
const signalsEnv = "NETMAN_TEST_SIGNALS"

func TestMain(m *testing.M) {
	if os.Getenv(signalsEnv) != "" {
		// A command that takes its time to stop after the first signal.
		ctx, stop := signalContext()
		defer stop()
		fmt.Println("ready")
		<-ctx.Done()
		fmt.Println("stopping")
		time.Sleep(time.Minute)
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// TestSecondSignal checks that the first SIGINT is for the command to stop
// in order, and that a second one ends the process.
func TestSecondSignal(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), signalsEnv+"=1")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	lines := bufio.NewScanner(stdout)
	expect := func(want string) {
		t.Helper()
		if !lines.Scan() || lines.Text() != want {
			_ = cmd.Process.Kill()
			t.Fatalf("the command printed %q, want %q", lines.Text(), want)
		}
	}
	expect("ready")
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	expect("stopping")
	go func() { exited <- cmd.Wait() }()
	// The handler goes away just after the context is done: the signal is
	// sent until it finds the process without it.
	deadline := time.After(30 * time.Second)
	for {
		_ = cmd.Process.Signal(syscall.SIGINT)
		select {
		case <-exited:
			ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
			if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
				t.Errorf("the command ended with %v, want the signal", cmd.ProcessState)
			}
			return
		case <-deadline:
			_ = cmd.Process.Kill()
			t.Fatal("a second SIGINT did not end the command")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
