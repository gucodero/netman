//go:build unix

package dev

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/gucodero/netman"
)

// roleEnv makes the test binary play a process of TestKilled instead of
// running the tests.
const roleEnv = "NETMAN_DEV_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(roleEnv) {
	case "app":
		// An application of netman, as serve() runs it.
		os.Exit(netman.Main(netman.Config{Logger: slog.New(slog.DiscardHandler)}, http.NotFoundHandler()))
	case "dev":
		os.Exit(startAndWait())
	}
	os.Exit(m.Run())
}

// startAndWait is netman dev once it has started the application, which is
// this binary too: it prints the process and the address of the
// application and waits for the test to kill it.
func startAndWait() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	socket, err := ln.(*net.TCPListener).File()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	os.Setenv(roleEnv, "app")
	// Without Stdout and Stderr the application writes to the null
	// device, as it writes to the terminal under netman dev: no pipe to
	// this process ends it when it logs.
	d := &runner{o: Options{Log: io.Discard}, dir: ".", socket: socket}
	if err := d.start(os.Args[0]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("%d %s\n", d.app.Process.Pid, ln.Addr())
	time.Sleep(time.Minute)
	d.stop() // the test is gone
	return 1
}

// TestKilled checks that the application stops when netman dev is killed,
// which cannot stop it: it would keep serving on the socket.
func TestKilled(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), roleEnv+"=dev")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	defer func() {
		if !killed {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	var pid int
	var addr string
	if _, err := fmt.Fscan(bufio.NewReader(stdout), &pid, &addr); err != nil || pid <= 0 {
		t.Fatalf("the application did not start: %v", err)
	}
	running := func() bool { return syscall.Kill(pid, 0) == nil }
	defer func() {
		if running() {
			_ = syscall.Kill(pid, syscall.SIGKILL) // not after the test
		}
	}()
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("the application does not serve: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("the application answered %d, want 404", resp.StatusCode)
	}

	killed = true
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	// The socket tells, not the process: where nobody reaps an orphan (a
	// container without an init) the application stays as a zombie, which
	// kill(pid, 0) finds, and only the application holds the socket now.
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		resp, err := client.Get("http://" + addr + "/")
		if err != nil {
			break
		}
		resp.Body.Close()
		if time.Now().After(deadline) {
			t.Fatal("the application outlived netman dev: the socket still takes requests")
		}
	}
}
