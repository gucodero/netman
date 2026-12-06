// Command servelib is an application of netman v0.4 with the output package
// in a library: NewmanScope and the routes are in srv, whose Serve calls
// serve. netman generates serve there, without the init that registers the
// application, which goes only in a package main.
package main

import (
	"os"

	"github.com/gucodero/netman/gen/testdata/servelib/srv"
)

func main() { os.Exit(srv.Serve()) }
