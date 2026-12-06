# Pasos del tutorial: guía para quien escribe la prosa

Cada directorio `NN-slug/` es una app completa e independiente: la API de
tareas tal como queda al terminar ese paso. Las apps son la fuente de verdad
del tutorial: la prosa cita su código, sus diffs y sus grabaciones, no
inventa otro. Todo lo que aparece aquí (salidas de `netman`, respuestas,
logs, diagnósticos) se obtuvo ejecutándolo.

## Cómo está armado

- **Módulo** `example.com/tareas` en cada paso. `go.mod` tiene la línea
  `tool github.com/gucodero/netman/cmd/netman` que escribe `netman init` y,
  además, `replace github.com/gucodero/netman => ../../..`: la guía usa el
  netman de este repositorio, así que siempre muestra el actual. **En la
  prosa no aparece el `replace`**: la app del lector requiere el netman
  publicado, como la deja `netman init`. Los pasos usan `netman.Run()`, que
  todavía no está publicado: su `go.mod` sigue requiriendo v0.4.1 (la última
  publicada, que el `replace` cambia por este repositorio), y hasta que salga
  la versión que lo trae, `netman init` con `@latest` escribe el `main.go` de
  v0.4.1 (`NewmanScope` y `os.Exit(serve())`). La línea `go` es `1.26.0` (la
  de netman); `netman init` escribe la versión del Go del lector (por ejemplo
  `go 1.26.4`).
- **Archivos generados incluidos** y al día: `tagman_gen.go`, `newman_gen.go`,
  `newman_structs_gen.go`, `netman_gen.go`, `netman_gen_test.go`,
  `netman_scope_gen.go`, `openapi.json`. No se editan: se cambia el código y
  se corre `go generate ./...` desde el directorio del paso.
- **`requests.json`** de cada paso: las peticiones que se graban, en orden.
  `node site/scripts/record.mjs [paso...]` compila la app, la arranca con
  `PORT` en un puerto libre, las ejecuta contra un servidor recién arrancado
  (un POST deja estado para las siguientes) y escribe
  `site/src/data/recordings/<paso>.json`, que lee `RequestPlayground`. Con
  `--check` no escribe y falla si alguna grabación no está al día. De las
  cabeceras de respuesta quita `date`, `x-request-id`, `content-length` y
  las de la conexión (`transfer-encoding`, `connection`, `keep-alive`).
- **`bash site/scripts/verify-tutorial.sh [paso...]`**: por paso, `gofmt -l .`
  vacío, `netman -check ./...`, `go vet ./...` y `go test ./...`; al final
  `record.mjs --check` (si hay node). Es lo que corre CI.
- Para ver la historia de un paso: `git diff --no-index site/tutorial/06-errores site/tutorial/07-servicios`
  (los `*_gen*.go` y `openapi.json` cambian en casi todos: en la prosa
  conviene mostrar solo el código escrito a mano).

## La app y su modelo

Una API de tareas que crece paso a paso. Desde el paso 2 el recurso es:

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
paso 7 del repositorio), siempre con los mismos ids:

| id | title | done | priority | tags |
|---|---|---|---|---|
| 1 | Instalar netman | true | high | netman |
| 2 | Escribir el primer controller | false | normal | netman, go |
| 3 | Comprar café | false | low | casa |

La primera tarea creada en una corrida tiene el id 4.

Decisiones que la prosa debe explicar:

- **El paquete `hello` de `netman init` desaparece en el paso 2.** Era el
  ejemplo de init; lo reemplaza el paquete `tasks`, y `main_test.go` pasa a
  probar las tareas. `AGENTS.md` de init se queda igual en todos los pasos.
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
  como en el README de netman. Los comentarios de `main.go` que escribió
  init quedan en inglés.

## Resumen de pasos

| Paso | Rutas | Archivos escritos a mano |
|---|---|---|
| 01 | `GET /hello/{name}` | los de `netman init` |
| 02 | `GET /tasks` | `tasks/tasks.go`, `main_test.go` (se borra `hello/`) |
| 03 | + `GET /tasks/{id}` | `tasks/tasks.go`, `main_test.go` |
| 04 | + `POST /tasks`, `PATCH /tasks/{id}`, `DELETE /tasks/{id}` | `tasks/tasks.go`, `main_test.go` |
| 05 | igual | `tasks/tasks.go` (tags `validate`), `main_test.go` |
| 06 | igual | `tasks/tasks.go`, `main_test.go` |
| 07 | igual | `tasks/tasks.go`, `tasks/service.go`, `tasks/repository.go`, `newman.yaml` |
| 08 | igual | `tasks/guard.go`, `tasks/tasks.go`, `newman.yaml`, `main_test.go` |
| 09 | igual | `tasks/middleware.go`, `tasks/tasks.go`, `newman.yaml`, `main_test.go` |
| 10 | igual | `config.go`, `tasks/tasks.go` (prefix), `main_test.go` |
| 11 | igual | `main_test.go` (reescrito) |
| 12 | + `GET /openapi.json` | `main.go`, `tasks/tasks.go` (comentarios), `main_test.go` |
| 13 | + `GET /healthz` | `health/health.go`, `config.go`, `.github/workflows/ci.yml`, `main_test.go` |

---

## 01-instalacion — Instalación y primer proyecto

