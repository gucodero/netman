package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/examples/basic/users"
)

// TestRoutes serves the generated handler as netman.Run does and checks each
// route: binding, validation, guards, status and problems.
func TestRoutes(t *testing.T) {
	srv := httptest.NewServer(netman.Handler(netman.Config{}, netmanHandler()))
	defer srv.Close()
	for _, tt := range []struct {
		name, method, path, body string
		header                   map[string]string
		status                   int
		want                     string
	}{
		{"get", "GET", "/users/1", "", nil, 200, `"name":"Ada"`},
		{"not found", "GET", "/users/9", "", nil, 404, `"detail":"user 9 does not exist"`},
		{"path not an integer", "GET", "/users/abc", "", nil, 400, `{"in":"path","name":"id","detail":"must be an integer"}`},
		{"path invalid", "GET", "/users/0", "", nil, 422, `{"in":"path","name":"id","rule":"min","params":["1"]`},
		{"query invalid", "GET", "/users?limit=500", "", nil, 422, `{"in":"query","name":"limit","rule":"max","params":["100"]`},
		{"query slice", "GET", "/users?tag=admin&tag=none", "", nil, 200, `[]`},
		{"list", "GET", "/users?tag=admin&limit=1", "", nil, 200, `[{"id":1`},
		{"create", "POST", "/users", `{"name":"Bob","email":"bob@example.com"}`, map[string]string{"X-User": "ana"}, 201, `"createdBy":"ana"`},
		{"body invalid", "POST", "/users", `{"name":"","email":"bob"}`, nil, 422, `{"in":"body","pointer":"#/email","rule":"email"`},
		{"body unknown field", "POST", "/users", `{"nme":"Bob"}`, nil, 400, `nme`},
		{"body not json", "POST", "/users", `x`, map[string]string{"Content-Type": "text/plain"}, 415, `Unsupported Media Type`},
		{"guard", "DELETE", "/users/1", "", nil, 403, `"detail":"only the admin can do this"`},
		{"delete", "DELETE", "/users/1", "", map[string]string{"X-User": "admin"}, 204, ``},
		{"deleted", "GET", "/users/1", "", nil, 404, ``},
		{"no route", "GET", "/nope", "", nil, 404, ``},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(tt.method, srv.URL+tt.path, strings.NewReader(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			if tt.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			for k, v := range tt.header {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tt.status || !strings.Contains(string(body), tt.want) {
				t.Errorf("%s %s: %d %s\nwant %d with %s", tt.method, tt.path, resp.StatusCode, body, tt.status, tt.want)
			}
		})
	}
}

// TestClient uses the generated client, with the repository replaced by
// one of the test.
func TestClient(t *testing.T) {
	repo := users.NewUsersRepository()
	bob := repo.Add(users.UserOut{Name: "Bob", Email: "bob@example.com", Tags: []string{"ops"}})
	newmanReplace(t).UsersRepository(repo)

	c := newNetmanClient()
	got, err := c.UsersControllerGet(users.GetUserIn{ID: bob.ID})
	if err != nil || got.Name != "Bob" {
		t.Fatalf("Get: %+v, %v", got, err)
	}
	list, err := c.UsersControllerList(users.ListUsersIn{Tags: []string{"ops"}})
	if err != nil || len(list) != 1 || list[0].ID != bob.ID {
		t.Errorf("List: %+v, %v", list, err)
	}
	_, err = c.UsersControllerCreate(users.CreateUserIn{Body: users.CreateUserBody{Name: "x", Email: "nope"}})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != 422 || p.Errors[0].Pointer != "#/email" {
		t.Errorf("Create: %v", err)
	}
	if _, err := c.UsersControllerDelete(users.DeleteUserIn{ID: bob.ID}); !errors.As(err, &p) || p.Status != 403 {
		t.Errorf("Delete without admin: %v", err)
	}
	c.Header.Set("X-User", "admin")
	if _, err := c.UsersControllerDelete(users.DeleteUserIn{ID: bob.ID}); err != nil {
		t.Errorf("Delete: %v", err)
	}
	if _, ok := repo.Find(bob.ID); ok {
		t.Error("the replaced repository still has bob")
	}
}

// TestMiddlewares checks the middleware of the controller, on every route,
// and the one of List, also through the client.
func TestMiddlewares(t *testing.T) {
	srv := httptest.NewServer(netman.Handler(netman.Config{}, netmanHandler()))
	defer srv.Close()
	for path, deprecated := range map[string]bool{"/users": true, "/users/1": false} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, got)
		}
		if got := resp.Header.Get("Deprecation") != ""; got != deprecated {
			t.Errorf("%s: Deprecation %v, want %v", path, got, deprecated)
		}
	}
}

// TestConfig checks NetmanConfig: its middleware, on every route, and its
// body limit, which the client applies too.
func TestConfig(t *testing.T) {
	cfg, err := netmanConfig()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(netman.Handler(cfg, netmanHandler()))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/users")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options %q", got)
	}

	big := users.CreateUserIn{Body: users.CreateUserBody{Name: strings.Repeat("x", 70<<10), Email: "a@example.com"}}
	_, err = newNetmanClient().UsersControllerCreate(big)
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 64 KiB: %v", err)
	}
}

// TestOpenAPI checks that //netman:openapi serves openapi.json as it is on
// disk.
func TestOpenAPI(t *testing.T) {
	srv := httptest.NewServer(netman.Handler(netman.Config{}, netmanHandler()))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	want, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" || string(got) != string(want) {
		t.Errorf("%d %s: %.80s", resp.StatusCode, resp.Header.Get("Content-Type"), got)
	}
}
