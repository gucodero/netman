package netman_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/gucodero/netman"
)

// A handler returns a Problem for an error that the client should see.
func ExampleProblem() {
	p := netman.NotFound("user %d does not exist", 7)
	body, _ := json.Marshal(p)
	fmt.Println(p)
	fmt.Println(string(body))
	// Output:
	// 404 Not Found: user 7 does not exist
	// {"type":"about:blank","title":"Not Found","status":404,"detail":"user 7 does not exist"}
}

// The cause of a problem is for the log of the request, not for the client.
func ExampleProblem_WithCause() {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := errors.New("db: unique violation")
		netman.WriteError(w, r, netman.Conflict("the email is taken").WithCause(err))
	})
	w := serveOne(h, httptest.NewRequest("POST", "/users", nil))
	fmt.Print(w.Body)
	// Output:
	// level=INFO msg=request method=POST path=/users status=409 bytes=85 id=example err="409 Conflict: the email is taken: db: unique violation"
	// {"type":"about:blank","title":"Conflict","status":409,"detail":"the email is taken"}
}

// Handler is what Serve puts around the router: the tests of an application
// use it to serve a request as the server does.
func ExampleHandler() {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("out of cheese") // a bug: the client gets a 500 without details
	})
	w := serveOne(h, httptest.NewRequest("GET", "/users/7", nil))
	fmt.Println(w.Code, w.Header().Get("Content-Type"), w.Header().Get("X-Request-ID"))
	fmt.Print(w.Body)
	// Output:
	// level=ERROR msg=request method=GET path=/users/7 status=500 bytes=68 id=example err="panic: out of cheese"
	// 500 application/problem+json example
	// {"type":"about:blank","title":"Internal Server Error","status":500}
}

// serveOne serves req with h inside netman.Handler, which logs the request
// to the standard output without what changes from one run to another.
func serveOne(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	stable := func(_ []string, a slog.Attr) slog.Attr {
		switch a.Key {
		case slog.TimeKey, "duration":
			return slog.Attr{}
		case "err": // without the stack of a panic
			if msg, _, ok := strings.Cut(a.Value.String(), "\n"); ok {
				return slog.String("err", msg)
			}
		}
		return a
	}
	cfg := netman.Config{Logger: slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: stable}))}
	req.Header.Set("X-Request-ID", "example")
	w := httptest.NewRecorder()
	netman.Handler(cfg, h).ServeHTTP(w, req)
	return w
}
