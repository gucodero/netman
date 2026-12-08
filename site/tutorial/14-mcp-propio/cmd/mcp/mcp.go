//netman:mcp /mcp
package main

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)

func NetmanConfig() netman.Config {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	return netman.Config{Addr: "127.0.0.1:" + port}
}

func NetmanMCP(cfg *mcp.Config) error {
	cfg.Authenticate = func(r *http.Request) (mcp.Principal, string, error) {
		if r.Header.Get("Authorization") != "Bearer tutorial-demo" {
			return mcp.Principal{}, "", errors.New("invalid demo token")
		}
		return mcp.Principal{Actor: "tutorial"}, "", nil
	}
	cfg.Authorize = func(_ context.Context, p mcp.Principal, op mcp.Operation) bool {
		return p.Actor == "tutorial" && op.Name == "tasks_list"
	}
	return nil
}