**Objetivo:** crear la app con `netman init`, entender qué escribe, servirla
con `netman dev` y hacer la primera petición.

**Cómo se obtuvo:** con el netman de este repositorio (`go build -o netman
./cmd/netman` desde la raíz), en un directorio temporal con un `go.mod` que ya
tenía `module example.com/tareas`, `go 1.26.0` y el `replace` al repositorio,
`netman init example.com/tareas`; los archivos se copiaron al paso, con el
`go.mod` del paso (`require github.com/gucodero/netman v0.4.1` y el `replace`
a `../../..`), y se corrió `go generate ./...`. `go.sum` es el mismo que
escribe init. Sin el `replace`, en un directorio vacío, init requiere netman
`@latest`, que todavía es v0.4.1 (sin `netman.Run`), y falla al generar con
`main.go:8:22: tagman: undefined: netman.Run (TM001)`, deshaciendo lo que
escribió: por eso el `go.mod` previo.

**Comandos del lector:**

```sh
mkdir tareas && cd tareas
go run github.com/gucodero/netman/cmd/netman@latest init example.com/tareas
go run github.com/gucodero/netman/cmd/netman dev
curl localhost:8080/hello/world
```

**Salida real de `netman init`** (el netman de este repositorio, en el
directorio de la app):

```
netman: written go.mod of example.com/tareas
netman: required github.com/gucodero/netman@latest github.com/gucodero/newman@v0.7.0 github.com/gucodero/tagman@v0.3.0
netman: declared the tool github.com/gucodero/netman/cmd/netman
netman: written AGENTS.md
netman: written hello/hello.go
netman: written main.go
netman: written main_test.go
netman: written newman.yaml
netman: generated the code
netman: tidied go.mod

Ready. Serve it with

	go run github.com/gucodero/netman/cmd/netman dev

and try curl localhost:8080/hello/world
```

La primera línea sale del intento en un directorio vacío (con el `go.mod`
previo no se escribe); las demás, de la corrida que terminó. Con un netman
publicado, la segunda línea lleva la versión de ese netman en lugar de
`@latest` (con v0.4.1 era `github.com/gucodero/netman@v0.4.1`): init pide
`@latest` solo cuando el netman que corre se compiló en su repositorio sin
una versión que `go get` encuentre.

**Estructura generada:**

```
tareas/
├── AGENTS.md               instrucciones para agentes (comandos y reglas)
├── go.mod                  con la línea tool del generador
├── go.sum
├── main.go                 el //go:generate y main → netman.Run()
├── main_test.go            prueba la ruta con el cliente generado
├── newman.yaml             regla *Controller activa; las demás comentadas
├── hello/
│   ├── hello.go            HelloController con GET /hello/{name}
│   ├── newman_structs_gen.go   generado: NewHelloController
│   └── tagman_gen.go           generado: Validate() de GreetIn
├── newman_gen.go           generado: el contenedor de newman
├── netman_gen.go           generado: el init que registra la app, el router y una función por ruta
├── netman_gen_test.go      generado: netmanClient para las pruebas
├── netman_scope_gen.go     generado: NewmanScope, lo que trae cada petición
└── openapi.json            generado: OpenAPI 3.1
```

`main.go` entero:

```go
// Command tareas is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
```

`main` compila antes de generar: solo llama a `netman.Run()`, que corre lo
que `netman_gen.go` registra en su `init` con `netman.Register`. Sin los
archivos generados, el binario sale con 1 y
`netman: no application is registered`. `netman_gen.go` sigue declarando
`serve()`, marcado `// Deprecated:`; la app no lo usa. `netman_scope_gen.go`:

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
reescribe `hello/tagman_gen.go` y `openapi.json`.) Lo de los cuerpos vale
fuera del paquete `main`: en `main.go` netman lee también los cuerpos (la
llamada a `netman.Run`), y cualquier cambio genera.

**Conceptos:** `netman init`; la línea `tool` de `go.mod`; `//go:generate`
corre tagman, newman y netman; `main` es `func main() { netman.Run() }` y
compila antes de generar; netman genera en el paquete `main` que llama a
`netman.Run` y declara ahí `NewmanScope` (lo que trae cada petición: su
`context.Context` y su `*http.Request`), en `netman_scope_gen.go`;
`netman_gen.go` registra la app; `newman.yaml` y NM603; `netman dev` (socket
abierto, recarga, genera solo si hace falta); la primera ruta con `path`,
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
  ejemplo desde `hello/`: netman no sabe dónde generar. Real, con
  `go run github.com/gucodero/netman/cmd/netman ./...` en `hello/` (exit 1):

  ```
  netman: no package main among the analyzed packages calls netman.Run; netman generates the application in the one that does (NT012)
  	write main as: func main() { netman.Run() }
  	if main calls os.Exit(serve()), replace it with netman.Run()
  	netman ./... analyzes the packages below the current directory: run it from the directory of main or from the root of the module
  ```

