// Command newmanident uses what the files of newman declare outside its
// tests: a subcommand that wants the modules without the server, a scope
// that the application begins, and the constructors of the struct modules,
// called by hand. netman runs tagman before newman writes those files, and
// tagman leaves their identifiers to newman.
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/gucodero/netman"
	"github.com/gucodero/newman"

	st "github.com/gucodero/netman/gen/testdata/newmanident/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if _, err := seed(os.Args[2:]...); err != nil {
			os.Exit(1)
		}
		return
	}
	netman.Run()
}

func NewmanScope(ctx context.Context, r *http.Request) {}

// seed is a subcommand: it starts the modules, adds the items to the
// repository of the container and closes the modules, without serving. It
// returns the repository, which is closed by then.
func seed(items ...string) (*st.ItemsRepository, error) {
	if err := newmanStart(); err != nil {
		return nil, err
	}
	repo, err := newman.Resolve[*st.ItemsRepository](newmanContainer())
	if err != nil {
		return nil, err
	}
	for _, name := range items {
		repo.Add(name)
	}
	return repo, newmanClose()
}

// modules names a type and a variable of newman_gen.go.
func modules() *newmanModules { return &newmanInstance }

// repository gets a module by its method of newmanInstance.
func repository() (*st.ItemsRepository, error) { return modules().itemsRepository() }

// unit keeps a scope in a field with a name. A struct that embeds the type
// cannot use what it gets from it: see the fixture newmanembed.
type unit struct{ scope *newmanScope }

// names lists the items through the controller of a scope that the
// application begins, as the server does for each request.
func names(ctx context.Context, agent string) (out []string, err error) {
	r := httptest.NewRequest("GET", "/items", nil)
	r.Header.Set("User-Agent", agent)
	u := unit{scope: newmanBeginScope(ctx, r)}
	defer func() { err = u.scope.End(err) }()
	c, err := u.scope.itemsController()
	if err != nil {
		return nil, err
	}
	return c.List(ctx, struct{}{})
}

// detached builds a controller outside the container, with the
// constructors that newman generates: the one of this package, and the one
// of a package that this file imports with another name.
func detached(agent string, items ...string) *ItemsController {
	repo := st.NewItemsRepository()
	for _, name := range items {
		repo.Add(name)
	}
	return NewItemsController(repo, &Caller{agent: agent})
}

// Caller is who makes the request: a module of the scope, which makes the
// controller one too.
type Caller struct{ agent string }

func NewCallerScoped(r *http.Request) *Caller { return &Caller{agent: r.UserAgent()} }

// AddIn has a rule of tagman, in a package that uses identifiers of newman.
type AddIn struct {
	Body AddBody
}

type AddBody struct {
	Name string `json:"name" validate:"required"`
}

type ItemsController struct {
	repo   *st.ItemsRepository
	caller *Caller
}

// List returns the items, after who asks for them.
//
//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) {
	return append([]string{c.caller.agent}, c.repo.List()...), nil
}

//netman:post /items
func (c *ItemsController) Add(ctx context.Context, in AddIn) ([]string, error) {
	c.repo.Add(in.Body.Name)
	return c.repo.List(), nil
}
