// Command mcp serves the application's MCP operations.
//
//go:generate go run github.com/gucodero/netman/cmd/netman mcp generate .
package main

import "github.com/gucodero/netman"

func main() { netman.RunMCP() }
