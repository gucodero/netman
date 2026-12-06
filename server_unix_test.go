//go:build unix

package netman

import (
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestListenInherited checks that Serve takes the socket of netman dev.
func TestListenInherited(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// listen closes the descriptor of the variable, so it gets one of its
	// own: that of f is closed by f alone.
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(ListenerEnv, strconv.Itoa(fd))
	got, err := listen(":0") // the address is ignored
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	if got.Addr().String() != ln.Addr().String() {
		t.Errorf("listening on %s, want %s", got.Addr(), ln.Addr())
	}
	if _, ok := os.LookupEnv(ListenerEnv); ok {
		t.Error("the variable is still set")
	}
	t.Setenv(ListenerEnv, "x")
	if _, err := listen(":0"); err == nil || !strings.Contains(err.Error(), "not a file descriptor") {
		t.Errorf("bad variable: %v", err)
	}
}
