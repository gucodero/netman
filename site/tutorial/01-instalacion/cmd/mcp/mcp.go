//netman:mcp /mcp
package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/gucodero/netman/mcp"
)

func NetmanMCP(c *mcp.Config) error {
	c.Authenticate = func(*http.Request) (mcp.Principal, string, error) {
		return mcp.Principal{}, "", errors.New("authentication is not configured")
	}
	c.Authorize = func(context.Context, mcp.Principal, mcp.Operation) bool { return false }
	return errors.New("configure MCP Authenticate and Authorize before serving")
}
