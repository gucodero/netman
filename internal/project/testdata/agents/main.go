// Command agents is the application around the examples of AGENTS.md: see
// TestAgentsExamples.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { netman.Run() }