- Escribir `main` como en netman v0.4.1 (un ejemplo viejo, o lo que escribe
  `netman init` v0.4.1). Con `func main() { os.Exit(serve()) }` y sin
  `NewmanScope`, es el mismo NT012 de arriba, idéntico (real). Con el
  `main.go` viejo completo (`NewmanScope` y `os.Exit(serve())`) genera, con
  dos avisos (real, con `go run github.com/gucodero/netman/cmd/netman ./...`
  en este paso, exit 0):

  ```
  main.go:14:6: netman: warning: NewmanScope is declared by netman, in netman_scope_gen.go; delete this one (NT010)
  	each request brings its context.Context and *http.Request; netman begins the scope of newman with them
  	if AGENTS.md says to keep NewmanScope, replace that rule: netman declares NewmanScope in netman_scope_gen.go
  	a later version of netman rejects it
  main.go:16:23: netman: warning: serve() is deprecated: netman_gen.go registers the application, and netman.Run() runs it (NT011)
  	write main as: func main() { netman.Run() }
  	if AGENTS.md says that serve() is the entry point, replace that rule: main calls netman.Run()
  netman: removed netman_scope_gen.go
  ```

  Con `go generate ./...` en este paso, a esas líneas les sigue un error de
  `go generate`, exit 1: netman borra `netman_scope_gen.go` mientras
  `go generate` todavía recorre los archivos del paquete (real; la ruta es
  absoluta). Un segundo `go generate ./...` imprime solo los dos avisos y
  termina con 0:

  ```
  generate: open …/tareas/netman_scope_gen.go: no such file or directory
  ```

  Una app de v0.4.1 de verdad (el `main.go`, `netman_gen.go` y
  `netman_gen_test.go` de este paso antes de `netman.Run()`, sin
  `netman_scope_gen.go`) no tiene ese archivo: `netman -check ./...` da los
  dos avisos y `netman_gen.go is out-of-date` y `netman_gen_test.go is
  out-of-date` (exit 1), y `go generate ./...` da los dos avisos,
  `netman: written netman_gen.go` y `netman: written netman_gen_test.go`
  (exit 0), sin escribir `netman_scope_gen.go` (real).

  Con un `NewmanScope` propio, netman usa ese y borra su
  `netman_scope_gen.go`. Si además tiene otros parámetros, al mismo NT010
  (en `main.go:12:6`) le sigue el error NT003 (real, con
  `func NewmanScope(ctx context.Context) {}` y `netman.Run()`):

  ```
  main.go:12:6: netman: NewmanScope must have the parameters (ctx context.Context, r *http.Request), in that order; it has (context.Context) (NT003)
  	netman begins a scope per request with newmanBeginScope(r.Context(), r)
  ```

- `netman dev` en Windows termina con un error (funciona en macOS, Linux y WSL).

---

## 02-controller — Tu primer controller

**Objetivo:** escribir un controller propio con una ruta que lista tareas.

**Archivos que cambian:**

- Se borra `hello/` (el ejemplo de init).
- `tasks/tasks.go` (nuevo): `Task`; `TasksController` con tres campos
  `newman:"-"` (`mu sync.Mutex`, `tasks map[int64]Task`, `next int64`);
  `Init()` que deja las tres tareas; `List` con `//netman:get /tasks`,
  `in struct{}` y `Out []Task`, ordenado por id.
- `main_test.go`: `TestList` con `c.TasksControllerList(struct{}{})`.
- `go.mod`: tagman pasa a `// indirect` (ningún paquete tiene tags
  `validate`; vuelve a ser directo en el paso 5). Lo hace `go mod tidy`.
- Generados: `tasks/newman_structs_gen.go` (`NewTasksController`, que llama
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
  tasks/tasks.go:24:2: newman: no provider for sync.Mutex, required by parameter mu of tasks.NewTasksController (NM401)
  	declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns sync.Mutex, or make it a module with a rule of newman.yaml
  ```

- Un handler con otra firma. Real, con `List(ctx context.Context) ([]Task, error)`:

  ```
  tasks/tasks.go:48:27: netman: handler List must take (ctx context.Context, in In) (NT104)
  	a handler is func (c *Controller) Name(ctx context.Context, in In) (Out, error), with In a struct, struct{} if it reads nothing
  ```

- Agregar o cambiar una ruta y no correr `go generate ./...`: la ruta no
  existe hasta generar (con `netman dev` se genera solo).

---

## 03-parametros — Parámetros de la petición

**Objetivo:** leer el path, la query y las cabeceras con tags en `In`.

**Archivos que cambian:**

- `tasks/tasks.go`: `ListTasksIn` con `Done bool query:"done"`,
  `Tags []string query:"tag"` y `Limit int header:"X-Limit"`; `List` filtra
  por estado y etiquetas (`hasAll`) y corta en `Limit`; `GetTaskIn` con
  `ID int64 path:"id"` y `Get` con `//netman:get /tasks/{id}` que devuelve
  `netman.NotFound("task %d does not exist", id)`. Importa netman.
- `main_test.go`: `TestList` con filtros y `TestGet` con el 404 como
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
  tasks/tasks.go:52:2: netman: field Search has no source; tag it with path, query, header or cookie, or name it Body for the JSON of the body (NT201)
  ```

- Una ruta con `{id}` sin su campo `path:"id"`. Real, con `ID int64 query:"id"`:

  ```
  tasks/tasks.go:93:27: netman: route GET /tasks/{id} has {id}, and no field of tasks.GetTaskIn has path:"id" (NT202)
  ```

- Esperar que `?done` ausente sea "todas": un bool ausente es `false`.

---

## 04-cuerpo — Cuerpo JSON y status

**Objetivo:** crear, cambiar y borrar tareas con un cuerpo JSON y el status
correcto.

**Archivos que cambian:**

- `tasks/tasks.go`: `CreateTaskIn{Body CreateTaskBody}` y `Create` con
  `//netman:post /tasks` y `//netman:status 201` (prioridad `"normal"` si no
  viene); `UpdateTaskIn{ID path, Body UpdateTaskBody}` con punteros
  (`*string`, `*bool`) para un PATCH parcial, `//netman:patch /tasks/{id}`;
  `DeleteTaskIn{ID path}` y `Delete` con `//netman:delete /tasks/{id}`,
  `//netman:status 204` y `Out struct{}`.
