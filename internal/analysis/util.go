package analysis

import (
	"go/token"
	"os/exec"
	"strconv"
	"strings"
)

// parsePos parses a position file:line:col or file:line.
func parsePos(s string) token.Position {
	var pos token.Position
	parts := strings.Split(s, ":")
	if len(parts) >= 3 {
		pos.Column, _ = strconv.Atoi(parts[len(parts)-1])
		pos.Line, _ = strconv.Atoi(parts[len(parts)-2])
		pos.Filename = strings.Join(parts[:len(parts)-2], ":")
	} else if len(parts) == 2 {
		pos.Line, _ = strconv.Atoi(parts[1])
		pos.Filename = parts[0]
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
