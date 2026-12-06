// Package netman is the runtime of the code that netman generates: the
// errors that handlers return, written as RFC 9457 problems, the binding of
// requests, and the HTTP server with its defaults.
//
// A handler returns a *Problem for an error the client should see:
//
//	return UserOut{}, netman.NotFound("user %d does not exist", id)
//
// Any other error is a 500 whose detail stays in the log. See the README of
// the repository for controllers, routes and guards.
//
// # The API of generated code
//
// Param, Invalid, BadParam, DecodeJSON, Respond and Main are exported
// because netman_gen.go calls them, as their comments say: they are not
// meant for applications. Generated code and this package are of the same
// version of the module, so what they take or do can change from one
// version to another, together with the code that calls them. After
// changing the version of netman in go.mod, generate again with
// go generate ./...; netman -check fails when netman_gen.go is not what
// that version generates.
//
// WriteError, which generated code calls too, is also how a Middleware
// answers with a Problem of its own.
package netman
