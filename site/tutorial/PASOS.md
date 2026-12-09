# Pasos del tutorial: guía para quien escribe la prosa

Cada directorio `NN-slug/` es una app completa e independiente: la API de
tareas tal como queda al terminar ese paso. Las apps son la fuente de verdad
del tutorial: la prosa cita su código, sus diffs y sus grabaciones, no
inventa otro.

## Cómo está armado

- **Módulo** `example.com/tareas` en cada paso. `go.mod` tiene la línea
  `tool github.com/gucodero/netman/cmd/netman` que escribe `netman init` y,
  además, `replace github.com/gucodero/netman => ../../..`: la guía usa el
  netman de este repositorio, así que siempre muestra el actual. **En la
  prosa no aparece el `replace`**: la app del lector requiere el netman
  publicado. Los ejemplos de estructura requieren netman v0.13.1. El
  tutorial fija Go en `1.26.0` (el mínimo de netman); al crear un módulo,
  `netman init` usa la versión del Go del lector.
- **Estructura por features desde el primer paso.** `cmd/server` contiene
  la entrada, la configuración, las pruebas HTTP y los generados del
  servidor. El primer paso incluye el MCP propio de `netman init` en
  `cmd/mcp`. El paso 2 lo retira junto con `internal/hello` y los pasos 2–13
  se centran en la API de tareas. Las features viven en `internal/`. Cada lección incorpora
  las piezas de su capa cuando las necesita.
- **Archivos generados incluidos** y al día: `tagman_gen.go`, `newman_gen.go`,
  `newman_structs_gen.go`, `netman_gen.go`, `netman_gen_test.go`,
  `netman_scope_gen.go`, `openapi.json`, `mcp_gen.go`, `netman_mcp_gen.go` y
  `mcp.json`. Una copia fijada `mcp.pinned.json` es un insumo. Para actualizar
  los generados, cambia el código y corre `go generate ./...` desde el directorio del paso.
- **`requests.json`** de cada paso: las peticiones que se graban, en orden.
  `node site/scripts/record.mjs [paso...]` compila `./cmd/server` o `./cmd/mcp`
  si la grabación indica `"command": "mcp"`. Arranca el binario con
  `PORT` en un puerto libre, las ejecuta contra un servidor recién arrancado
  (un POST deja estado para las siguientes) y escribe
  `site/src/data/recordings/<paso>.json`, que lee `RequestPlayground`. Con
  `--check` no escribe y falla si alguna grabación no está al día. De las
  cabeceras de respuesta quita `date`, `x-request-id`, `content-length` y
  las de la conexión (`transfer-encoding`, `connection`, `keep-alive`).
- **`bash site/scripts/verify-tutorial.sh [paso...]`**: por paso, `gofmt -l .`
  vacío, `netman -check ./...` sin avisos, `go vet ./...` y `go test ./...`. Si el paso tiene `cmd/mcp`, comprueba
  también sus generados. Al final
  `record.mjs --check` (si hay node). Es lo que corre CI.
- Para ver la historia de un paso: `git diff --no-index site/tutorial/06-errores site/tutorial/07-servicios`
  (los `*_gen*.go` y `openapi.json` cambian en casi todos: en la prosa
  conviene mostrar solo el código escrito a mano).

## La app y su modelo

Una API de tareas que crece paso a paso. Desde el paso 2 el DTO de respuesta es:

```go
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`       // "low", "normal" o "high"
	Tags     []string `json:"tags,omitempty"`
}
```

Tres tareas de ejemplo, creadas en `Init` (primero del controller, desde el
paso 7 de la fuente local), siempre con los mismos ids:

| id | title | done | priority | tags |
|---|---|---|---|---|
| 1 | Instalar netman | true | high | netman |
| 2 | Escribir el primer controller | false | normal | netman, go |
| 3 | Comprar café | false | low | casa |

La primera tarea creada en una corrida tiene el id 4.

Decisiones que la prosa debe explicar:

- **La feature `tasks` ocupa el lugar de `internal/hello` en el paso 2.**
  El controller guarda las tareas en memoria hasta el paso 6. Los DTOs
  de HTTP viven en `tasks_dto.go`. `AGENTS.md` de init es idéntico en todos
  los pasos.
- **El paso 7 separa dominio, escrituras y persistencia.** Las escrituras
  pasan por casos de uso. Las lecturas van del controller a la interfaz
  de repositorio del dominio. La fuente local singleton guarda los datos.
- **Los guards y middlewares de tareas viven en `internal/tasks/api`.**
  Las directivas usan nombres del mismo paquete.
- **`GET /tasks` lista las pendientes** desde el paso 3: un parámetro de query
  `bool` no distingue "no vino" de `false`, así que `Done bool query:"done"`
  filtra siempre: sin `?done` son las pendientes, con `?done=true` las
  completadas. (netman no lee punteros como parámetros.)
- **El límite va en una cabecera, `X-Limit`,** para mostrar `header:"..."` con
  un efecto visible. En una API real el límite suele ir en la query; la
  prosa puede decirlo. Las cookies funcionan igual (`cookie:"session"`), no
  se usan en la app.
- **Desde el paso 6, solo se borra una tarea completada** (si no, un 409 con
  un `*netman.Problem` propio).
- **Tokens de demo, fijos, desde el paso 8**: `Authorization: Bearer ana-token`
  (editor, puede escribir) y `Bearer luis-token` (lector).
- Comentarios del código en español; mensajes de error (`detail`) en inglés,
  como en el README de netman. Los comentarios de `cmd/server/main.go` que escribió
  init quedan en inglés.

## Resumen de pasos

| Paso | Rutas | Archivos escritos a mano |
|---|---|---|
| 01 | `GET /hello/{name}` | `cmd/server/{main,main_test}.go`, `internal/hello/` por capas, `newman.yaml`, `AGENTS.md` y `.gitattributes` de init |
| 02 | `GET /tasks` | `internal/tasks/` (cinco `doc.go` y los archivos de `new controller`), `cmd/server/main_test.go`, `newman.yaml`. Se quitan `internal/hello` y `cmd/mcp` |
| 03 | + `GET /tasks/{id}` | controller, DTOs y pruebas HTTP |
| 04 | + `POST /tasks`, `PATCH /tasks/{id}`, `DELETE /tasks/{id}` | controller, DTOs y pruebas HTTP |
| 05 | igual | DTOs (tags `validate`) y pruebas HTTP |
| 06 | igual | controller, `internal/tasks/api/problems.go` y pruebas HTTP |
| 07 | igual | controller, `api/tasks_mapper.go` y `api/problems.go`; `domain/{task,errors,task_repository}.go`; `usecase/{create_task,update_task,delete_task}.go`; `data/task_repository.go`, `data/datasource/task_local*.go` y `newman.yaml` |
| 08 | igual | `internal/tasks/api/guard.go`, controller, `newman.yaml` y pruebas HTTP |
| 09 | igual | `internal/tasks/api/middleware.go`, controller, `newman.yaml` y pruebas HTTP |
| 10 | igual | `cmd/server/config.go`, controller (prefijo) y pruebas HTTP |
| 11 | igual | `cmd/server/main_test.go` (aislamiento por repositorio) |
| 12 | + `GET /openapi.json` | `cmd/server/main.go` (doc y directivas), controller (comentarios) y pruebas HTTP |
| 13 | + `GET /healthz` | `internal/health/` (esqueleto y controller de salud), `cmd/server/config.go`, `cmd/server/main_test.go` y `.github/workflows/ci.yml` |
| 14 | `tasks_list` en `POST /mcp` | `cmd/mcp/{main,mcp,demo_test}.go`, controller de tareas y `requests.json` |

Los pasos 2, 7 y 13 empiezan con los comandos `go tool netman new` que se
reproducen en su sección. Los pasos 3–6 y 8–12 parten del anterior con
ediciones a mano. Después de editar cada app, se formateó el código con `gofmt` y se corrieron estos comandos
desde su raíz.

| Paso | Comandos después de editar |
|---|---|
| 01 | `go generate ./...` |
| 02 | `go generate ./...`, `go mod tidy` |
| 03 | `go generate ./...` |
| 04 | `go generate ./...` |
| 05 | `go generate ./...`, `go mod tidy` |
| 06 | `go generate ./...` |
| 07 | `go generate ./...` |
| 08 | `go generate ./...` |
| 09 | `go generate ./...` |
| 10 | `go generate ./...` |
| 11 | `go generate ./...` |
| 12 | `go generate ./...` |
| 13 | `go generate ./...` |

---

## 01-instalacion — Instalación y primer proyecto

**Objetivo:** crear la app con `netman init`, entender qué escribe, servirla
con `netman dev` y hacer la primera petición.

**Cómo se obtuvo:** se compiló el netman de este repositorio con
`go build -o netman ./cmd/netman`. En un directorio temporal con el
`go.mod` del tutorial y un `replace` absoluto a este repositorio, se corrió
`netman init example.com/tareas`. Se copiaron los archivos al paso tal como los escribe init y se dejó
`replace github.com/gucodero/netman => ../../..` en `go.mod`. Luego se corrió
`go generate ./...` desde la raíz del paso.

**Comandos del lector:**

```sh
mkdir tareas && cd tareas
go run github.com/gucodero/netman/cmd/netman@latest init example.com/tareas
go run github.com/gucodero/netman/cmd/netman dev
curl localhost:8080/hello/world
```

**Salida real de `netman init`** con el módulo, las dependencias y el
`replace` ya preparados.

```
netman: declared the tool github.com/gucodero/netman/cmd/netman
netman: written .gitattributes
netman: written AGENTS.md
netman: written cmd/server/main.go
netman: written cmd/server/main_test.go
netman: written internal/hello/api/doc.go
netman: written internal/hello/api/hello_controller.go
netman: written internal/hello/api/hello_dto.go
netman: written internal/hello/api/hello_mapper.go
netman: written internal/hello/api/problems.go
netman: written internal/hello/data/datasource/doc.go
netman: written internal/hello/data/datasource/greeting_local.go
netman: written internal/hello/data/datasource/greeting_local_mapper.go
netman: written internal/hello/data/datasource/greeting_local_row.go
netman: written internal/hello/data/doc.go
netman: written internal/hello/data/greeting_repository.go
netman: written internal/hello/domain/doc.go
netman: written internal/hello/domain/errors.go
netman: written internal/hello/domain/greeting.go
netman: written internal/hello/domain/greeting_repository.go
netman: written internal/hello/usecase/doc.go
netman: written internal/hello/usecase/greet.go
netman: written newman.yaml
netman: generated the code
netman: tidied go.mod

