package admin

import (
	"context"

	stamp "github.com/gucodero/netman/gen/testdata/names/mw"
)

// Header is the header of the middleware of Get.
const Header = stamp.Header

type UsersController struct{}

// Get names its middleware as this file imports it: stamp, not mw.
//
//netman:get /admin/users
//netman:use stamp.Stamp
func (c *UsersController) Get(ctx context.Context, in struct{}) (string, error) {
	return "admin", nil
}
