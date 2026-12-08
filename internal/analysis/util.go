package analysis

import (
	"go/token"
	"go/types"
	"os/exec"
	"strconv"
	"strings"
	"unicode"
)

// What netman copies from the other two generators, which do not export
// it. A fix in one of them goes in the others too:
//   - parsePos is ParsePos of newman v0.6.0 (internal/analysis/loaderrors.go),
//     with its cases in TestParsePos. tagman v0.2.0 has an older one, which
//     loses the name of a file that comes alone or, with the colon of a
//     Windows volume, without a column.
//   - TagsFlag is goflagsTags of tagman and newman, with the -tags flag
//     already written.
//   - CompileErrors, in analysis.go, is collectLoadErrors of tagman v0.2.0
//     (internal/analysis/util.go).

// parsePos parses a position file:line:col or file:line, or a file alone:
// only the numbers at the end are a line and a column, so that the colon of
// C:\app\main.go stays in the name.
func parsePos(s string) token.Position {
	var pos token.Position
	if s == "" || s == "-" {
		return pos
	}
	parts := strings.Split(s, ":")
	nums := 0
	for i := len(parts) - 1; i > 0 && nums < 2; i-- {
		if _, err := strconv.Atoi(parts[i]); err != nil {
			break
		}
		nums++
	}
	pos.Filename = strings.Join(parts[:len(parts)-nums], ":")
	if nums >= 1 {
		pos.Line, _ = strconv.Atoi(parts[len(parts)-nums])
	}
	if nums == 2 {
		pos.Column, _ = strconv.Atoi(parts[len(parts)-1])
	}
	return pos
}

// TagsFlag returns the -tags flag for the go command: tags, plus those of
// GOFLAGS, which an explicit -tags would otherwise replace.
func TagsFlag(dir string, tags []string) string {
	all := append([]string(nil), tags...)
	cmd := exec.Command("go", "env", "GOFLAGS")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		for _, f := range strings.Fields(string(out)) {
			value, ok := strings.CutPrefix(strings.TrimLeft(f, "-"), "tags=")
			if !ok {
				continue
			}
			for t := range strings.SplitSeq(value, ",") {
				if t = strings.TrimSpace(t); t != "" {
					all = append(all, t)
				}
			}
		}
	}
	return "-tags=" + strings.Join(all, ",")
}

// runtimePath is the import path of the runtime of netman, where the types
// that an application names are: netman.Config.
const runtimePath = "github.com/gucodero/netman"

// isNamed reports whether t is the type name of the package with the
// import path pkg, as context.Context is Context of context. It is the one
// way to recognize a type that netman knows by name, and it sees through
// aliases, as the compiler does and as types.Identical does for error.
func isNamed(t types.Type, pkg, name string) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Name() == name && obj.Pkg() != nil && obj.Pkg().Path() == pkg
}

// isError reports whether t is error.
func isError(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// ValidJSONName reports whether a name of a json tag is one that encoding/json
// uses; with any other, the field keeps its name.
func ValidJSONName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c) && !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			return false
		}
	}
	return true
}
