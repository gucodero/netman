# tareas

```text
cmd/server/              API entry point, generated wiring, OpenAPI and HTTP tests
cmd/mcp/                 MCP entry point, hooks and generated wiring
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
- `go run ./cmd/server` serves the API without reload.
- `go run ./cmd/mcp` serves MCP once the hooks are configured.
- `go tool netman catalog ./...` indexes the application in
  `catalog.jsonl` at the module root. Add `-md` for Markdown before the
  package pattern. If the catalog is versioned, use
  `go tool netman catalog -check ./...` in CI. Route IDs are
  `route:<routeId>` using the explicit MCP ID or the OpenAPI operation ID.
  Symbol IDs use module-relative packages, with `.Symbol` at the root.
  Normalized types in IDs prefix external package paths with `ext:`.
  Duplicate piece IDs fail with both source locations.
- `go tool netman mcp dev` serves development tools over stdio from the
  module root. Use `find`, `feature`, and `route` to inspect the in-memory
  catalog, and `check` and `explain` for generator diagnostics. The `new`
  tool previews by default. To apply, pass the same scaffold arguments,
  `apply: true`, and the required `revision` from this server's preview.
  Request another preview if files change or the server restarts. Start
  a paginated search again if its catalog changes after edits to Go files
  or analysis configuration.
- `go tool netman new feature orders` creates the five packages.
- `go tool netman new usecase orders CreateOrder` adds an operation.
- `go tool netman new repository --source postgres,http orders Stock`
  adds a domain interface, its implementation and data sources. Use
  `--source local` for data in the process without drivers.
- `go tool netman new controller orders Orders` adds the HTTP files.
- `go tool netman new mcp orders Orders` adds an MCP receiver. Init supplies the shared `*MCP` rule for
  `internal/*/api` with `lifetime: auto`. If no rule covers the new receiver,
  the command adds an exact rule for its type and package when an existing
  rule covers another MCP struct in the module. If no MCP struct is
  covered, it adds the shared rule. Netman suppresses NM603 when this shared
  rule has no matches and is in the module root's `newman.yaml`.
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

## Embedded MCP

Mark a route method or controller with `//netman:mcp`. A method can opt
out with `//netman:mcp -`. Keep a published route ID across Go refactors with
`//netman:mcp id=OriginalOperationID`. Document selected handlers with Go comments.

Use an exported pointer method of an exported `*MCP` struct under
`internal/<feature>/api` to declare a direct operation. Give each method
one directive. Use `//netman:tool readonly` with
`func(context.Context, In) (Out, error)`, where `In` is a named JSON DTO.
A bare annotation means `true` and `readonly=false` is also valid.
Use `//netman:resource orders://shop/status` with
`func(context.Context) (Out, error)` or add a named DTO with a string
field per variable for templates such as `orders://shop/stock/{sku}`.
Use `//netman:prompt` with `func(context.Context, In) (string, error)`
and string or optional pointer-to-string arguments. Invalid tool arguments
return `isError` with public field details in `recovery.fields`. Resources
and prompts return the same details in JSON-RPC `-32602` error data.
The authorizer runs on the current actor and tenant before Newman resolves
the receiver in a call scope. For a declared resource read, `Operation.Target`
and the response use the canonical URI with a lowercase scheme and host.
The receiver gets the decoded path arguments from the same resolution.
Read the verified identity with
`mcp.PrincipalFromContext(ctx)`. Keep HTTP request dependencies out of the
receiver's dependency graph. Inspect these operations under `mcpOperations`.

Add `//netman:mcp /mcp` to the output package comment to mount the
transport. The mount path is reserved for all HTTP methods, including
against wildcard and prefix routes that match it. Create `mcp.go` with
`func NetmanMCP(m *mcp.Config, deps...) error` using
`github.com/gucodero/netman/mcp` and singleton dependencies. Configure
`Authorize` for each actor and tenant. Set `Authenticate` for application
credentials or `OAuth` for OAuth bearer tokens scoped to the public MCP URL.
With both, `Authenticate` runs after OAuth verification and must confirm the
same actor and tenant. Any credential it returns must be issued for the API.
Returning the incoming OAuth bearer token fails the request. OAuth reserves
`/.well-known/oauth-protected-resource` and the variant with the public MCP
path appended, for all HTTP methods. Reserve identity headers and declare
tenant selectors before exposing a route.
Keep authorization in the HTTP guards too. Edit the directives and hook
to change exposure. Regenerate and check `mcp_gen.go` and `mcp.json` with
the same commands as the other generated files. Run `go mod tidy` from
the module root after adding `mcp.go` and before running `go generate ./...`.

## Standalone MCP

The scaffold includes `cmd/mcp`, with its own `netman.RunMCP()` entry point
and Newman graph. Configure both `Authenticate` and `Authorize` in its
`NetmanMCP` hook before running it. Use `netman mcp generate -check ./cmd/mcp`
and `netman mcp inspect ./cmd/mcp` from the module root. The MCP plan uses
the package patterns and build tags of the API generation directive. Both
commands share route declarations and importable providers. `netman dev`
runs the API.

If the module has no MCP command, run `netman mcp init ./cmd/mcp` from the
module root with a new or empty `cmd/mcp` directory. For an additional MCP
command, pass a different new or empty directory. The command prepares its
Go dependencies. Configure the hook, then run `netman mcp generate` with
the same directory.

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
- Use Go doc comments above controllers, parameter fields, and JSON structs
  and fields. OpenAPI uses them for tags, parameters, components, and
  properties. Use the comment on each type inside a grouped type declaration.
  DTOs from other modules contribute schemas without descriptions. NT108
  warns if two controllers describe the same tag differently.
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
  with no matches warns (NM603), with the shared MCP rule exception
  described above. A missing provider is an error (NM401).
- Declare `func NetmanConfig(modules...) netman.Config` (or
  `(netman.Config, error)`) in `cmd/server/config.go` when needed. Its
  parameters are newman singletons, and `Middlewares` wraps every route.
- `main` is `func main() { netman.Run() }`, which runs what `netman_gen.go`
  registers. netman declares `NewmanScope` in `netman_scope_gen.go` (each
  request brings its `context.Context` and `*http.Request`): do not declare
  it, nor `NewmanApplication`.
- `main` compiles before `go generate`, and without the generated files the
  application exits at once with an error: commit them, and run
  `go run github.com/gucodero/netman/cmd/netman -check ./...` in CI.
- Tests call routes in memory with `newNetmanClient()`, as in `cmd/server/main_test.go`,
  and replace the modules behind them with `newmanReplace(t)`, which
  `newman_gen.go` declares with a method per module.