- `main_test.go`: `TestCreateUpdateDelete`.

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
  tasks/tasks.go:172:2: netman: DELETE requests have no body; read the field from path, query or header (NT204)
  ```

- Un 204 que devuelve algo. Real, con `Delete` que devuelve `(Task, error)`:

  ```
  tasks/tasks.go:179:27: netman: a 204 response has no body: Delete must return (struct{}, error) (NT106)
  ```

- Usar `//netman:status` para un error. Real, con `//netman:status 404`:

  ```
  tasks/tasks.go:178:1: netman: //netman:status takes one status of success, from 200 to 299, as in //netman:status 201 (NT106)
  	errors set their status with a problem: return netman.NotFound(...)
  ```

---

## 05-validacion — Validación con tagman

**Objetivo:** declarar qué valores acepta la API con tags `validate` y ver
el 422.

**Archivos que cambian:**

- `tasks/tasks.go`, solo tags:
  - `ListTasksIn.Limit`: `validate:"min=0,max=50"` (una cabecera).
  - `GetTaskIn.ID`, `UpdateTaskIn.ID`, `DeleteTaskIn.ID`: `validate:"min=1"`.
  - `CreateTaskBody`: `Title` `required,max=100`; `Priority`
    `omitempty,oneof=low normal high`; `Tags` `max=5,dive,required,max=20`.
  - `UpdateTaskBody` (punteros): `Title` `min=1,max=100`; `Priority`
    `oneof=low normal high`: valen para lo que apuntan, si viene.
