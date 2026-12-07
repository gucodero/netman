// Command servelib is an application of netman v0.4 with the output package
// in a library: NewmanScope and the routes are in srv.
package main

import (
	"os"

	"github.com/gucodero/netman/gen/testdata/servelib/srv"
)

func main() { os.Exit(srv.Serve()) }
