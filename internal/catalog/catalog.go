// Package catalog holds the portable index shared by the CLI and its consumers.
package catalog

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Piece struct {
	Kind    string     `json:"kind"`
	ID      string     `json:"id"`
	Feature string     `json:"feature,omitempty"`
	Doc     string     `json:"doc"`
	At      string     `json:"at"`
	Method  string     `json:"method,omitempty"`
	Pattern string     `json:"pattern,omitempty"`
	URI     string     `json:"uri,omitempty"`
	MCPName string     `json:"mcpName,omitempty"`
	Uses    []Relation `json:"uses"`
	UsedBy  []Relation `json:"usedBy"`
}

// Relation describes one observation. In UsedBy, ID changes to the source
// of the original edge; the evidence and its location are unchanged.
type Relation struct {
	ID       string `json:"id"`
	Evidence string `json:"evidence"`
	At       string `json:"at,omitempty"`
}

type Catalog []Piece

func (c Catalog) JSONL() ([]byte, error) {
	b := bytes.NewBuffer([]byte{})
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	for _, p := range c {
		if err := enc.Encode(p); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

// Load reads the JSONL catalog one record at a time, including records whose
// documentation exceeds the default capacity of bufio.Scanner.
func Load(r io.Reader) (Catalog, error) {
	var c Catalog
	reader := bufio.NewReader(r)
	for line := 1; ; line++ {
		data, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		if len(data) > 0 {
			var p Piece
			if err := json.Unmarshal(data, &p); err != nil {
				return nil, fmt.Errorf("catalog line %d: %w", line, err)
			}
			if p.ID == "" || p.Kind == "" {
				return nil, fmt.Errorf("catalog line %d: missing id or kind", line)
			}
			c = append(c, p)
		}
		if err == io.EOF {
			return c, nil
		}
	}
}

func (c Catalog) Markdown() []byte {
	var b strings.Builder
	b.WriteString("# Catalog\n")
	for _, p := range c {
		fmt.Fprintf(&b, "\n## %s\n\n- Kind: %s\n- At: %s\n", code(p.ID), code(p.Kind), code(p.At))
		if p.Feature != "" {
			fmt.Fprintf(&b, "- Feature: %s\n", code(p.Feature))
		}
		if p.Method != "" {
			fmt.Fprintf(&b, "- Route: %s\n", code(p.Method+" "+p.Pattern))
		}
		if p.MCPName != "" {
			fmt.Fprintf(&b, "- MCP name: %s\n", code(p.MCPName))
		}
		if p.URI != "" {
			fmt.Fprintf(&b, "- URI: %s\n", code(p.URI))
		}
		if p.Doc != "" {
			fmt.Fprintf(&b, "\n%s\n", paragraph(p.Doc))
		}
		writeRelations(&b, "Uses", p.Uses)
		writeRelations(&b, "Used by", p.UsedBy)
	}
	return []byte(b.String())
}

func writeRelations(b *strings.Builder, label string, relations []Relation) {
	if len(relations) == 0 {
		return
	}
	fmt.Fprintf(b, "\n**%s**\n\n", label)
	for _, r := range relations {
		fmt.Fprintf(b, "- %s (%s)", code(r.ID), code(r.Evidence))
		if r.At != "" {
			fmt.Fprintf(b, " at %s", code(r.At))
		}
		b.WriteByte('\n')
	}
}

func code(text string) string {
	fence := strings.Repeat("`", longestRun(text, '`')+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") ||
		strings.HasPrefix(text, " ") && strings.HasSuffix(text, " ") {
		text = " " + text + " "
	}
	return fence + text + fence
}

func paragraph(text string) string {
	var b strings.Builder
	for i, r := range strings.Join(strings.Fields(text), " ") {
		if strings.ContainsRune("\\`*_[]<>|~&", r) || i == 0 && strings.ContainsRune("#+-", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	// An initial number followed by a period or parenthesis can open a list.
	return orderedList.ReplaceAllString(b.String(), `${1}\${2} `)
}

var orderedList = regexp.MustCompile(`^([0-9]{1,9})([.)]) `)

func longestRun(text string, char rune) int {
	longest, run := 0, 0
	for _, r := range text {
		if r == char {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// New orders the pieces and observations and derives UsedBy from Uses.
func New(pieces map[string]*Piece) Catalog {
	c := make(Catalog, 0, len(pieces))
	for _, p := range pieces {
		sortRelations(p.Uses)
		p.Uses = slices.CompactFunc(p.Uses, func(a, b Relation) bool {
			return a.ID == b.ID && a.Evidence == b.Evidence
		})
		p.UsedBy = []Relation{}
	}
	for _, p := range pieces {
		for _, use := range p.Uses {
			target := pieces[use.ID]
			target.UsedBy = append(target.UsedBy, Relation{ID: p.ID, Evidence: use.Evidence, At: use.At})
		}
	}
	for _, p := range pieces {
		sortRelations(p.UsedBy)
		c = append(c, *p)
	}
	slices.SortFunc(c, func(a, b Piece) int { return strings.Compare(a.ID, b.ID) })
	return c
}

func sortRelations(relations []Relation) {
	slices.SortFunc(relations, func(a, b Relation) int {
		if n := strings.Compare(a.ID, b.ID); n != 0 {
			return n
		}
		if n := strings.Compare(a.Evidence, b.Evidence); n != 0 {
			return n
		}
		return CompareLocations(a.At, b.At)
	})
}

// CompareLocations orders source locations by file and numeric line. Missing
// positions follow source locations so a located observation wins.
func CompareLocations(a, b string) int {
	if a == "" || b == "" {
		return cmp.Compare(len(b), len(a))
	}
	ai, bi := strings.LastIndexByte(a, ':'), strings.LastIndexByte(b, ':')
	if ai < 0 || bi < 0 {
		return strings.Compare(a, b)
	}
	if n := strings.Compare(a[:ai], b[:bi]); n != 0 {
		return n
	}
	al, _ := strconv.Atoi(a[ai+1:])
	bl, _ := strconv.Atoi(b[bi+1:])
	return cmp.Compare(al, bl)
}