- `main_test.go`: `TestValidation` (3 errores, el tercero en `#/tags/1`).
- `go.mod`: tagman vuelve a ser dependencia directa (`go mod tidy`).
- Generado nuevo: `tasks/tagman_gen.go` (los `Validate()`).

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
  tasks/tasks.go:112:2: tagman: field Title of CreateTaskBody: unknown rule requird (TM201)
  	did you mean required?
  ```

- `dive` al final, sin las reglas de los elementos. Real, con
  `validate:"max=5,required,max=20,dive"`:

  ```
  tasks/tasks.go:114:2: tagman: field Tags of CreateTaskBody: invalid tag validate:"max=5,required,max=20,dive": dive must be followed by the rules of the elements (TM205)
  ```

- Poner `required` en un `bool` o en un número esperando "que venga": para
  tagman `required` es "distinto del valor cero".

---

## 06-errores — Errores con RFC 9457

**Objetivo:** responder errores claros: los de netman, uno propio, y
esconder los inesperados.

**Archivos que cambian:**

- `tasks/tasks.go`:
  - `save(t)`: guarda si ninguna otra tarea tiene el mismo título; si no,
    `fmt.Errorf("task %d has title %q: %w", other.ID, t.Title, errTitleTaken)`.
    Lo usan `Create` y `Update`.
  - `saveError(err, title)`: `errTitleTaken` →
    `netman.Conflict("a task titled %q already exists", title).WithCause(err)`;
    cualquier otro error se devuelve tal cual (500 sin detalles).
  - `taskNotDone(id)`: un `*netman.Problem` propio con `Status: 409`,
    `Type: "https://example.com/problems/task-not-done"`,
    `Title: "Task not done"` y `Detail`. `Delete` lo devuelve si la tarea
    no está completada.
- `main_test.go`: `TestConflicts` (409 y el `Type` propio).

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

## 07-servicios — Services, repositories e inyección

**Objetivo:** separar el controller (HTTP), el service (reglas) y el
repository (datos), y dejar que newman los conecte.

**Archivos que cambian:**

- `newman.yaml`: se descomentan las reglas `*Service` y `*Repository`.
- `tasks/repository.go` (nuevo): `TasksRepository` con `mu`, `tasks` y
  `next` `newman:"-"`; `Init()` con las tareas de ejemplo; `List`, `Find`,
  `Insert` (asigna el id), `Save`, `Remove`; `errTitleTaken` como un índice
  único de una base de datos.
- `tasks/service.go` (nuevo): `TasksService{repo *TasksRepository}` con
  `List` (filtros), `Get`, `Create` (prioridad por defecto), `Update`,
  `Delete` (solo completadas); `saveError` y `taskNotDone` se mudan aquí.
- `tasks/tasks.go`: `TasksController{tasks *TasksService}`; cada handler es
  una línea que llama al service. Los tipos `In` y los tags no cambian.
- Generado: `tasks/newman_structs_gen.go` con
  `NewTasksController(tasks *TasksService)`,
  `NewTasksService(repo *TasksRepository)` y `NewTasksRepository()` (que
  llama a `Init`).

**Conceptos:** módulos desde structs: el sufijo y la regla de `newman.yaml`
los registran; cada campo es una dependencia (por tipo) salvo `newman:"-"`;
newman escribe los constructores y el contenedor al generar (sin
reflection); `lifetime: auto`: los tres son singletons porque ninguno
depende de algo por petición (con un módulo `Scoped`, como uno que lee
`*http.Request`, serían uno por petición); el estado vive ahora en el
repositorio; la API no cambia (mismas respuestas).

**Peticiones grabadas:**

| id | petición | status | qué muestra |
|---|---|---|---|
| `listar` | `GET /tasks` | 200 | la misma respuesta que antes |
| `crear` | `POST /tasks` `{"title":"Separar en capas",...}` | 201 | controller → service → repository |
| `duplicada` | `POST /tasks` `{"title":"Separar en capas"}` | 409 | el error del repositorio, traducido por el service |
| `borrar-pendiente` | `DELETE /tasks/4` | 409 | la regla vive en el service |
| `una-tarea` | `GET /tasks/4` | 200 | |

**Errores frecuentes:**

- Un tipo sin su regla en `newman.yaml`. Real, sin la regla `*Service`:

  ```
  tasks/tasks.go:19:2: newman: no provider for *tasks.TasksService, required by parameter tasks of tasks.NewTasksController (NM401)
  	declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns *tasks.TasksService, or make it a module with a rule of newman.yaml
  ```

- Descomentar una regla antes de tener un tipo de su clase (aviso; genera
  igual). Real, con la regla `*Guard` descomentada en este paso:

  ```
  newman.yaml:12:5: newman: warning: rule structs: "*Guard" of newman.yaml matches no type of the scanned packages (NM603)
  ```

- Una dependencia circular. Real, con un campo `svc *TasksService` en el
  repositorio:

  ```
  tasks/service.go:15:6: newman: circular dependency detected (NM405)
  	   *tasks.TasksService (tasks.NewTasksService, singleton)
  	-> *tasks.TasksRepository (tasks.NewTasksRepository, singleton)
  	-> *tasks.TasksService (tasks.NewTasksService, singleton)
  ```

---

## 08-guards — Guards

**Objetivo:** proteger las rutas que escriben con un guard.

**Archivos que cambian:**

- `newman.yaml`: se descomenta la regla `*Guard`.
- `tasks/guard.go` (nuevo): `AuthGuard struct{}` con
  `Allow(ctx context.Context, r *http.Request) error`: lee
  `Authorization: Bearer <token>`; token ausente o desconocido →
  `netman.Unauthorized("send a valid token in the Authorization header")`;
  token de lector → `netman.Forbidden("a %s cannot change tasks", role)`.
  Tokens fijos en `roles`: `ana-token` (editor), `luis-token` (reader).
- `tasks/tasks.go`: `//netman:use AuthGuard` en `Create`, `Update` y
  `Delete` (no en `List` ni `Get`).
- `main_test.go`: `c.Header.Set("Authorization", "Bearer ana-token")` en las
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
  tasks/tasks.go:67:1: netman: AuthGuard is not a module of newman (NT302)
  	add a rule to newman.yaml, such as: structs: "*Guard", lifetime: auto (or "*Middleware")
  ```

- `Allow` con otra firma. Real, con `Allow(r *http.Request) error`:

  ```
  tasks/tasks.go:67:1: netman: AuthGuard has no method Allow(ctx context.Context, r *http.Request) error, of a guard, nor Wrap(next http.Handler) http.Handler, of a middleware (NT302)
  ```

- Un nombre mal escrito en `//netman:use`. Real, con `//netman:use AuthGaurd`:

  ```
  tasks/tasks.go:67:1: netman: //netman:use AuthGaurd: nothing named AuthGaurd in package tasks or in a package that this file imports (NT301)
  ```

---

## 09-middlewares — Middlewares

**Objetivo:** agregar cabeceras a las respuestas con middlewares de las dos
formas, y entender el orden.

**Archivos que cambian:**

- `newman.yaml`: se descomenta la regla `*Middleware`.
- `tasks/middleware.go` (nuevo): `NoStoreMiddleware struct{}` con
  `Wrap(next http.Handler) http.Handler` (pone `Cache-Control: no-store`), un
  módulo (`netman.Wrapper`); y `AllowAnyOrigin`, una función
  `func(http.Handler) http.Handler` (`netman.Middleware`) que pone
  `Access-Control-Allow-Origin: *`.
- `tasks/tasks.go`: `//netman:use NoStoreMiddleware` en el comentario del
  tipo `TasksController` (todas sus rutas); `//netman:use AllowAnyOrigin` en
  `List` y `Get`.
- `main_test.go`: `TestMiddlewares` con `httptest.NewServer(netman.Handler(netman.Config{}, netmanHandler()))`,
  porque el cliente no devuelve las cabeceras.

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

- Un middleware que depende de algo por petición. Real, con un campo
  `r *http.Request` en `NoStoreMiddleware`:

  ```
  tasks/tasks.go:19:1: netman: middleware NoStoreMiddleware is scoped, but netman builds it once, with the router (NT303)
  	a middleware is a singleton: read what each request brings from the *http.Request in the handler that Wrap returns, not from fields
  	with lifetime auto, it is scoped when it depends on a scoped module or on a value of the request (context.Context or *http.Request); newman -inspect shows why
  ```

