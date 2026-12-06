// Package users serves /users.
package users

import (
	"context"
	"net/http"
	"slices"
	"sync"

	"github.com/gucodero/netman"
)

// UsersController handles the routes of users. It depends on Caller, a
// value per request, so newman makes it one per request too. Its answers
// are not cached.
//
//netman:prefix /users
//netman:use NoStoreMiddleware
type UsersController struct {
	users  *UsersRepository
	caller *Caller
}

type GetUserIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

type ListUsersIn struct {
	Limit int      `query:"limit" validate:"max=100"`
	Tags  []string `query:"tag"`
}

type CreateUserIn struct {
	Body CreateUserBody
}

type CreateUserBody struct {
	Name  string   `json:"name" validate:"required"`
	Email string   `json:"email" validate:"required,email"`
	Tags  []string `json:"tags"`
}

type DeleteUserIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

type UserOut struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Email     string   `json:"email"`
	Tags      []string `json:"tags,omitempty"`
	CreatedBy string   `json:"createdBy,omitempty"`
}

// Get returns a user.
//
//netman:get /{id}
func (c *UsersController) Get(ctx context.Context, in GetUserIn) (UserOut, error) {
	u, ok := c.users.Find(in.ID)
	if !ok {
		return UserOut{}, netman.NotFound("user %d does not exist", in.ID)
	}
	return u, nil
}

// List returns the users with every tag, up to limit.
//
//netman:get /
//netman:use Deprecated
func (c *UsersController) List(ctx context.Context, in ListUsersIn) ([]UserOut, error) {
	return c.users.List(in.Tags, in.Limit), nil
}

// Create adds a user.
//
//netman:post /
//netman:status 201
func (c *UsersController) Create(ctx context.Context, in CreateUserIn) (UserOut, error) {
	return c.users.Add(UserOut{Name: in.Body.Name, Email: in.Body.Email, Tags: in.Body.Tags, CreatedBy: c.caller.Name}), nil
}

// Delete removes a user; only an admin can.
//
//netman:delete /{id}
//netman:status 204
//netman:use AdminGuard
func (c *UsersController) Delete(ctx context.Context, in DeleteUserIn) (struct{}, error) {
	if !c.users.Remove(in.ID) {
		return struct{}{}, netman.NotFound("user %d does not exist", in.ID)
	}
	return struct{}{}, nil
}

// Caller is who makes the request, from the X-User header: one per request.
type Caller struct{ Name string }

func NewCallerScoped(r *http.Request) *Caller { return &Caller{Name: r.Header.Get("X-User")} }

// AdminGuard lets only the admin through.
type AdminGuard struct{}

func (AdminGuard) Allow(ctx context.Context, r *http.Request) error {
	if r.Header.Get("X-User") != "admin" {
		return netman.Forbidden("only the admin can do this")
	}
	return nil
}

// UsersRepository keeps the users in memory: a singleton.
type UsersRepository struct {
	mu   sync.Mutex        `newman:"-"`
	byID map[int64]UserOut `newman:"-"`
	next int64             `newman:"-"`
}

func (r *UsersRepository) Init() {
	r.byID = map[int64]UserOut{1: {ID: 1, Name: "Ada", Email: "ada@example.com", Tags: []string{"admin"}}}
	r.next = 2
}

func (r *UsersRepository) Find(id int64) (UserOut, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byID[id]
	return u, ok
}

func (r *UsersRepository) List(tags []string, limit int) []UserOut {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []UserOut{}
	for id := range int64(r.next) {
		u, ok := r.byID[id]
		if !ok || !hasAll(u.Tags, tags) {
			continue
		}
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, u)
	}
	return out
}

func hasAll(have, want []string) bool {
	for _, t := range want {
		if !slices.Contains(have, t) {
			return false
		}
	}
	return true
}

func (r *UsersRepository) Add(u UserOut) UserOut {
	r.mu.Lock()
	defer r.mu.Unlock()
	u.ID = r.next
	r.next++
	r.byID[u.ID] = u
	return u
}

func (r *UsersRepository) Remove(id int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.byID[id]
	delete(r.byID, id)
	return ok
}

// NoStoreMiddleware tells clients not to cache the answers of the routes
// that use it. It is a module of newman, built once with the router.
type NoStoreMiddleware struct{}

func (m *NoStoreMiddleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Deprecated is a middleware that is a function: it marks the route as
// deprecated (RFC 9745).
func Deprecated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Deprecation", "@1767225600") // 2026-01-01
		next.ServeHTTP(w, r)
	})
}
