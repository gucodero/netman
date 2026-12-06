# tareas

An HTTP API in Go built with [netman](https://github.com/gucodero/netman):
routes are methods of controllers, [newman](https://github.com/gucodero/newman)
builds the modules and [tagman](https://github.com/gucodero/tagman) validates
the requests. All of it is generated at `go generate` time, without
reflection.

## Commands

- `go generate ./...` regenerates the code after changing a route, a request
  or response type, a `validate` tag, a module or `newman.yaml`.
- `go test ./...` runs the tests.
- `go run github.com/gucodero/netman/cmd/netman dev` serves on :8080 (or
  `$PORT`) and restarts on every change.
- `go run github.com/gucodero/netman/cmd/netman -check ./...` fails if a
  generated file is out of date: run it before committing.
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
  // Get returns a user.
  //
  //netman:get /users/{id}
  //netman:status 200
  //netman:use AdminGuard
  func (c *UsersController) Get(ctx context.Context, in GetUserIn) (UserOut, error)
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
- Controllers, services, repositories, guards and middlewares are structs
  whose names end in `Controller`, `Service`, `Repository`, `Guard` or
  `Middleware`: their fields are their dependencies, and newman writes their
  constructors. An `Init() error` method runs after the fields are set.
- Each of those suffixes is a rule of `newman.yaml`. All but the one of
  `Controller` start commented out, because a rule that matches no type is a
  warning (NM603): uncomment the rule with the first type of its kind.
  Without its rule the type is not a module, and what depends on it has no
  provider (NM401).
- The server is configured by `func NetmanConfig(modules...) netman.Config`
  (or `(netman.Config, error)`) in `main.go`, if declared: its parameters are
  singletons of newman, such as settings read from the environment, and
  `Middlewares` wraps every route.
- `main` is `func main() { netman.Run() }`, which runs what `netman_gen.go`
  registers. netman declares `NewmanScope` in `netman_scope_gen.go` (each
  request brings its `context.Context` and `*http.Request`): do not declare
  it, nor `NewmanApplication`. `serve()` is deprecated.
- `main` compiles before `go generate`, and without the generated files the
  application exits at once with an error: commit them, and run
  `go run github.com/gucodero/netman/cmd/netman -check ./...` in CI.
- Tests call routes in memory with `newNetmanClient()`, as in `main_test.go`,
  and replace the modules behind them with `newmanReplace(t)`, which
  `newman_gen.go` declares with a method per module.
