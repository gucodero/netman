// Command agents is the application around the examples of AGENTS.md: see
// TestAgentsExamples.
package main

import (
	"context"
	"net/http"
	"os"
)

func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { os.Exit(serve()) }