Ready. Serve it with

	go run github.com/gucodero/netman/cmd/netman dev

and try curl localhost:8080/hello/world
```

**Estructura generada:**

```
tareas/
├── .gitattributes          identifica los generados para GitHub
├── AGENTS.md
├── go.mod                  con la línea tool
├── go.sum
├── newman.yaml             cuatro reglas activas, por capa
├── cmd/server/
│   ├── main.go             go:generate y netman.Run()
│   ├── main_test.go        prueba del saludo con el cliente generado
│   ├── newman_gen.go       contenedor de newman
│   ├── netman_gen.go       registro y router
│   ├── netman_gen_test.go  cliente de pruebas
│   ├── netman_scope_gen.go scope por petición
│   └── openapi.json
└── internal/hello/
    ├── api/                controller, DTOs, mapper y problemas HTTP
    ├── domain/             Greeting, errores y contrato del repositorio
    ├── usecase/            GreetUseCase
    └── data/               implementación del repositorio
        └── datasource/     fuente local, representación y mapper
```

El generador también escribe los constructores de newman junto a sus
tipos y el validador de `GreetIn` en `internal/hello/api/tagman_gen.go`.

`cmd/server/main.go` entero:

```go
// Command server is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ../../...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
```

`main` compila antes de generar: solo llama a `netman.Run()`, que corre lo
que `netman_gen.go` registra en su `init` con `netman.Register`. Sin los
archivos generados, el binario sale con 1 y
`netman: no application is registered`. Este es el contenido de
`netman_scope_gen.go`:

```go
// Code generated by netman. DO NOT EDIT.

package main

