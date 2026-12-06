// Command app is the application, which netman generates in its directory
// from the root of the module: it is the package main that calls
// netman.Run.
package main

import (
	"github.com/gucodero/netman"

	_ "github.com/gucodero/netman/gen/testdata/cmdapp/items"
)

func main() { netman.Run() }
