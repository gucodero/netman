// Package mw has a middleware that the others import with another name.
package mw

import "net/http"

// Header is the header that Stamp sets.
const Header = "X-Stamp"

func Stamp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(Header, "yes")
		next.ServeHTTP(w, r)
	})
}
