package entry

import (
	"go/parser"
	"go/token"
	"testing"
)

// TestCallsRun checks how Select recognizes the call of netman.Run: by
// the name with which the file imports the runtime, which a blank or dot
// import does not give, and not on a local, or another import, with that
// name.
func TestCallsRun(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      bool
	}{
		{"import", `import "github.com/gucodero/netman"; func main() { netman.Run() }`, true},
		{"reference", `import "github.com/gucodero/netman"; var run = netman.Run`, false},
		{"parenthesized call", `import "github.com/gucodero/netman"; func main() { (netman.Run)() }`, true},
		{"alias", `import nm "github.com/gucodero/netman"; func main() { nm.Run() }`, true},
		{"name of the package with an alias", `import nm "github.com/gucodero/netman"; func main() { netman.Run() }`, false},
		{"blank import", `import _ "github.com/gucodero/netman"; func main() { netman.Run() }`, false},
		{"dot import", `import . "github.com/gucodero/netman"; func main() { Run() }`, false},
		{"local", `import "github.com/gucodero/netman"; func main() { netman := x; netman.Run() }`, false},
		{"another package named netman", `import "example.com/other/netman"; func main() { netman.Run() }`, false},
		{"without the import", `func main() { netman.Run() }`, false},
		{"another function", `import "github.com/gucodero/netman"; func main() { netman.Register(nil) }`, false},
		{"in a function literal", `import "github.com/gucodero/netman"; func main() { func() { netman.Run() }() }`, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "main.go", "package main; "+c.src, parser.AllErrors)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := CallsRun(file); got != c.want {
			t.Errorf("%s: CallsRun = %t, want %t", c.name, got, c.want)
		}
	}
}
