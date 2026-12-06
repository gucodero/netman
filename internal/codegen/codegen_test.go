package codegen

import (
	"strings"
	"testing"
)

// TestFormattedError checks that when a generated file cannot be formatted,
// which is a bug in a template, the error shows the source around the
// position: the file is not written, so nothing else has it.
func TestFormattedError(t *testing.T) {
	var src strings.Builder
	src.WriteString("package main\n\n")
	for range 10 {
		src.WriteString("func ok() {}\n")
	}
	src.WriteString("func broken() {\n\tx := netman.(\n}\n") // line 14 has the error
	for range 10 {
		src.WriteString("func ok() {}\n")
	}
	out, err := formatted("netman_gen.go", []byte(src.String()))
	if err == nil || out != nil {
		t.Fatalf("want an error and no source, got %q, %v", out, err)
	}
	msg := err.Error()
	for _, want := range []string{
		"netman: formatting the generated netman_gen.go: 15:1: ",
		"\n\t    10\tfunc ok() {}\n",
		"\n\t    13\tfunc broken() {\n\t    14\t\tx := netman.(\n\t>   15\t}\n",
		"\n\t    20\tfunc ok() {}\n",
		"please report it at https://github.com/gucodero/netman/issues",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error has no %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "\t     9\t") || strings.Contains(msg, "\t    21\t") {
		t.Errorf("the error has more than the lines around the position:\n%s", msg)
	}
}

// TestFormatted checks that a source without errors comes back formatted.
func TestFormatted(t *testing.T) {
	out, err := formatted("netman_gen.go", []byte("package main\nfunc  a( ){}\n"))
	if err != nil || string(out) != "package main\n\nfunc a() {}\n" {
		t.Errorf("%q, %v", out, err)
	}
}
