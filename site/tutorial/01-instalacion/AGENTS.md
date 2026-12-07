# tareas

```text
cmd/server/              entry point, generated wiring, OpenAPI and HTTP tests
internal/hello/
  domain/                model, repository interface and errors
  usecase/               GreetUseCase
  data/                  repository implementation and binding
    datasource/          local source, row and mapper
  api/                   controller, DTOs, mappers and problems
newman.yaml              module rules for all features
```

An HTTP API in Go built with [netman](https://github.com/gucodero/netman):
routes are methods of controllers, [newman](https://github.com/gucodero/newman)
builds the modules and [tagman](https://github.com/gucodero/tagman) validates
the requests. All of it is generated at `go generate` time, without
reflection.

## Layers

- Domain owns models, invariants, errors and repository interfaces. Keep
  transport and persistence tags out of domain structs.
- Use cases depend on domain interfaces and can call concrete use cases
  from other features. Keep one operation per file with `Execute(ctx, in)`.
- Data implements its own domain interfaces and calls its own data sources.
  Map private rows, responses and requests to and from domain models in
  `data/datasource`. Keep external integrations here or in `internal/platform`.
- API imports domain and use case packages. Map request DTOs to use case
  inputs and domain results to response DTOs here. Translate errors to HTTP
  problems in `problems.go`. A read without business rules can use the domain
  repository directly.
- `cmd/server` can import all layers. Keep shared infrastructure in
  `internal/platform`. Domain code can use `internal/platform/clock`.
  Domain and use case code avoid HTTP and SQL.

The binding in `internal/hello/data/greeting_repository.go` connects
the domain interface to its implementation.

```go
package data

import (
	"context"

	"example.com/tareas/internal/hello/data/datasource"
	"example.com/tareas/internal/hello/domain"
)

// GreetingRepository reads from its configured sources.
//
//newman:bind domain.GreetingRepository
type GreetingRepository struct {
	local *datasource.GreetingLocalDataSource
}

func (r *GreetingRepository) Find(ctx context.Context, name string) (domain.Greeting, error) {
	return r.local.Find(ctx, name)
}
```

The operation in `internal/hello/usecase/greet.go` receives that interface
and uses the model to apply the requested change.

```go
package usecase

import (
	"context"

	"example.com/tareas/internal/hello/domain"
)

type GreetInput struct {
	Name  string
	Shout bool
}

type GreetUseCase struct {
	greetings domain.GreetingRepository
}

func (u *GreetUseCase) Execute(ctx context.Context, in GreetInput) (domain.Greeting, error) {
	greeting, err := u.greetings.Find(ctx, in.Name)
	if err != nil {
		return domain.Greeting{}, err
	}
	if in.Shout {
		greeting = greeting.Uppercase()
	}
	return greeting, nil
}
```

## Commands

- `go generate ./...` regenerates the code after changing a route, a request
  or response type, a `validate` tag, a module or `newman.yaml`.
- `go test ./...` runs the tests.
- `go run github.com/gucodero/netman/cmd/netman dev` serves on :8080 (or
  `$PORT`) and restarts on every change.
- `go run github.com/gucodero/netman/cmd/netman -check ./...` fails if a
  generated file is out of date: run it before committing.
- `go run ./cmd/server` serves without reload.
- `go tool netman new feature orders` creates the five packages.
- `go tool netman new usecase orders CreateOrder` adds an operation.
- `go tool netman new repository --source postgres,http orders Stock`
  adds a domain interface, its implementation and data sources. Use
  `--source local` for data in the process without drivers.
- `go tool netman new controller orders Orders` adds the HTTP files.
- The pieces reuse the layer rules in the root `newman.yaml` and add a rule
  for any layer with no coverage. Partial coverage of a layer's new types
  fails before writing, including with `-dry-run`. Put `-dry-run` before the
  feature name to preview changes. Use lowercase feature names and reserve
  `platform` for shared infrastructure. Write acronyms as in `HttpClient`
  and omit the piece suffix from the PascalCase name.
- In modules with a production `internal/<feature>/usecase` package, NT401
  warns about imports across layer boundaries and NT402 about `json` or `db`
  tags in domain structs. They are warnings: with all generated files up to
  date, `-check` still exits with 0.
- `go run github.com/gucodero/netman/cmd/netman -inspect -check ./...` prints
  the routes, their types, guards and the modules, as JSON, and writes
  nothing. Without `-check` it also writes the generated files, as
  `go generate` does.
- `go run github.com/gucodero/netman/cmd/netman -explain NT201` explains a
  diagnostic code of netman (NTxxx). For those of newman (NMxxx) and tagman
  (TMxxx), run the generator with `-json`: each diagnostic has a `doc` field
  with the address of its documentation.

## Rules

- Never edit the generated files: `*_gen.go`, `*_gen_test.go` and
  `openapi.json`. Change the code they come from and run `go generate ./...`.
- A route is a method of a controller with a directive in its doc comment:

  ```go
  package api

  import (
      "context"

      "example.com/tareas/internal/hello/usecase"
  )

  // HelloController greets.
  //
  //netman:prefix /hello
  type HelloController struct {
      greet *usecase.GreetUseCase
  }

  // Greet returns a greeting for name.
  //
  //netman:get /{name}
  func (c *HelloController) Greet(ctx context.Context, in GreetIn) (GreetingOut, error) {
      greeting, err := c.greet.Execute(ctx, in.toInput())
      if err != nil {
          return GreetingOut{}, problem(err)
      }
      return c.toOut(greeting), nil
  }
  ```

  Verbs: get, post, put, patch, delete. Patterns are those of `net/http`
  (`{id}`, `{path...}`, `{$}`). `//netman:status` and `//netman:use` are
  optional: the status of success is 200 unless `//netman:status` gives
  another (with 204 the handler returns `struct{}` and no body is sent), and
  `//netman:use` names the guards and middlewares of the route, in order.
  A directive takes its whole line: do not write a comment after it.
  `//netman:prefix /users` above the controller type goes before every path
  of its routes.
- The doc comment of the package of main describes the API in
  `openapi.json`: its text, `//netman:title`, `//netman:version`, and
  `//netman:openapi /openapi.json` to serve the file.
- `In` is a struct: each field has one of the tags `path`, `query`, `header`
  or `cookie`, except a field named `Body`, decoded from JSON. Path fields
  match the wildcards of the pattern.
- Validation uses `validate` tags of tagman (`required`, `min=1`, `max=40`,
  `email`, `oneof=a b`, `dive`...). An invalid request is a 422 with the field.
- Return errors as `*netman.Problem` (`netman.NotFound("...")`,
  `netman.Conflict("...")`): they become RFC 9457 responses. Any other error
  is a 500 whose detail is logged, not sent.
- `//netman:use` takes guards (a module with `Allow(ctx, r) error`, run in
  the scope of the request) and middlewares (a module with
  `Wrap(next http.Handler) http.Handler`, a singleton built once with the
  router, or a `func(http.Handler) http.Handler`). Above the controller type
  it applies to every route of the controller.
- Newman registers `*Controller` in `api`, `*UseCase` in `usecase`,
  `*Repository` in `data` and `*DataSource` in `data/datasource`. Its
  constructors set dependencies and then call `Init() error`, if present.
  Add optional guard and middleware rules with their first types. A rule
  with no matches warns (NM603) and a missing provider is an error (NM401).
- Declare `func NetmanConfig(modules...) netman.Config` (or
  `(netman.Config, error)`) in `cmd/server/config.go` when needed. Its
  parameters are newman singletons, and `Middlewares` wraps every route.
- `main` is `func main() { netman.Run() }`, which runs what `netman_gen.go`
  registers. netman declares `NewmanScope` in `netman_scope_gen.go` (each
  request brings its `context.Context` and `*http.Request`): do not declare
  it, nor `NewmanApplication`. `serve()` is deprecated.
- `main` compiles before `go generate`, and without the generated files the
  application exits at once with an error: commit them, and run
  `go run github.com/gucodero/netman/cmd/netman -check ./...` in CI.
- Tests call routes in memory with `newNetmanClient()`, as in `cmd/server/main_test.go`,
  and replace the modules behind them with `newmanReplace(t)`, which
  `newman_gen.go` declares with a method per module.
