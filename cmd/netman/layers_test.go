package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/testmod"
)

func TestLayerWarnings(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the generators several times")
	}
	dir := t.TempDir()
	fixture := repo(t, "gen", "testdata", "layers")
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	testmod.Prepare(t, dir)

	// The partial pattern omits the usecase package. The normal generation
	// still warns, and both check formats accept its up-to-date files.
	patterns := []string{"./cmd/server", "./internal/orders/api", "./internal/orders/domain"}
	run := func(flags ...string) (string, string) {
		t.Helper()
		code, stdout, stderr := netman(dir, append(flags, patterns...)...)
		if code != 0 {
			t.Fatalf("exit %d: %s%s", code, stdout, stderr)
		}
		return stdout, stderr
	}
	for _, flags := range [][]string{nil, {"-check"}} {
		_, stderr := run(flags...)
		if strings.Count(stderr, "(NT401)") != 3 || strings.Count(stderr, "(NT402)") != 2 {
			t.Fatalf("unexpected text diagnostics: %s", stderr)
		}
	}
	for _, flags := range [][]string{{"-json"}, {"-check", "-json"}} {
		stdout, stderr := run(flags...)
		var out jsonOutcome
		if err := json.Unmarshal([]byte(stdout), &out); err != nil || !out.OK || stderr != "" || len(out.Diagnostics) != 5 {
			t.Fatalf("unexpected JSON outcome: %v\n%s%s", err, stdout, stderr)
		}
		for _, d := range out.Diagnostics {
			if d.Severity != "warning" || d.Code != "NT401" && d.Code != "NT402" {
				t.Errorf("unexpected diagnostic: %+v", d)
			}
		}
	}

	_, stderr := run("-check", "-tags", "layers_fixture")
	if !strings.Contains(stderr, "layer domain cannot import net/http/httptest (NT401)") {
		t.Errorf("missing warning for the file enabled by -tags: %s", stderr)
	}

	// A test-only usecase file cannot activate the pass.
	usecase := filepath.Join(dir, "internal", "orders", "usecase")
	if err := os.Rename(filepath.Join(usecase, "run.go"), filepath.Join(usecase, "run_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, stderr := run("-check"); strings.Contains(stderr, "(NT40") {
		t.Errorf("warnings without a usecase package: %s", stderr)
	}
}