- Una función middleware sin exportar: el código generado, en el paquete de
  `main`, no puede nombrarla. Real, con `allowAnyOrigin`:

  ```
  tasks/tasks.go:36:1: netman: the generated code cannot name allowAnyOrigin, which is not exported (NT205)
  ```

- Olvidar el orden: middlewares (los del controller por fuera, los de la
  ruta por dentro), después guards, después `In` (binding y validación) y el
  handler.

---

## 10-configuracion — Configuración: NetmanConfig y prefijos

**Objetivo:** quitar la repetición de `/tasks` con un prefijo y configurar
el servidor desde el entorno.

**Archivos que cambian:**

- `tasks/tasks.go`: `//netman:prefix /tasks` sobre `TasksController`; las
  rutas pasan a `/` y `/{id}` (`//netman:get /` es `GET /tasks`). La API no
  cambia: `openapi.json` queda igual.
- `config.go` (nuevo, paquete `main`): `Settings{MaxBodyBytes int64}`;
  `NewSettingsSingleton() (*Settings, error)` lee `TAREAS_MAX_BODY_BYTES`
  (1 KiB si no está; un valor que no es número es un error y la app no
  arranca); `NetmanConfig(s *Settings) netman.Config` con `MaxBodyBytes` y
  `Middlewares: []netman.Middleware{securityHeaders}`; `securityHeaders` pone
  `X-Content-Type-Options: nosniff` y `X-Frame-Options: DENY`.
