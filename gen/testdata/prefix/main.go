package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

// OrgsController has a prefix with a wildcard, which its routes read.
//
//netman:prefix /orgs/{org}
type OrgsController struct{}

type OrgIn struct {
	Org string `path:"org"`
}

//netman:get /
func (c *OrgsController) Get(ctx context.Context, in OrgIn) (string, error) { return "", nil }

// Members does not read {org}.
//
//netman:get /members
func (c *OrgsController) Members(ctx context.Context, in struct{}) (string, error) { return "", nil }

// TwiceController has two prefixes.
//
//netman:prefix /a
//netman:prefix /b
type TwiceController struct{}

//netman:get /x
func (c *TwiceController) X(ctx context.Context, in struct{}) (string, error) { return "", nil }

// SlashController has a prefix that ends with /.
//
//netman:prefix /s/
type SlashController struct{}

//netman:get /y
func (c *SlashController) Y(ctx context.Context, in struct{}) (string, error) { return "", nil }
