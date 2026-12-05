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
package netman