- `main_test.go`: `TestConfig`: el cliente usa la misma configuración (413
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
  tasks/tasks.go:20:1: netman: //netman:prefix takes one path that starts with / and does not end with /, as in //netman:prefix /users (NT101)
  ```

- Al hacer relativas las rutas, perder un wildcard. Real, con `Get` en
  `//netman:get /` en lugar de `//netman:get /{id}`:

  ```
  tasks/tasks.go:45:2: netman: field ID has path:"id", and route GET /tasks has no {id} (NT202)
  ```

- `NetmanConfig` con otra forma. Real, devolviendo `*netman.Config`:

  ```
  config.go:36:6: netman: NetmanConfig returns (*netman.Config); declare func NetmanConfig(modules...) netman.Config, or (netman.Config, error), whose parameters are singletons of newman (NT007)
  ```

---

## 11-pruebas — Pruebas con netmanClient

**Objetivo:** probar la API entera en memoria con el cliente generado, y
aislar cada prueba con su propio repositorio.

**Archivos que cambian:** solo `main_test.go`, reescrito:

- `newEditor()`: un cliente con `c.Header.Set("Authorization", "Bearer ana-token")`.
- `problem(t, err, status)`: `errors.As(err, &p)` a `*netman.Problem` y
  compara el status.
- `newRepository(t)`: `repo := tasks.NewTasksRepository()` (el constructor
  generado, que llama a `Init`) y `newmanReplace(t).TasksRepository(repo)`:
  mientras dura la prueba, el service y el controller usan ese repositorio;
  lo que una prueba cambia no se ve en las demás, y la prueba puede mirar
  dentro (`repo.Find`).
- `TestList` (filtros, `Tags` en la query y `Limit` en la cabecera, 422 de
  `X-Limit`), `TestGet`, `TestCreate` (201 con id 4, 409, 422 con los tres
  pointers), `TestUpdateDelete` (409 con el `Type` propio, PATCH, 204, 404),
  `TestGuard` (401, 403), `TestConfig` (413), `TestHeaders` (con
  `httptest`, las cabeceras de los tres niveles de middleware).
- Pasa con `go test -count=3 -shuffle=on ./...`.

**Conceptos:** `netman_gen_test.go` (generado, `_test.go`: `httptest` no llega
al binario); `newNetmanClient()` con un método por ruta
(`TasksControllerCreate(tasks.CreateTaskIn) (tasks.Task, error)`), que arma la
petición como un cliente HTTP (valores cero no se mandan) y la sirve en
memoria con el router que sirve `netman.Run()`; un status de error vuelve como
`*netman.Problem` con `Status`, `Type`, `Detail` y `Errors`; `c.Header`;
`newmanReplace(t)` (de `newman_gen.go`) con un método por módulo; para ver
cabeceras, `httptest.NewServer(netman.Handler(cfg, netmanHandler()))`.

**Peticiones grabadas** (lo que mandan las pruebas):

| id | petición | status | qué muestra |
|---|---|---|---|
| `lista-del-cliente` | `GET /tasks?tag=netman&tag=go` + `X-Limit: 1` | 200 | lo que arma `TasksControllerList(ListTasksIn{Tags: ..., Limit: 1})` |
| `crear-invalida` | `POST /tasks` `{"title":"","priority":"urgent","tags":["casa",""]}` | 422 | los tres errores que compara `TestCreate` |
| `borrar-pendiente` | `DELETE /tasks/3` | 409 | el `type` que lee `TestUpdateDelete` |

**Errores frecuentes:**

- Nombrar una función de prueba con un nombre reservado. Real, con
  `func netmanEditor()` en `main_test.go`:

  ```
  main_test.go:17:6: netman: netmanEditor is reserved for code generated by netman; rename it (NT005)
  ```

- Usar `netman.Register` o `netman.App`, del código generado (NT014). Real,
  con `main` de 01-instalacion cambiado a `func main() {`,
  `netman.Register(netman.App{})` (línea 9) y `netman.Run()`, y
  `go run github.com/gucodero/netman/cmd/netman ./...` (exit 1):

  ```
  main.go:9:2: netman: netman.Register is for code generated by netman; delete this use (NT014)
  	netman_gen.go registers the application; main calls netman.Run()
  main.go:9:18: netman: netman.App is for code generated by netman; delete this use (NT014)
  	netman_gen.go registers the application; main calls netman.Run()
  ```

- Llamar a `serve()` en una prueba, como en una versión anterior: compila,
  con un aviso. Real, con esta prueba al final de `main_test.go` (líneas
  179-184) y `netman -check ./...` (exit 0: es un aviso):

  ```go
  func TestServe(t *testing.T) {
  	t.Setenv("TAREAS_MAX_BODY_BYTES", "mucho")
  	if code := serve(); code != 1 {
  		t.Errorf("serve: %d, want 1", code)
  	}
  }
  ```

  ```
  main_test.go:181:13: netman: warning: serve() is deprecated: netman_gen.go registers the application, and netman.Run() runs it (NT011)
  	to test routes, use newNetmanClient() or netmanHandler(); to test how the application starts, run the test binary as a subprocess that calls main(), as the README of netman shows in Pruebas: netmanClient
  	if AGENTS.md says that serve() is the entry point, replace that rule: main calls netman.Run()
  ```

- Probar el arranque llamando a `main()`: `netman.Run()` no devuelve. La
  página muestra `TestMain` y `TestStart`, que corren `main()` en un proceso
  hijo con `TAREAS_RUN_MAIN=1`, `PORT=0` y `TAREAS_MAX_BODY_BYTES=mucho`; no
  son parte de `main_test.go`. Real, agregados al final de `main_test.go` de
  este paso con los imports `bytes`, `context`, `os`, `os/exec` y `time`:
  `go test -run TestStart -v .` da `--- PASS: TestStart` y `ok`, y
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

- `main.go`: el comentario del paquete pasa a ser la descripción de la API
  (en español) y agrega `//netman:title Tareas API`,
  `//netman:version 1.0.0` y `//netman:openapi /openapi.json`.
- `tasks/tasks.go`: los comentarios de los handlers se reescriben para la
  documentación: la primera oración es el `summary` y el comentario entero
  la `description` (por ejemplo `List devuelve las tareas pendientes,
  ordenadas por id.` y un párrafo sobre `?done`, `?tag` y `X-Limit`). netman
  no quita el nombre del método del comentario.
- `main_test.go`: `TestOpenAPI` compara `GET /openapi.json` con el archivo.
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
  main.go:7:1: netman: //netman:openapi /tasks conflicts with a route: GET /tasks matches the same requests as GET /tasks (NT103)
  	openapi.json is served at GET /tasks; choose another path
  ```

- Editar `openapi.json` a mano: es de netman; se cambia el código y se
  genera. Un `openapi.json` que netman no generó en ese lugar es NT009.
- Cambiar un handler sin generar: `-check` lo detecta (ver el paso 13).

---

## 13-produccion — A producción

**Objetivo:** compilar el binario, configurarlo con variables de entorno,
verificar en CI y saber actualizar netman.

**Archivos que cambian:**

- `health/health.go` (nuevo paquete): `HealthController` con
  `//netman:get /healthz` que responde `{"status":"ok"}`, para un balanceador
  o Kubernetes. Muestra un segundo controller en otro paquete: la regla
  `*Controller` lo registra sin tocar nada más.
- `config.go`: `Settings.LogJSON`, de `TAREAS_LOG` (`text` por defecto,
  `json`, otro valor es un error); con JSON, `NetmanConfig` pone
  `Logger: slog.New(slog.NewJSONHandler(os.Stderr, nil))`.
- `.github/workflows/ci.yml` (nuevo): el CI de la app, para su repositorio
  (`gofmt -l .`, `netman -check ./...`, `go vet ./...`, `go test ./...`).
  En este repositorio no corre: GitHub solo lee `.github/workflows` de la
  raíz.
- `main_test.go`: `TestHealth`.

**Conceptos:** `go build -o tareas .` (los archivos generados están en el
repo: compilar no necesita generar); `PORT` (o `Addr` en `NetmanConfig`);
apagado ordenado con SIGTERM (10 s por defecto, `ShutdownTimeout`); logs
JSON con `slog`; `netman -check ./...` en CI; actualizar:
`go get github.com/gucodero/netman@latest`, `go generate ./...`,
`go test ./...` (no subir newman ni tagman por su cuenta; los generados van
en el mismo commit que `go.mod`; leer el CHANGELOG); `-json` e `-inspect`
para CI y agentes; `-explain`.

**Salidas reales:**

```sh
go build -o tareas .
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

`netman -check ./...` con un handler cambiado sin generar (real: la ruta de
`Check` cambiada a `/health`), exit 1:

```
netman: netman_gen.go is out-of-date; run go generate
netman: openapi.json is out-of-date; run go generate
netman: netman_gen_test.go is out-of-date; run go generate
```

Sin los generados del paquete de `main` (real: borrados `newman_gen.go`,
`netman_gen.go`, `netman_gen_test.go`, `openapi.json` y
`netman_scope_gen.go`), `go build -o tareas .` compila y `PORT=0 ./tareas`
sale con 1:

```
2026/12/06 14:57:35 ERROR netman: no application is registered: netman_gen.go is missing or was generated by another version of netman; run go generate ./... in the package of main
```

Y `netman -check ./...`, exit 1:

```
netman: newman_gen.go is missing; run go generate
netman: netman_gen.go is missing; run go generate
netman: openapi.json is missing; run go generate
netman: netman_gen_test.go is missing; run go generate
netman: netman_scope_gen.go is missing; run go generate
```

Con `main` en `cmd/tareas` (real: `main.go`, `config.go` y `main_test.go`
movidos a `cmd/tareas`, y los generados de la raíz borrados, `newman_gen.go`
incluido), `go run github.com/gucodero/netman/cmd/netman ./...` desde la raíz
(exit 0):

```
netman: written cmd/tareas/newman_gen.go
netman: written cmd/tareas/netman_gen.go
netman: written cmd/tareas/openapi.json
netman: written cmd/tareas/netman_gen_test.go
netman: written cmd/tareas/netman_scope_gen.go
```

Después, con la línea `//go:generate ... ../../...` en `cmd/tareas/main.go`,
`go generate ./...` no imprime nada, y `netman -check ./...`,
`go build -o tareas ./cmd/tareas`, `go vet ./...` y `go test ./...` terminan
con 0. Con la línea `./...`, `go generate` la corre en `cmd/tareas` (también
lanzado desde la raíz): NT008 para `health` y `tasks`, NM603 para cada regla
de `newman.yaml`, `netman: warning: no method has a //netman:get, post, put,
patch or delete directive; the application answers 404 to every request
(NT006)` y `netman: written` de `newman_gen.go`, `netman_gen.go`,
`openapi.json` y `netman_gen_test.go`, con exit 0: reescribe la app sin
rutas.

Si en 01-instalacion se mueven solo `main.go` y `main_test.go` a
`cmd/tareas`, `netman ./...` desde la raíz escribe los mismos cinco archivos
y borra los suyos de la raíz (`removed netman_gen.go`, `netman_gen_test.go`,
`openapi.json`, `netman_scope_gen.go`), pero no `newman_gen.go`: con él,
`netman -check ./...` da 0 y `go build ./...` falla con
`runtime.main_main·f: function main is undeclared in the main package`
(real). Borrado a mano, `go build ./...` y `go vet ./...` dan 0.

`netman -json -check ./...` con todo al día (rutas abreviadas a `./`):

```json
{
  "version": 1,
  "ok": true,
  "diagnostics": [],
  "files": [
    { "file": "./tasks/tagman_gen.go", "status": "up-to-date" },
    { "file": "./newman_gen.go", "status": "up-to-date" },
    { "file": "./health/newman_structs_gen.go", "status": "up-to-date" },
    { "file": "./tasks/newman_structs_gen.go", "status": "up-to-date" },
    { "file": "./netman_gen.go", "status": "up-to-date" },
    { "file": "./openapi.json", "status": "up-to-date" },
    { "file": "./netman_gen_test.go", "status": "up-to-date" },
    { "file": "./netman_scope_gen.go", "status": "up-to-date" }
  ]
}
```

(`file` es una ruta absoluta en la salida real.) Con un error (el NT201 del
paso 3), `-json` da:

```json
{
  "version": 1,
  "ok": false,
  "diagnostics": [
    {
      "file": "./tasks/tasks.go",
      "line": 52,
      "column": 2,
      "severity": "error",
      "code": "NT201",
      "message": "field Search has no source; tag it with path, query, header or cookie, or name it Body for the JSON of the body",
      "doc": "https://github.com/gucodero/netman/blob/main/README.md#diagnósticos"
    }
  ]
}
```

`netman -inspect -check ./...` trae `program` con `package`, `routes`, `api`,
`server`, `newman` y `tagman`. Una ruta (real):

```json
{
  "method": "GET",
  "pattern": "/healthz",
  "handler": "(*example.com/tareas/health.HealthController).Check",
  "file": "./health/health.go",
  "line": 18,
  "column": 28,
  "doc": "Check responde 200 mientras la app atiende peticiones.",
  "in": "struct{}",
  "out": "example.com/tareas/health.Health",
  "status": 200,
  "client": "netmanClient.HealthControllerCheck"
}
```

Las rutas de `-inspect` en este paso: `GET /healthz`; `GET /tasks` y
`GET /tasks/{id}` con middlewares `NoStoreMiddleware`, `AllowAnyOrigin`;
`POST /tasks` (201), `PATCH /tasks/{id}` y `DELETE /tasks/{id}` (204) con
guard y `NoStoreMiddleware`. `api` es
`{"title":"Tareas API","version":"1.0.0","description":"...","openapi":"/openapi.json"}`
y `server` apunta a `NetmanConfig` en `config.go` con params
`["*example.com/tareas.Settings"]`.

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