import (
	netmancontext "context"
	netmanhttp "net/http"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with its context and the request.
func NewmanScope(ctx netmancontext.Context, r *netmanhttp.Request) {}
```

**Salida real de `netman dev` al arrancar** y con el `curl`:

```
netman dev: serving on [::]:8080
netman dev: generated the code (0 files changed)
netman dev: started in 1.281s
2026/12/06 14:50:17 INFO netman: listening addr=[::]:8080
2026/12/06 14:50:17 INFO request method=GET path=/hello/world status=200 duration=73.916µs bytes=28 id=cfb22a05b612245b2eb0706f62b57557
```

**`curl -i localhost:8080/hello/world`:**

```
HTTP/1.1 200 OK
Content-Type: application/json
X-Request-Id: cfb22a05b612245b2eb0706f62b57557
Date: Sun, 06 Dec 2026 19:50:17 GMT
Content-Length: 28

{"message":"Hello, world!"}
```

**`netman dev` al cambiar el código** (real): cambiar solo el cuerpo de una
función no genera; cambiar un tag sí.

```
netman dev: only the bodies of functions changed: not generating
netman dev: started in 203ms
2026/12/06 14:50:18 INFO netman: listening addr=[::]:8080
netman dev: generated the code (2 files changed)
netman dev: started in 1.343s
2026/12/06 14:50:26 INFO netman: listening addr=[::]:8080
```

(Las tres primeras líneas tras cambiar `"Hello, "` por `"Hola, "` en `Greet`;
las otras, tras cambiar `validate:"max=40"` por `validate:"max=20"`, que
reescribe `internal/hello/api/tagman_gen.go` y `cmd/server/openapi.json`.) Lo de los cuerpos vale
fuera del paquete `main`: en `cmd/server/main.go` netman lee también los cuerpos (la
llamada a `netman.Run`), y cualquier cambio genera.

**Conceptos:** `netman init`; la línea `tool` de `go.mod`; `//go:generate`
corre tagman, newman y netman; `main` es `func main() { netman.Run() }` y
compila antes de generar; netman genera en el paquete `main` que llama a
`netman.Run` y declara ahí `NewmanScope` (lo que trae cada petición: su
`context.Context` y su `*http.Request`), en `netman_scope_gen.go`;
`netman_gen.go` registra la app; la regla compartida de MCP en `newman.yaml`
puede estar sin receptores sin emitir NM603; `netman dev` (socket abierto,
recarga, genera solo si hace falta); la primera ruta con `path`,
`query` y `validate`; `netman.NotFound`.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `saludo` | `GET /hello/world` | 200 | la ruta de init |
| `saludo-gritado` | `GET /hello/world?shout=true` | 200 | `query:"shout"` leído como bool |
| `nadie` | `GET /hello/nobody` | 404 | `netman.NotFound` en `application/problem+json` |
| `nombre-largo` | `GET /hello/` + 41 letras | 422 | `validate:"max=40"` en un parámetro del path |
| `sin-ruta` | `GET /goodbye` | 404 | el 404 del router de `net/http` (texto plano, no un problema) |

**Errores frecuentes:**

- Correr `netman` (o `go generate`) donde `./...` no llega a `main`, por
  ejemplo desde `internal/hello/api/`: netman no sabe dónde generar. Real, con
  `go run github.com/gucodero/netman/cmd/netman ./...` en `internal/hello/api/` (exit 1):

  ```
  netman: no package main among the analyzed packages calls netman.Run; netman generates the application in the one that does (NT012)
    write main as: func main() { netman.Run() }
    if main calls os.Exit(serve()), replace it with netman.Run()
    netman ./... analyzes the packages below the current directory: run it from the directory of main or from the root of the module
  ```

- Declarar `NewmanScope` en `cmd/server/main.go` emite NT010. La app
  recibe el contexto y la petición mediante `netman_scope_gen.go`.
- Dejar `./...` en la directiva `go:generate` de `cmd/server/main.go`
  excluye `internal/`. La directiva usa `../../...` porque Go la ejecuta
  desde `cmd/server`.

- `netman dev` en Windows termina con un error (funciona en macOS, Linux y WSL).

---

## 02-controller — Tu primer controller

**Objetivo:** escribir un controller propio con una ruta que lista tareas.

**Comandos para preparar la feature**, desde la raíz de la app del paso 1:

```sh
go tool netman new feature tasks
go tool netman new controller tasks Tasks
```

Después de completar el controller y pasar al cliente de tareas en las
pruebas, se retira el saludo de ejemplo.

```sh
rm -r internal/hello cmd/mcp
rm -f cmd/server/mcp_gen.go cmd/server/mcp.json
```

**Archivos que cambian:**

- Se conservan y se traducen los cinco `doc.go`
  y se retiran a mano `api/problems.go`, `api/tasks_mapper.go` y
  `domain/errors.go`. El controller lista DTOs directamente y todavía
  no traduce errores de dominio. En `newman.yaml` se quitan a mano las
  reglas `*UseCase`, `*Repository` y `*DataSource` al retirar el saludo.
  Solo queda la regla `*Controller`.
- `internal/tasks/api/tasks_dto.go`: `Task` con los tags de la respuesta.
- `internal/tasks/api/tasks_controller.go` (nuevo): `TasksController` con dos campos
  `newman:"-"` (`mu sync.Mutex` y `tasks map[int64]Task`);
  `Init()` que asigna los ids de las tres tareas según su posición; `List` con `//netman:get /tasks`,
  `in struct{}` y `Out []Task`, ordenado por id.
- `cmd/server/main_test.go`: `TestList` con `c.TasksControllerList(struct{}{})`.
- `go.mod`: tagman pasa a `// indirect` (ningún paquete tiene tags
  `validate`; vuelve a ser directo en el paso 5). Lo hace `go mod tidy`.
- Generados: `internal/tasks/api/newman_structs_gen.go` (`NewTasksController`, que llama
  a `Init`), y `netman_gen.go`, `netman_gen_test.go`, `newman_gen.go`,
  `openapi.json`.

**Conceptos:** un controller es un struct con sufijo `Controller` (la regla
de `newman.yaml` lo registra como módulo); con `lifetime: auto` y sin
dependencias por petición es **singleton**, por eso el mapa vive entre
peticiones y lo protege un mutex; `newman:"-"` marca campos que no son
dependencias; `Init()` corre al crearlo; una ruta es un método exportado con
receptor puntero y firma `(ctx, In) (Out, error)` con la directiva en su
comentario; `In` es `struct{}` si no lee nada; `Out` se responde como JSON;
`go generate ./...` después de agregar la ruta; el método del cliente se
llama `TasksControllerList`.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | las tres tareas de `Init` |
| `metodo-no-permitido` | `POST /tasks` | 405 | el router responde 405 con `Allow: GET, HEAD` |
| `hello-ya-no-existe` | `GET /hello/world` | 404 | se borró el paquete hello |

**Errores frecuentes:**

- Olvidar `newman:"-"` en un campo que no es dependencia. Real, sin el tag
  en `mu`:

  ```
  newman: no provider for sync.Mutex, required by parameter mu of api.NewTasksController (NM401)
  	declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns sync.Mutex, or make it a module with a rule of newman.yaml
  ```

- Un handler con otra firma. Real, con `List(ctx context.Context) ([]Task, error)`:

  ```
  netman: handler List must take (ctx context.Context, in In) (NT104)
  	a handler is func (c *Controller) Name(ctx context.Context, in In) (Out, error), with In a struct, struct{} if it reads nothing
  ```

- Agregar o cambiar una ruta y no correr `go generate ./...`: la ruta no
  existe hasta generar (con `netman dev` se genera solo).

---

## 03-parametros — Parámetros de la petición

**Objetivo:** leer el path, la query y las cabeceras con tags en `In`.

**Archivos que cambian:**

- `internal/tasks/api/tasks_dto.go`: `ListTasksIn` con `Done bool query:"done"`,
  `Tags []string query:"tag"` y `Limit int header:"X-Limit"`, y `GetTaskIn`
  con `ID int64 path:"id"`.
- `internal/tasks/api/tasks_controller.go`: `List` filtra por estado y
  etiquetas (`hasAll`) y corta en `Limit`. `Get` con `//netman:get /tasks/{id}` que devuelve
  `netman.NotFound("task %d does not exist", id)`. Importa netman.
- `cmd/server/main_test.go`: `TestList` con filtros y `TestGet` con el 404 como
  `*netman.Problem`.

**Conceptos:** `path`, `query`, `header` (y `cookie`, sin usar); cada
`{nombre}` de la ruta tiene su campo `path:"nombre"` y al revés; tipos de
parámetro: string, bool, enteros, floats, tipos con esa base o con
`UnmarshalText`, y en query/header también slices (`?tag=a&tag=b`); un valor
que no se puede leer es un **400** con el parámetro, sin llamar al handler;
el cliente generado manda los campos de `In` como parámetros (los valores
cero no se mandan).

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `pendientes` | `GET /tasks` | 200 | sin `?done`, las pendientes (2 y 3) |
| `completadas` | `GET /tasks?done=true` | 200 | `query:"done"` como bool (la 1) |
| `por-etiquetas` | `GET /tasks?tag=netman&tag=go` | 200 | un slice en la query (la 2) |
| `limite` | `GET /tasks` + `X-Limit: 1` | 200 | `header:"X-Limit"` como int |
| `una-tarea` | `GET /tasks/3` | 200 | `path:"id"` |
| `no-existe` | `GET /tasks/42` | 404 | `netman.NotFound` |
| `id-no-entero` | `GET /tasks/abc` | 400 | `{"in":"path","name":"id","detail":"must be an integer"}` |
| `limite-invalido` | `GET /tasks` + `X-Limit: muchas` | 400 | lo mismo en una cabecera |

**Errores frecuentes:**

- Un campo de `In` sin origen. Real, con `Search string` sin tag:

  ```
  netman: field Search has no source; tag it with path, query, header or cookie, or name it Body for the JSON of the body (NT201)
  ```

- Una ruta con `{id}` sin su campo `path:"id"`. Real, con `ID int64 query:"id"`:

  ```
  netman: route GET /tasks/{id} has {id}, and no field of api.GetTaskIn has path:"id" (NT202)
  ```

- Esperar que `?done` ausente sea "todas": un bool ausente es `false`.

---

## 04-cuerpo — Cuerpo JSON y status

**Objetivo:** crear, cambiar y borrar tareas con un cuerpo JSON y el status
correcto.

**Archivos que cambian:**

- `internal/tasks/api/tasks_dto.go`: agrega los inputs y los cuerpos de
  las tres escrituras.
- `internal/tasks/api/tasks_controller.go`: incorpora `next` al empezar a
  asignar ids a tareas nuevas. `Create` lee `CreateTaskIn` y lleva
  `//netman:post /tasks` y `//netman:status 201` (prioridad `"normal"` si no
  viene); `UpdateTaskIn{ID path, Body UpdateTaskBody}` con punteros
  (`*string`, `*bool`) para un PATCH parcial, `//netman:patch /tasks/{id}`;
  `DeleteTaskIn{ID path}` y `Delete` con `//netman:delete /tasks/{id}`,
  `//netman:status 204` y `Out struct{}`.
- `cmd/server/main_test.go`: `TestCreateUpdateDelete`.

**Conceptos:** el campo `Body` es siempre el JSON del cuerpo (no va en GET ni
DELETE); `//netman:status` de 200 a 299; con 204 el handler devuelve
`struct{}` y no hay cuerpo; JSON estricto: `Content-Type` JSON (sin la
cabecera también se lee como JSON; con otra, **415**), un solo valor, sin
campos desconocidos y con tipos correctos (**400** con el JSON Pointer del
campo); punteros en el cuerpo para distinguir "no vino" de un valor cero.
PUT es igual con `//netman:put` (la app no lo usa).

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `crear` | `POST /tasks` `{"title":"Leer la guía de netman","tags":["netman"]}` | 201 | `Body` y `//netman:status 201`; id 4, prioridad normal |
| `completar` | `PATCH /tasks/4` `{"done":true}` | 200 | PATCH parcial con punteros |
| `completadas` | `GET /tasks?done=true` | 200 | el estado queda entre peticiones (1 y 4) |
| `borrar` | `DELETE /tasks/3` | 204 | sin cuerpo |
| `borrar-otra-vez` | `DELETE /tasks/3` | 404 | `netman.NotFound` |
| `no-es-json` | `POST /tasks` con `Content-Type: text/plain` | 415 | `the body must be JSON, with Content-Type application/json` |
| `campo-desconocido` | `POST /tasks` `{"titel":...}` | 400 | `"pointer":"#/titel","detail":"is not a field of the request"` |
| `tipo-incorrecto` | `PATCH /tasks/2` `{"done":"yes"}` | 400 | `"pointer":"#/done","detail":"must be true or false"` |

**Errores frecuentes:**

- `Body` en un DELETE (o GET). Real:

  ```
  netman: DELETE requests have no body; read the field from path, query or header (NT204)
  ```

- Un 204 que devuelve algo. Real, con `Delete` que devuelve `(Task, error)`:

  ```
  netman: a 204 response has no body: Delete must return (struct{}, error) (NT106)
  ```

- Usar `//netman:status` para un error. Real, con `//netman:status 404`:

  ```
  netman: //netman:status takes one status of success, from 200 to 299, as in //netman:status 201 (NT106)
  	errors set their status with a problem: return netman.NotFound(...)
  ```

---

## 05-validacion — Validación con tagman

**Objetivo:** declarar qué valores acepta la API con tags `validate` y ver
el 422.

**Archivos que cambian:**

- `internal/tasks/api/tasks_dto.go`, solo tags:
  - `ListTasksIn.Limit`: `validate:"min=0,max=50"` (una cabecera).
  - `GetTaskIn.ID`, `UpdateTaskIn.ID`, `DeleteTaskIn.ID`: `validate:"min=1"`.
  - `CreateTaskBody`: `Title` `required,max=100`; `Priority`
    `omitempty,oneof=low normal high`; `Tags` `max=5,dive,required,max=20`.
  - `UpdateTaskBody` (punteros): `Title` `min=1,max=100`; `Priority`
    `oneof=low normal high`: valen para lo que apuntan, si viene.
- `cmd/server/main_test.go`: `TestValidation` (3 errores, el tercero en `#/tags/1`).
- `go.mod`: tagman vuelve a ser dependencia directa (`go mod tidy`).
- Generado nuevo: `internal/tasks/api/tagman_gen.go` (los `Validate()`).

**Conceptos:** tagman convierte los tags en `Validate()` al generar (sin
reflection); netman lo llama antes del handler; **422** con un error por
campo: en el cuerpo con JSON Pointer (`#/tags/1`), en parámetros con `in` y
`name`; cada error trae `rule` y `params`; tagman revisa todos los campos a
la vez; `dive`; `omitempty`; reglas en punteros; 400 (no se puede leer) vs
422 (se lee pero no vale): `/tasks/abc` es 400, `/tasks/0` es 422.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `crear` | `POST /tasks` válida | 201 | |
| `crear-invalida` | `{"title":"","priority":"urgent"}` | 422 | dos errores: `#/title` `required` y `#/priority` `oneof` con `params` |
| `etiqueta-vacia` | `{"title":"Ordenar la casa","tags":["casa",""]}` | 422 | `dive`: `#/tags/1` |
| `actualizar-invalida` | `PATCH /tasks/2` `{"priority":"urgent"}` | 422 | regla en un puntero |
| `actualizar-valida` | `PATCH /tasks/2` `{"done":true}` | 200 | punteros nil: no se validan |
| `id-cero` | `GET /tasks/0` | 422 | `{"in":"path","name":"id","rule":"min","params":["1"]}` |
| `limite-alto` | `GET /tasks` + `X-Limit: 500` | 422 | `{"in":"header","name":"X-Limit","rule":"max"}` |

**Errores frecuentes:**

- Una regla mal escrita. Real, con `validate:"requird,max=100"`:

  ```
  tagman: field Title of CreateTaskBody: unknown rule requird (TM201)
  	did you mean required?
  ```

- `dive` al final, sin las reglas de los elementos. Real, con
  `validate:"max=5,required,max=20,dive"`:

  ```
  tagman: field Tags of CreateTaskBody: invalid tag validate:"max=5,required,max=20,dive": dive must be followed by the rules of the elements (TM205)
  ```

- Poner `required` en un `bool` o en un número esperando "que venga": para
  tagman `required` es "distinto del valor cero".

---

## 06-errores — Errores con RFC 9457

**Objetivo:** responder errores claros: los de netman, uno propio, y
esconder los inesperados.

**Archivos que cambian:**

- `internal/tasks/api/tasks_controller.go`:
  - `save(t)`: guarda si ninguna otra tarea tiene el mismo título; si no,
    `fmt.Errorf("task %d has title %q: %w", other.ID, t.Title, errTitleTaken)`.
    Lo usan `Create` y `Update`.
  - `saveError(err, title)`: `errTitleTaken` →
    `netman.Conflict("a task titled %q already exists", title).WithCause(err)`;
    cualquier otro error se devuelve tal cual (500 sin detalles).
  - `Delete` llama a `taskNotDone(id)` si la tarea sigue pendiente.
- `internal/tasks/api/problems.go`: declara `taskNotDone(id)`, un
  `*netman.Problem` con `Status: 409`,
  `Type: "https://example.com/problems/task-not-done"`,
  `Title: "Task not done"` y `Detail`.
- `cmd/server/main_test.go`: `TestConflicts` (409 y el `Type` propio).

**Conceptos:** `application/problem+json` (RFC 9457) con `type`, `title`,
`status`, `detail`; `netman.NotFound`, `BadRequest`, `Unauthorized`,
`Forbidden`, `Conflict`, `Unprocessable`, `TooManyRequests`;
`*netman.Problem` propio (`Status` 400–599, `Type`, `Title`); `WithCause`:
la causa queda en el log (atributo `err`), no llega al cliente; un 4xx con
causa sigue en nivel INFO; cualquier otro error es un **500 sin detalles**
con el error en el log (nivel ERROR); traducir errores de dominio con
`errors.Is`.

**Línea de log real del 409 con causa** (`titulo-duplicado`):

```
2026/12/06 10:44:35 INFO request method=POST path=/tasks status=409 duration=402.333µs bytes=113 id=ac28e7a161986c117a8c37aad8e2b005 err="409 Conflict: a task titled \"Comprar café\" already exists: task 3 has title \"Comprar café\": title taken"
```

**Un 500 real** (no está en la app ni en las grabaciones: se provocó con un
`Get` que devuelve `errors.New("disk is on fire")` para el id 2):

```
HTTP/1.1 500 Internal Server Error
Content-Type: application/problem+json
X-Content-Type-Options: nosniff
X-Request-Id: 261d7fbf9e23a3bafd1f95b75740b14e

{"type":"about:blank","title":"Internal Server Error","status":500}
```

```
2026/12/06 10:52:13 ERROR request method=GET path=/tasks/2 status=500 duration=303.75µs bytes=68 id=261d7fbf9e23a3bafd1f95b75740b14e err="disk is on fire"
```

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `titulo-duplicado` | `POST /tasks` `{"title":"Comprar café"}` | 409 | `netman.Conflict`; la causa no aparece en la respuesta |
| `renombrar-duplicado` | `PATCH /tasks/2` `{"title":"Instalar netman"}` | 409 | el mismo `saveError` |
| `borrar-pendiente` | `DELETE /tasks/3` | 409 | el problema propio: `type` y `title` propios |
| `completar` | `PATCH /tasks/3` `{"done":true}` | 200 | |
| `borrar` | `DELETE /tasks/3` | 204 | ahora sí |
| `ya-no-existe` | `GET /tasks/3` | 404 | |

**Errores frecuentes:**

- Devolver `fmt.Errorf(...)` esperando que el cliente vea el mensaje: es un
  500 sin detalles (ver arriba). Para el cliente, un `*netman.Problem`.
- Un `*netman.Problem` sin `Status` o con uno fuera de 400–599: se responde
  como 500.
- Poner datos internos en `Detail`: van en la causa, con `WithCause`.

---

## 07-servicios — Capas, repositorios y casos de uso

**Objetivo:** conectar las escrituras a casos de uso y las lecturas a un
repositorio de dominio. La regla de borrado pertenece a `domain.Task`.

**Cómo se obtuvo:** se prepararon las piezas dentro de la feature con
estos comandos y se completaron sus modelos, operaciones y mappers:

```sh
go tool netman new repository --source local tasks Task
go tool netman new usecase tasks CreateTask
go tool netman new usecase tasks UpdateTask
go tool netman new usecase tasks DeleteTask
```

- `domain/task.go` declara la entidad sin tags y `CheckDeletion`.
  `task_repository.go` define lo que necesitan el controller y los casos
  de uso. `errors.go` indica tarea inexistente, tarea pendiente o título
  duplicado sin depender de HTTP.
- `usecase/` contiene un `Execute` por escritura. Cada caso de uso recibe
  `domain.TaskRepository` y un input propio.
- `data/task_repository.go` enlaza la interfaz con `//newman:bind` y
  delega en `TaskLocalDataSource`. La fuente local singleton inicializa
  las tres tareas de ejemplo y convierte sus filas en entidades del dominio.
  Para borrar, el caso de uso llama a `Find`, comprueba `task.CheckDeletion()`
  y llama a `Remove`. Para actualizar, llama a `Find`, cambia los campos
  presentes en el input y guarda con `Update`.
- `api/tasks_controller.go` lee a través de `domain.TaskRepository` e
  invoca los casos de uso para escribir. `tasks_mapper.go` convierte los
  inputs y las respuestas. `problems.go` traduce los errores a Problem.
- El comando del repositorio añade `*Repository` y `*DataSource`. El
  primer caso de uso añade `*UseCase`. Los comandos dejan las reglas
  en el orden `*UseCase`, `*Repository`, `*DataSource`, `*Controller`.
  Newman crea los constructores e inyecta las dependencias.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | lectura directa a través del repositorio |
| `crear` | `POST /tasks` | 201 | escritura a través de un caso de uso |
| `duplicada` | `POST /tasks` con el mismo título | 409 | traducción del error en la API |
| `borrar-pendiente` | `DELETE /tasks/4` | 409 | el dominio pide completar la tarea |
| `una-tarea` | `GET /tasks/4` | 200 | lectura directa a través del repositorio |

**Errores frecuentes:**

- Si falta la regla de newman de una pieza, aparece NM401 por la
  dependencia que el contenedor no puede proveer.
- Un import de `api` a `data` emite NT401. El controller recibe la
  interfaz de `domain`; `//newman:bind` elige su implementación.
- Un tag `json` en `domain.Task` emite NT402. El contrato HTTP es el DTO.

---

## 08-guards — Guards

**Objetivo:** proteger las rutas que escriben con un guard.

**Archivos que cambian:**

- `newman.yaml`: se añade la regla `*Guard` con `packages: "example.com/tareas/internal/*/api"`.
- `internal/tasks/api/guard.go` (nuevo): `AuthGuard struct{}` con
  `Allow(ctx context.Context, r *http.Request) error`: lee
  `Authorization: Bearer <token>`; token ausente o desconocido →
  `netman.Unauthorized("send a valid token in the Authorization header")`;
  token de lector → `netman.Forbidden("a %s cannot change tasks", role)`.
  Tokens fijos en `roles`: `ana-token` (editor), `luis-token` (reader).
- `internal/tasks/api/tasks_controller.go`: `//netman:use AuthGuard` en `Create`, `Update` y
  `Delete` (no en `List` ni `Get`).
- `cmd/server/main_test.go`: `c.Header.Set("Authorization", "Bearer ana-token")` en las
  pruebas que escriben; `TestGuard` (401 y 403).

**Conceptos:** un guard es un módulo de newman (struct con sufijo `Guard`)
con `Allow(ctx, r) error` (`netman.Guard`); devuelve `nil` o el error con el
que responder; corre en el scope de la petición **antes de leer y validar
`In`** (sin token es 401 aunque el cuerpo sea inválido); `//netman:use` en el
método (o en el tipo del controller, para todas sus rutas); 401 (quién eres)
vs 403 (no puedes); `c.Header` del cliente va en cada petición.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | leer no usa el guard |
| `crear-sin-token` | `POST /tasks` | 401 | `netman.Unauthorized` |
| `token-desconocido` | `POST /tasks` + `Bearer otro-token` | 401 | |
| `lector` | `POST /tasks` + `Bearer luis-token` | 403 | `netman.Forbidden` |
| `guard-antes-de-validar` | `POST /tasks` `{"title":""}` sin token | 401 | el guard corre antes de validar (no es 422) |
| `editor` | `POST /tasks` + `Bearer ana-token` | 201 | |
| `completar` | `PATCH /tasks/4` + `Bearer ana-token` | 200 | |

**Errores frecuentes:**

- El guard sin su regla en `newman.yaml`. Real (una línea por ruta que lo usa):

  ```
  netman: AuthGuard is not a module of newman (NT302)
  	add a rule to newman.yaml, such as: structs: "*Guard", lifetime: auto (or "*Middleware")
  ```

- `Allow` con otra firma. Real, con `Allow(r *http.Request) error`:

  ```
  netman: AuthGuard has no method Allow(ctx context.Context, r *http.Request) error, of a guard, nor Wrap(next http.Handler) http.Handler, of a middleware (NT302)
  ```

- Un nombre mal escrito en `//netman:use`. Real, con `//netman:use AuthGaurd`:

  ```
  netman: //netman:use AuthGaurd: nothing named AuthGaurd in package api or in a package that this file imports (NT301)
  ```

---

## 09-middlewares — Middlewares

**Objetivo:** agregar cabeceras a las respuestas con middlewares de las dos
formas, y entender el orden.

**Archivos que cambian:**

- `newman.yaml`: se añade la regla `*Middleware` singleton con `packages: "example.com/tareas/internal/*/api"`.
- `internal/tasks/api/middleware.go` (nuevo): `NoStoreMiddleware struct{}` con
  `Wrap(next http.Handler) http.Handler` (pone `Cache-Control: no-store`), un
  módulo (`netman.Wrapper`); y `AllowAnyOrigin`, una función
  `func(http.Handler) http.Handler` (`netman.Middleware`) que pone
  `Access-Control-Allow-Origin: *`.
- `internal/tasks/api/tasks_controller.go`: `//netman:use NoStoreMiddleware` en el comentario del
  tipo `TasksController` (todas sus rutas); `//netman:use AllowAnyOrigin` en
  `List` y `Get`.
- `cmd/server/main_test.go`: `TestMiddlewares` envía peticiones al handler
  con `httptest.NewRecorder` para comprobar las cabeceras.

**Conceptos:** dos formas de middleware: módulo con `Wrap` o función (así
sirve cualquier middleware estándar de Go); un middleware envuelve la
petición entera, **antes de los guards** (el 401 también lleva
`Cache-Control`); el del controller va **por fuera** del de la ruta: `GET
/tasks` pasa por `NoStoreMiddleware`, luego `AllowAnyOrigin`, luego el
handler; un módulo middleware se construye una sola vez con el router: tiene
que ser singleton (NT303); los middlewares de un controller no envuelven
otras rutas ni el 404 del router.

**Peticiones grabadas:**

| id | petición | status | cabeceras que muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | `cache-control: no-store` y `access-control-allow-origin: *` |
| `una-tarea` | `GET /tasks/1` | 200 | las dos |
| `crear-sin-token` | `POST /tasks` | 401 | `cache-control` aunque el guard cortó |
| `crear` | `POST /tasks` + token | 201 | solo `cache-control` |
| `sin-ruta` | `GET /projects` | 404 | ninguna de las dos |

**Errores frecuentes:**

- Un middleware con `lifetime: auto` que depende de algo por petición.
  Por ejemplo, agregar un campo `r *http.Request` en `NoStoreMiddleware`
  y usar `auto` en la regla produce NT303:

  ```
  netman: middleware NoStoreMiddleware is scoped, but netman builds it once, with the router (NT303)
  	a middleware is a singleton: read what each request brings from the *http.Request in the handler that Wrap returns, not from fields
  	with lifetime auto, it is scoped when it depends on a scoped module or on a value of the request (context.Context or *http.Request); newman -inspect shows why
  ```

- Una función middleware sin exportar: el código generado, en el paquete de
  `main`, no puede nombrarla. Real, con `allowAnyOrigin`:

  ```
  netman: the generated code cannot name allowAnyOrigin, which is not exported (NT205)
  ```

- Olvidar el orden: middlewares (los del controller por fuera, los de la
  ruta por dentro), después guards, después `In` (binding y validación) y el
  handler.

---

## 10-configuracion — Configuración: NetmanConfig y prefijos

**Objetivo:** quitar la repetición de `/tasks` con un prefijo y configurar
el servidor desde el entorno.

**Archivos que cambian:**

- `internal/tasks/api/tasks_controller.go`: `//netman:prefix /tasks` sobre `TasksController`; las
  rutas pasan a `/` y `/{id}` (`//netman:get /` es `GET /tasks`). La API no
  cambia: `openapi.json` queda igual.
- `cmd/server/config.go` (nuevo, paquete `main`): `Settings{MaxBodyBytes int64}`;
  `NewSettingsSingleton() (*Settings, error)` lee `TAREAS_MAX_BODY_BYTES`
  (1 KiB si no está; un valor que no es número es un error y la app no
  arranca); `NetmanConfig(s *Settings) netman.Config` con `MaxBodyBytes` y
  `Middlewares: []netman.Middleware{securityHeaders}`; `securityHeaders` pone
  `X-Content-Type-Options: nosniff` y `X-Frame-Options: DENY`.
- `cmd/server/main_test.go`: `TestConfig`: el cliente usa la misma configuración (413
  con un cuerpo de 2 KiB) y `netmanConfig()` para servir con `httptest`.

**Conceptos:** `//netman:prefix` (sobre el tipo; puede tener wildcards);
`NetmanConfig` en el paquete de `main`, con módulos de newman como
parámetros, que tienen que ser singletons (el servidor se configura una vez);
el sufijo `Singleton` de un constructor lo hace módulo sin regla en
`newman.yaml`; lo que no se pone queda con el default (`Addr` sale de
`$PORT` o `:8080`, timeouts, apagado ordenado); `Middlewares` globales van por
fuera de los de cada controller y ruta, y envuelven también los 404 del
router; `MaxBodyBytes` → **413**; `newNetmanClient()` usa la misma
configuración salvo el logger.

**Salida real si el entorno es inválido** (`TAREAS_MAX_BODY_BYTES=mucho`):

```
2026/12/06 10:52:20 ERROR netman: configuring the server err="newman: main.NewSettingsSingleton: TAREAS_MAX_BODY_BYTES: strconv.ParseInt: parsing \"mucho\": invalid syntax"
```

(y termina con status 1).

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | con prefijo, la misma ruta; `x-frame-options` y `x-content-type-options` del middleware global |
| `una-tarea` | `GET /tasks/2` | 200 | `/{id}` bajo el prefijo |
| `cuerpo-grande` | `POST /tasks` con un título de 1100 letras | 413 | `the body is larger than 1024 bytes`, antes de validar |
| `crear` | `POST /tasks` | 201 | |
| `sin-ruta` | `GET /projects` | 404 | el middleware global envuelve el router entero |

**Errores frecuentes:**

- Un prefijo sin `/` inicial (o con `/` final). Real, con `//netman:prefix tasks`:

  ```
  netman: //netman:prefix takes one path that starts with / and does not end with /, as in //netman:prefix /users (NT101)
  ```

- Al hacer relativas las rutas, perder un wildcard. Real, con `Get` en
  `//netman:get /` en lugar de `//netman:get /{id}`:

  ```
  netman: field ID has path:"id", and route GET /tasks has no {id} (NT202)
  ```

- `NetmanConfig` con otra forma. Real, devolviendo `*netman.Config`:

  ```
  netman: NetmanConfig returns (*netman.Config); declare func NetmanConfig(modules...) netman.Config, or (netman.Config, error), whose parameters are singletons of newman (NT007)
  ```

---

## 11-pruebas — Pruebas con netmanClient

**Objetivo:** probar la API entera en memoria con el cliente generado, y
aislar cada prueba con su propio repositorio.

**Archivos que cambian:** las pruebas de `cmd/server/main_test.go` usan
el cliente generado con un repositorio aislado por prueba.

- `newEditor()`: un cliente con `c.Header.Set("Authorization", "Bearer ana-token")`.
- `problem(t, err, status)`: `errors.As(err, &p)` a `*netman.Problem` y
  compara el status.
- `newRepository(t)` crea una fuente local inicializada con
  `datasource.NewTaskLocalDataSource()` y la conecta con
  `data.NewTaskRepository(source)`. `newmanReplace(t).TaskRepositoryAsTaskRepository(repo)`
  reemplaza la interfaz que reciben el controller y los casos de uso
  durante la prueba.
- `TestList` (filtros, `Tags` en la query y `Limit` en la cabecera, 422 de
  `X-Limit`), `TestGet`, `TestCreate` (201 con id 4, 409, 422 con los tres
  pointers), `TestUpdateDelete` (409 con el `Type` propio, PATCH, 204, 404),
  `TestGuard` (401, 403), `TestConfig` (413), `TestHeaders` (con
  `httptest`, las cabeceras de los tres niveles de middleware).
- Pasa con `go test -count=3 -shuffle=on ./...`.

**Conceptos:** `netman_gen_test.go` (generado, `_test.go`: `httptest` no llega
al binario); `newNetmanClient()` con un método por ruta
(`TasksControllerCreate(api.CreateTaskIn) (api.Task, error)`), que arma la
petición como un cliente HTTP (valores cero no se mandan) y la sirve en
memoria con el router que sirve `netman.Run()`; un status de error vuelve como
`*netman.Problem` con `Status`, `Type`, `Detail` y `Errors`; `c.Header`;
`newmanReplace(t)` (de `newman_gen.go`) con un método por módulo; para ver
cabeceras, `httptest.NewRecorder()` con `netman.Handler(cfg, netmanHandler())`.

**Peticiones grabadas** (lo que mandan las pruebas):

| id | petición | status | qué muestra |
|---|---|---|---|
| `lista-del-cliente` | `GET /tasks?tag=netman&tag=go` + `X-Limit: 1` | 200 | lo que arma `TasksControllerList(ListTasksIn{Tags: ..., Limit: 1})` |
| `crear-invalida` | `POST /tasks` `{"title":"","priority":"urgent","tags":["casa",""]}` | 422 | los tres errores que compara `TestCreate` |
| `borrar-pendiente` | `DELETE /tasks/3` | 409 | el `type` que lee `TestUpdateDelete` |

**Errores frecuentes:**

- Nombrar una función de prueba con un nombre reservado. Real, con
  `func netmanEditor()` en `cmd/server/main_test.go`:

  ```
  netman: netmanEditor is reserved for code generated by netman; rename it (NT005)
  ```

- Usar `netman.Register` o `netman.App`, del código generado (NT014). Real,
  con `main` de 01-instalacion cambiado a `func main() {`,
  `netman.Register(netman.App{})` y `netman.Run()`, y
  `go run github.com/gucodero/netman/cmd/netman ./...` (exit 1):

  ```
  netman: netman.Register is for code generated by netman; delete this use (NT014)
  	netman_gen.go registers the application; main calls netman.Run()
  netman: netman.App is for code generated by netman; delete this use (NT014)
  	netman_gen.go registers the application; main calls netman.Run()
  ```

- Llamar a `serve()` en una prueba emite NT011. La siguiente prueba
  al final de `cmd/server/main_test.go` produce el error con
  `netman -check ./...` (exit 1):

  ```go
  func TestServe(t *testing.T) {
  	t.Setenv("TAREAS_MAX_BODY_BYTES", "mucho")
  	if code := serve(); code != 1 {
  		t.Errorf("serve: %d, want 1", code)
  	}
  }
  ```

  ```
  netman: serve() is no longer generated: netman_gen.go registers the application, and netman.Run() runs it (NT011)
  	to test routes, use newNetmanClient() or netmanHandler(); to test how the application starts, run the test binary as a subprocess that calls main(), as the README of netman shows in Pruebas: netmanClient
  	if AGENTS.md says that serve() is the entry point, replace that rule: main calls netman.Run()
  ```

- Probar el arranque llamando a `main()`: `netman.Run()` no devuelve. La
  página muestra `TestMain` y `TestStart`, que corren `main()` en un proceso
  hijo con `TAREAS_RUN_MAIN=1`, `PORT=0` y `TAREAS_MAX_BODY_BYTES=mucho`; no
  son parte de `cmd/server/main_test.go`. Real, agregados al final de `cmd/server/main_test.go` de
  este paso con los imports `bytes`, `context`, `os`, `os/exec` y `time`:
  `go test -run TestStart -v ./cmd/server` da `--- PASS: TestStart` y `ok`, y
  `netman -check ./...` sigue en 0.
- Compartir estado entre pruebas: sin `newmanReplace`, todas usan el mismo
  repositorio singleton, y el orden de las pruebas cambia los resultados.
- Buscar las cabeceras en lo que devuelve el cliente: devuelve `Out` o el
  problema; para cabeceras, `httptest`.

---

## 12-openapi — OpenAPI

**Objetivo:** describir la API en `openapi.json`, servirlo y mantenerlo al
día.

**Archivos que cambian:**

- `cmd/server/main.go`: el comentario del paquete pasa a ser la descripción de la API
  (en español) y agrega `//netman:title Tareas API`,
  `//netman:version 1.0.0` y `//netman:openapi /openapi.json`.
- `internal/tasks/api/tasks_controller.go`: los comentarios de los handlers se reescriben para la
  documentación: la primera oración es el `summary` y el comentario entero
  la `description` (por ejemplo `List devuelve las tareas pendientes,
  ordenadas por id.` y un párrafo sobre `?done`, `?tag` y `X-Limit`). netman
  no quita el nombre del método del comentario.
- `cmd/server/main_test.go`: `TestOpenAPI` compara `GET /openapi.json` con el archivo.
- Generados: `openapi.json` (info nueva, descripciones) y `netman_gen.go`
  (sirve el archivo como constante).

**Conceptos:** OpenAPI 3.1 versionado en el repo, marcado con
`"x-generator": "netman"`; `info` del comentario del paquete de `main` (sin
`//netman:title` el título es el último elemento de la ruta del paquete; sin
`//netman:version`, `0.0.0`); `operationId` = `ControllerMétodo`
(`TasksControllerList`), tag = controller sin `Controller` (`Tasks`); un
esquema por struct con nombre (`Task`, `CreateTaskBody`, `UpdateTaskBody`,
`Problem`); reglas de tagman → JSON Schema (`required` → `required` +
`minLength: 1`; `max=100` → `maxLength`; `oneof` → `enum`; `dive` →
`items`; `omitempty` → `anyOf` con el valor vacío); las respuestas de error
usan `Problem`; el archivo servido pasa por los middlewares de
`NetmanConfig`; `netman -check` en CI falla si quedó desactualizado.

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `openapi` | `GET /openapi.json` | 200 | el documento entero (≈15 KB), igual al del repo |
| `listar` | `GET /tasks` | 200 | la operación `TasksControllerList` |
| `crear-invalida` | `POST /tasks` `{"title":""}` + token | 422 | la regla que el esquema describe como `required`/`minLength: 1` |

**Errores frecuentes:**

- Servir el archivo en una ruta que ya existe. Real, con
  `//netman:openapi /tasks`:

  ```
  netman: //netman:openapi /tasks conflicts with a route: GET /tasks matches the same requests as GET /tasks (NT103)
  	openapi.json is served at GET /tasks; choose another path
  ```

- Editar `openapi.json` a mano: es de netman; se cambia el código y se
  genera. Un `openapi.json` que netman no generó en ese lugar es NT009.
- Cambiar un handler sin generar: `-check` lo detecta (ver el paso 13).

---

## 13-produccion — A producción

**Objetivo:** compilar el binario, configurarlo con variables de entorno,
verificar en CI y saber actualizar netman.

**Comandos para preparar la feature**, desde la raíz de la app del paso 12:

```sh
go tool netman new feature health
go tool netman new controller health Health
```

Se completan el controller y el DTO con el endpoint de salud. Se traducen
los cinco `doc.go` y se retiran a mano `api/health_mapper.go`,
`api/problems.go` y `domain/errors.go`. El handler devuelve su DTO sin
transformaciones ni errores de dominio. La regla `*Controller` del paso
anterior ya cubre la feature.

**Archivos que cambian:**

- `internal/health/api/health_controller.go` y `health_dto.go` (nueva feature): `HealthController` con
  `//netman:get /healthz` que responde `{"status":"ok"}`, para un balanceador
  o Kubernetes. Muestra un segundo controller en otro paquete: la regla
  `*Controller` lo registra sin tocar nada más.
- `cmd/server/config.go`: `Settings.LogJSON`, de `TAREAS_LOG` (`text` por defecto,
  `json`, otro valor es un error); con JSON, `NetmanConfig` pone
  `Logger: slog.New(slog.NewJSONHandler(os.Stderr, nil))`.
- `.github/workflows/ci.yml` (nuevo): el CI de la app, para su repositorio
  (`gofmt -l .`, `netman -check ./...`, `go vet ./...`, `go test ./...`).
  En este repositorio no corre: GitHub solo lee `.github/workflows` de la
  raíz.
- `cmd/server/main_test.go`: `TestHealth`.

**Conceptos:** `go build -o tareas ./cmd/server` (los archivos generados están en el
repo: compilar no necesita generar); `PORT` (o `Addr` en `NetmanConfig`);
apagado ordenado con SIGTERM (10 s por defecto, `ShutdownTimeout`); logs
JSON con `slog`; `netman -check ./...` en CI; actualizar:
`go get github.com/gucodero/netman@latest`, `go generate ./...`,
`go test ./...` (no subir newman ni tagman por su cuenta; los generados van
en el mismo commit que `go.mod`; leer el CHANGELOG); `-json` e `-inspect`
para CI y agentes; `-explain`.

**Salidas reales:**

```sh
go build -o tareas ./cmd/server
TAREAS_LOG=json PORT=9090 ./tareas
```

```
{"time":"2026-12-06T10:52:20.547403-05:00","level":"INFO","msg":"netman: listening","addr":"[::]:9090"}
{"time":"2026-12-06T10:52:21.307903-05:00","level":"INFO","msg":"request","method":"GET","path":"/healthz","status":200,"duration":193625,"bytes":16,"id":"3d616101f9593465d8c27de01988d1c9"}
```

Sin `TAREAS_LOG`:

```
2026/12/06 10:52:23 INFO netman: listening addr=[::]:9091
2026/12/06 10:52:24 INFO request method=GET path=/healthz status=200 duration=96.458µs bytes=16 id=e1d421961e59cf98bba6390d08369302
```

`netman -check ./...` informa los generados desactualizados y sale con
código 1. Al cambiar la ruta de `Check` a `/health` sin regenerar, la
salida es la siguiente.

```
netman: cmd/server/netman_gen.go is out-of-date; run go generate
netman: cmd/server/openapi.json is out-of-date; run go generate
netman: cmd/server/netman_gen_test.go is out-of-date; run go generate
```

Si faltan los cinco generados de `cmd/server`,
`go build -o tareas ./cmd/server` compila y `PORT=0 ./tareas` sale con
código 1.

```
2026/12/07 00:29:41 ERROR netman: no application is registered: netman_gen.go is missing or was generated by another version of netman; run go generate ./... in the package of main
```

En el mismo caso, `netman -check ./...` sale con código 1.

```
netman: cmd/server/newman_gen.go is missing; run go generate
netman: cmd/server/netman_gen.go is missing; run go generate
netman: cmd/server/openapi.json is missing; run go generate
netman: cmd/server/netman_gen_test.go is missing; run go generate
netman: cmd/server/netman_scope_gen.go is missing; run go generate
```

Desde la raíz, `go tool netman -json -check ./...` lista el estado de cada
generado. Una app al día da `"ok": true`, `"diagnostics": []` y todos los
archivos con `"status": "up-to-date"`. Sus rutas de archivo son absolutas.

`go tool netman -inspect -check ./...` añade `program` con `package`,
`routes`, `api`, `server`, `newman` y `tagman`. En este paso, las rutas son
`GET /healthz`, `GET /tasks`, `GET /tasks/{id}`, `POST /tasks` (201),
`PATCH /tasks/{id}` y `DELETE /tasks/{id}` (204). La configuración apunta
a `NetmanConfig` en `cmd/server/config.go`. `api` describe «Tareas API»,
versión `1.0.0`, con el documento servido en `/openapi.json`.

`netman -explain NT201`:

```
NT201 (error): Campo de In sin origen, con varios o mal escrito
https://github.com/gucodero/netman/blob/main/README.md#diagnósticos
```

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `salud` | `GET /healthz` | 200 | `{"status":"ok"}`, con las cabeceras del middleware global |
| `listar` | `GET /tasks` | 200 | el binario sirve en el `PORT` que le da el entorno |
| `crear` | `POST /tasks` + token | 201 | |

**Errores frecuentes:**

- No versionar los archivos generados, o no regenerarlos: `-check` en CI
  falla (salida de arriba).
- Subir newman o tagman por su cuenta: netman se prueba con las versiones de
  su `go.mod`; se sube netman y se genera.
- Fijar `Addr` en `NetmanConfig` y que la plataforma no pueda elegir el
  puerto con `PORT`.

## 14-mcp-propio — MCP propio

Continúa la app de tareas del paso 13. Crea el comando con
`netman mcp init ./cmd/mcp` y marca `TasksController.List` con `//netman:mcp`.
El hook en `cmd/mcp/mcp.go` limita la demo a `tasks_list`, exige el token
`tutorial-demo` y escucha en `127.0.0.1:8081` por defecto.

- Generar con `go generate ./...` y comprobar ambos destinos con
  `go tool netman -check ./...` y `go tool netman mcp generate -check ./cmd/mcp`.
- Arrancar con `go run ./cmd/mcp`, con `cmd/server` apagado. La llamada
  `tools/call` para `tasks_list` con `{}` devuelve las dos tareas pendientes
  de ejemplo. Sin el token, el montaje responde HTTP 401.
- `requests.json` graba ambas peticiones contra el MCP propio. La prueba de
  `cmd/mcp` ejecuta las mismas peticiones sin abrir puertos.
