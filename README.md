<h1 align="center"><img src="doc/gopher-logo.svg" alt="netman" width="200"></h1>

Framework para APIs REST en Go inspirado en NestJS y Angular: controllers,
services, repositories, guards y middlewares, con la inyección de dependencias
de [newman](https://github.com/gucodero/newman) por detrás y la validación de
[tagman](https://github.com/gucodero/tagman). Todo se genera al compilar: sin
reflection en runtime.

**Guía interactiva, con un tutorial paso a paso:** <https://gucodero.github.io/netman/>

> **Estado: versión 0.x, anterior a 1.0.** Está implementado el runtime
> (errores, binding, servidor y `netman.Run()`), el [generador](#generador)
> (rutas, binding, validación, guards y middlewares, el registro de la
> aplicación, [OpenAPI](#openapi), el
> [cliente de pruebas](#pruebas-netmanclient) e `-inspect`),
> [`netman init`](#empezar-netman-init) y
> [`netman dev`](#desarrollo-con-recarga-netman-dev). Este README es la
> referencia: el [diseño original](doc/diseno-generadores.md) queda como
> registro histórico, y no cubre lo que se agregó desde v0.2.0. Mientras la
> versión sea 0.x, una versión menor puede traer cambios incompatibles: ver
> [Versiones](#versiones). Las restricciones conocidas están en
> [Límites](#límites).

## Requisitos

Go 1.26 o superior: el mínimo es el de [go.mod](go.mod). Lo que importa tu
aplicación, el paquete `github.com/gucodero/netman`, solo depende de la
librería estándar y del runtime de tagman. Las dependencias del generador
(`golang.org/x/tools` y las del generador de newman) no llegan a tu binario.

## Empezar: `netman init`

```sh
mkdir app && cd app
go run github.com/gucodero/netman/cmd/netman@latest init example.com/app
go run github.com/gucodero/netman/cmd/netman dev
curl localhost:8080/hello/world
```

`netman init [-dir d] [módulo]` escribe una aplicación nueva en el directorio
actual o, con `-dir`, en otro, que puede no existir:

- `go.mod`, si no hay uno. En ese caso necesita la ruta del módulo.
- `cmd/server/main.go`, con `func main() { netman.Run() }` y un
  `//go:generate` que incluye todos los paquetes del módulo. En ese mismo
  directorio quedan los generados del servidor, `openapi.json` y
  `main_test.go`, que prueba el saludo con el cliente generado.
- `cmd/mcp/`, con `netman.RunMCP()`, el montaje `/mcp` y un hook que
  deniega el acceso hasta configurar autenticación y autorización.
- `internal/hello/`, con los paquetes `domain`, `usecase`, `data`,
  `data/datasource` y `api`. `GET /hello/{name}` pasa por un caso de uso
  que lee el saludo de un repositorio con una fuente local. `?shout=true`
  lo convierte a mayúsculas y `/hello/nobody` devuelve 404.
- `newman.yaml`, con las cinco [reglas por capa](#newmanyaml) activas.
  Cubren también las piezas que agrega [`netman new`](#crear-features-y-piezas-con-netman-new).
- `.gitattributes`, que marca `*_gen.go`, `*_gen_test.go` y
  `cmd/server/openapi.json` como `linguist-generated` para que GitHub
  los colapse en los pull requests.
- `AGENTS.md`, con el árbol, los comandos y las reglas para un agente.

```text
app/
├── .gitattributes
├── AGENTS.md
├── go.mod
├── go.sum
├── newman.yaml
├── cmd/server/
│   ├── main.go
│   ├── main_test.go
│   ├── netman_gen.go
│   ├── netman_gen_test.go
│   ├── netman_scope_gen.go
│   ├── newman_gen.go
│   ├── mcp_gen.go
│   ├── mcp.json
│   └── openapi.json
├── cmd/mcp/
│   ├── main.go
│   ├── mcp.go
│   ├── netman_gen.go
│   ├── netman_mcp_gen.go
│   ├── netman_scope_gen.go
│   └── newman_gen.go
└── internal/hello/
    ├── api/
    ├── domain/
    ├── usecase/
    └── data/
        └── datasource/
```

Cada capa contiene sus fuentes. Newman escribe los constructores en
`newman_structs_gen.go` junto a los tipos que registra. Tagman escribe
`tagman_gen.go` en `api`, donde están los DTO con tags `validate`.
La guía [Estructura](https://gucodero.github.io/netman/guias/estructura/)
explica qué va en cada paquete, sus límites y cómo añadir features.

Desde la raíz, ejecuta `go generate ./...`, `go test ./...`,
`go vet ./...` y `go tool netman -check ./...`. Para arrancar sin recarga,
usa `go run ./cmd/server`. `netman dev` recarga y arranca la API.
Para servir el MCP, configura sus hooks y ejecuta `go run ./cmd/mcp`. Si necesitas declarar `NetmanConfig`, ponlo en
`cmd/server/config.go`.

Antes de escribirlos agrega netman, newman y tagman a `go.mod`, en las
versiones con las que se compiló el netman que corre (o en la última publicada,
si se compiló en su repositorio fuera de un commit etiquetado y sin cambios), y
declara el generador como herramienta del módulo (la línea `tool` de `go.mod`).
Al final genera el código y ordena `go.mod`. Antes de modificar el módulo,
comprueba todas las rutas que escribe, incluida `.gitattributes`, y rechaza
colisiones y módulos anidados en esas rutas. También rechaza un `main.go` o
un `func main()` de un paquete `main` en la raíz, y una entrada que ya
llame a `netman.Run()` en cualquier paquete del módulo.

Si falla, se puede volver a ejecutar. Un fallo al agregar los módulos (sin red,
por ejemplo) deja a lo más el `go.mod`, que la siguiente ejecución usa. Uno
posterior quita los archivos que `netman init` había escrito, y ningún otro.

Para usar netman en un módulo que ya existe, sin `netman init`, declara la
herramienta a mano:

```sh
go get -tool github.com/gucodero/netman/cmd/netman@v0.13.0
```

La versión es la de netman que `go.mod` ya requiere; sin `@versión`, `go get`
además sube netman a la última versión, y hay que volver a generar con
`go generate ./...`.

Sin esa línea, `go mod tidy` quita de `go.sum` las dependencias del generador,
porque ningún paquete de la aplicación las importa, y
`go run github.com/gucodero/netman/cmd/netman` falla con `missing go.sum entry`.

Una aplicación creada con `netman init` de v0.3.0 o anterior se arregla con el
mismo comando.

## Cómo se ve

```go
package api

// Módulos desde structs: el sufijo los registra (newman.yaml) y newman infiere
// su vida: singleton, o uno por petición si dependen de algo por petición.
type UsersController struct {
	users *usecase.GetUserUseCase
}

type GetUserIn struct {
	ID     int64 `path:"id" validate:"min=1"`
	Expand bool  `query:"expand"`
}

type CreateUserIn struct {
	Body CreateUserBody // el campo Body siempre es el JSON del cuerpo
}

// Get devuelve un usuario. (Este comentario va a la descripción de OpenAPI.)
//
//netman:get /users/{id}
func (c *UsersController) Get(ctx context.Context, in GetUserIn) (UserOut, error) { ... }

//netman:post /users
//netman:use AdminGuard
func (c *UsersController) Create(ctx context.Context, in CreateUserIn) (UserOut, error) { ... }
```

```go
//go:generate go run github.com/gucodero/netman/cmd/netman ../../...
package main

func main() { netman.Run() } // corre lo que netman_gen.go registra
```

El controller vive en `internal/users/api`, el caso de uso en
`internal/users/usecase` y el `main` en `cmd/server`. `AdminGuard` requiere
una regla adicional de newman.

Esa línea corre tagman, newman y el generador de netman, en ese orden. Cada
herramienta se puede usar sola. netman genera en el paquete `main` que llama a
`netman.Run()`, y declara ahí lo que trae cada petición al scope de newman (su
`context.Context` y la `*http.Request`): la aplicación no escribe nada más.

### En un módulo que ya existe

`netman init` no escribe nada si alguno de sus archivos ya existe. En un
módulo que ya tiene código, las mismas piezas se ponen a mano:

1. Agrega netman y declara su generador como herramienta del módulo (la línea
   `tool` de `go.mod`, que explica [Empezar](#empezar-netman-init)):

   ```sh
   go get -tool github.com/gucodero/netman/cmd/netman@latest
   ```

2. Escribe el [`newman.yaml`](#newmanyaml) junto a `go.mod`.
3. En el paquete de `main`, pon la línea `//go:generate` y escribe `main`
   como `func main() { netman.Run() }`, como en el ejemplo de arriba. netman
   genera en ese paquete, el paquete `main` que llama a `netman.Run`, también
   si corre desde la raíz del módulo con `main` en `cmd/server`. Si dejas
   el `main` en la raíz, usa `./...` en la directiva.
4. Genera el código y ordena `go.mod`:

   ```sh
   go generate ./...
   go mod tidy
   ```

5. Sube los archivos generados al repo y corre `netman -check ./...` en CI.
   `main` compila sin ellos, porque solo llama a `netman.Run()`: un build que
   no los tiene da un binario que sale con 1 al arrancar
   (`netman: no application is registered`), y `-check` es lo que lo detecta
   antes.

`go get` trae netman con el newman y el tagman que requiere, y `go mod tidy`
los deja como dependencias directas, porque el código generado los importa.

Si reorganizas una aplicación existente, puedes conservar el `main` en la
raíz y mover una feature a la vez. Ajusta las reglas amplias de newman al
incorporar reglas por capa para evitar solapamientos.

## Decisiones

<img src="doc/gopher.svg" alt="El gopher de netman: un cartero con bolso y un sobre 200" width="150" align="right">

- **Una sola forma de hacer cada cosa.** El generador rechaza las demás con un
  error que explica la forma correcta.
- **Directivas para las funciones, tags para los campos.** Ruta, verbo, status,
  guards y middlewares van en directivas sobre el método. Lo que vale para
  todas las rutas de un controller (`prefix` y `use`) va sobre su tipo, y lo
  que describe la API (`title`, `version` y `openapi`), sobre el paquete de
  `main`. De dónde viene cada dato (`path`, `query`, `header`, `cookie`,
  `Body`) y cómo se valida van en tags.
- **La ruta va en su handler.** Completa, o relativa al `//netman:prefix` de
  su controller, que es opcional. `netman -inspect` da cada ruta completa con
  el archivo y la línea de su handler.
- **Una firma de handler:** `(ctx, In) (Out, error)`.
- **Errores en RFC 9457** (`application/problem+json`): `netman.NotFound(...)`
  y similares. Cualquier otro error es un 500 sin detalles para el cliente.
- **Pocos conceptos:** Controller, Service, Repository, Guard y Middleware. Los
  interceptors de Nest son middleware, los pipes son binding y validación, y
  los filters, errores. Sin `@Module`: el paquete es el módulo.
- **Seguro por defecto:** límite de body, timeouts, JSON estricto, recover,
  request ID y logs con `slog`.
- **Pensado también para agentes:** errores con código estable y salida
  `-json`, `netman -inspect` con las rutas y sus tipos, `openapi.json`
  versionado en el repo con `-check` en CI, cliente tipado para pruebas, y
  `netman init` con un `AGENTS.md`.

## Runtime

El paquete `netman` es lo que usan los handlers y el código generado:

- **Errores:** un handler devuelve `netman.NotFound("user %d does not exist", id)`,
  `BadRequest`, `Unauthorized`, `Forbidden`, `Conflict`, `Unprocessable`,
  `TooManyRequests` o un `*netman.Problem` propio (`Status` de 400 a 599,
  `Type`, `Title`); con otro status, o sin él, la respuesta es un 500.
  `WithCause(err)` agrega la causa, que no llega al cliente y queda en la línea
  de log de la petición, en el atributo `err`; un 4xx con causa sigue en nivel
  `INFO`, y de su error el log toma hasta 1 KiB, porque puede citar lo que
  mandó el cliente.
  Cualquier otro error es un 500 sin detalles, con el error en el log.

  ```json
  {"type":"about:blank","title":"Not Found","status":404,"detail":"user 7 does not exist"}
  ```

- **Validación:** si la petición no pasa sus tags, la respuesta es un 422 con un
  error por campo, ubicado en el cuerpo con un JSON Pointer o como parámetro
  con su nombre:

  ```json
  {"type":"about:blank","title":"Unprocessable Entity","status":422,
   "detail":"the request has invalid values",
   "errors":[{"in":"path","name":"id","rule":"min","params":["1"],"detail":"must be at least 1"},
             {"in":"body","pointer":"#/items/2/sku","rule":"required","detail":"is required"}]}
  ```

- **Cuerpo JSON estricto:** `Content-Type` JSON (415 si es otro; sin la
  cabecera, el cuerpo se lee como JSON), un solo valor, sin
  campos desconocidos y con tipos correctos (400 con el campo), y límite de
  tamaño (413).
- **Guards y middlewares:** un guard es un struct con `Allow(ctx, r) error`
  (`netman.Guard`), módulo de newman como los demás, que devuelve `nil` o el
  error con el que responder. Un middleware es un módulo con `Wrap`
  (`netman.Wrapper`) o una función `netman.Middleware`. Ver
  [Guards y middlewares](#guards-y-middlewares).
- **Servidor:** `netman.Config` con defaults: `:8080` o `$PORT`, body de 1 MiB,
  timeouts (5 s de cabeceras, 30 s de lectura y escritura, 2 min ocioso) y
  apagado ordenado de 10 s al recibir SIGINT o SIGTERM. En el límite y en los
  timeouts, 0 es el valor por defecto y un negativo es ninguno: body sin
  límite, sin timeout, o un apagado que espera sin plazo a las peticiones en
  curso. Cada petición lleva un
  `X-Request-ID` (el del cliente si es seguro, o uno nuevo;
  `netman.RequestID(ctx)`, que es `""` fuera de `netman.Handler`), una línea
  de log con `slog` y recover de panics
  como 500; si el panic llega con la respuesta ya empezada, queda en el log
  y la conexión se corta, para que el cliente no tome por completa una
  respuesta a medias. `Config.Middlewares` envuelve todas las rutas, dentro
  del log y del recover. Con `NETMAN_LISTENER_FD` (`netman.ListenerEnv`), que pone
  `netman dev`, atiende en ese socket heredado en lugar de `Addr`. Con
  `NETMAN_PARENT_FD` (`netman.ParentEnv`), que también pone, se apaga cuando
  `netman dev` termina sin haberla detenido. La app
  configura el servidor con [`NetmanConfig`](#configuración-del-servidor-netmanconfig).
- **Arranque:** `netman.Run()` corre la aplicación registrada con
  `netman.Register` (una `netman.App`), que `netman_gen.go` registra en un
  `init`, y sale del proceso: no devuelve. Llama
  a `Start`, `Config` y `Router` de la `App`, sirve las rutas hasta SIGINT
  o SIGTERM y llama a `Close`. Si falla `Start`, `Config` o `Router`, llama
  a `Close` igual. Sale con 0 tras un apagado
  ordenado y con 1 si algo falla, con el motivo en el log (nivel `ERROR`):
  en el logger por defecto de `slog`, salvo `netman: the server stopped`, que
  va al `Logger` de la `Config` (`slog.Default()` si es `nil`):

  | Cuándo | Mensaje |
  |---|---|
  | falla `Start` | `netman: starting the application` |
  | falla `Config` | `netman: configuring the server` |
  | falla `Router` | `netman: building the router` |
  | el servidor termina con error | `netman: the server stopped` |
  | falla `Close` (también tras un apagado ordenado) | `netman: closing the application` |
  | nada llamó a `Register` | `netman: no application is registered: netman_gen.go is missing or was generated by another version of netman; run go generate ./... in the package of main` |

  Como `Run` sale del proceso, los `defer` de quien lo llama no corren: lo
  que hay que cerrar va en el `Close` de la `App`. Una prueba que llama a
  `Run` con una aplicación registrada no termina: se queda sirviendo hasta el
  `-timeout` de `go test`. Las rutas se prueban con `netmanHandler()` o
  `newNetmanClient()`.
- **API del código generado:** `Param`, `Invalid`, `BadParam`, `DecodeJSON`
  y `Respond` están exportados porque los llama `netman_gen.go`, y
  `Register` y `App`, para el código generado; no son para las aplicaciones.
  `Register` hace `panic` si se llama dos veces o si a la `App` le falta una
  función, como `database/sql.Register`. El código generado y el runtime son
  de la misma versión del módulo: lo que reciben o hacen puede cambiar de
  una versión a otra junto con el código que los llama. Después de cambiar la
  versión de netman en `go.mod` se vuelve a generar (`go generate ./...`);
  `-check` falla si `netman_gen.go` no es el que genera esa versión.
  `WriteError`, que el código generado también llama, sirve además para que
  un middleware responda con un `*netman.Problem` propio.

### MCP embebido

Para declarar operaciones de MCP en Go, crea un receptor con
`netman new mcp orders Orders`. En `internal/orders/api`, añade métodos
exportados con receptor `*OrdersMCP` y las directivas `//netman:tool`,
`//netman:resource` o `//netman:prompt`. La opción `readonly` equivale a
`readonly=true` y puedes escribir `readonly=false` explícitamente.

Configura `NetmanMCP` con autenticación y autorización. La política recibe
el ID, el tipo, la acción y los argumentos o la URI canónica del recurso
declarado, con el esquema y el host en minúsculas. El método puede leer el
actor y el tenant con `mcp.PrincipalFromContext(ctx)`. Newman
resuelve el receptor en un scope por llamada y rechaza dependencias de
`*http.Request`. `-inspect` muestra las declaraciones en `mcpOperations`.
El manifiesto v1 `mcp.json` sigue describiendo las rutas HTTP seleccionadas.
Consulta la [guía de structs MCP](site/src/content/docs/mcp/extensiones.mdx)
y el [ejemplo orders](examples/orders).

Escribe `//netman:mcp /mcp` en el comentario del paquete de `main` para
montar Streamable HTTP. El montaje reserva ese path para todos los métodos
HTTP. También se rechazan los patrones de ruta con comodines o prefijos
que alcanzan ese path. En el método de una ruta o sobre el tipo del
controller, añade `//netman:mcp` para exponerla. `//netman:mcp -`
excluye un método. `//netman:mcp id=OrdersControllerCreate` conserva el
ID de una operación publicada cuando cambia su nombre en Go. Documenta
el handler con un comentario de Go.

En el paquete de salida crea `mcp.go` con
`func NetmanMCP(m *mcp.Config, deps...) error`, donde `mcp` importa
`github.com/gucodero/netman/mcp`. Las dependencias son singletons de
newman. Configura `Authorize` y elige `Authenticate`, `OAuth` o ambos.
El autenticador devuelve
actor, tenant y el valor verificado de `Authorization` que reciben los
guards. Registra las cabeceras reservadas y los campos que puedan elegir un
tenant con `ReservedHeaders` y `SetTenantSelectors`. Los guards comprueban
el acceso al recurso. Un error del hook o del registro impide arrancar.
Después de crear `mcp.go`, ejecuta `go mod tidy` en la raíz de la
aplicación y luego `go generate ./...`. El servidor anuncia la versión
de netman que lleva enlazada en `serverInfo.version`.

Con `m.OAuth`, el montaje publica metadatos de recurso protegido
y verifica la audiencia, expiración y scopes del token antes del transporte.
Si `Authenticate` devuelve una credencial para los guards después de verificar
el mismo actor y tenant, debe estar destinada a la API. Reutilizar el bearer
de MCP devuelve 500 y deja un error en el log. Una cabecera Bearer
malformada o una cabecera `Authorization` repetida devuelve 400 con
`invalid_request`.

OAuth reserva para todos los métodos `/.well-known/oauth-protected-resource`
y la variante que añade el path de la URL pública de MCP. Un patrón de la
API que alcance alguno de esos paths impide el arranque. Al componer un
`http.Handler` propio, reserva ambos paths y usa `ComposeWithRoutes` si
puedes aportar todos los patrones de ruta.

El [ejemplo orders](examples/orders) declara una herramienta, un recurso,
una plantilla y un prompt en `OrdersMCP`. La prueba usa el cliente del SDK. El adaptador despacha las
rutas por el handler HTTP con sus guards y middlewares.

`mcp.json` describe las rutas seleccionadas aunque se omita el montaje.
El `routeId` toma por defecto el ID de operación de OpenAPI. El nombre
base elimina el sufijo `Controller` del tipo, separa el método con un guion bajo y
convierte CamelCase a snake case, agrupando las siglas y reduciendo los
guiones bajos consecutivos a uno. Conserva los prefijos de paquete y
sufijos numéricos que lleve el ID. Por ejemplo,
`OrdersControllerCreate` produce `orders_create`. Los nombres deben
comenzar con una letra ASCII minúscula y tener hasta 128 caracteres
ASCII entre letras minúsculas, números y guiones bajos.

Los argumentos se agrupan en `path`, `query`, `headers` y `body`.
Las cookies y cabeceras de seguridad quedan fuera del contrato.
El éxito devuelve `{"data": …}` o `{"status":204}`. La guía
[MCP](https://gucodero.github.io/netman/mcp/) cubre las políticas,
las herramientas compuestas y los límites del transporte.

### MCP propio en memoria

`netman init` deja preparado `cmd/mcp` y expone el saludo como herramienta con
`//netman:mcp`. En una aplicación existente, ejecuta `netman mcp init ./cmd/mcp`
desde la raíz. Configura `Authenticate` y `Authorize` en `NetmanMCP`, genera con
`go generate ./...` y ejecuta `go run ./cmd/mcp`. El comando escucha por defecto
en `127.0.0.1:8081` y sirve el montaje MCP y los metadatos OAuth configurados.

El binario construye su propio grafo de Newman y despacha las rutas seleccionadas
en memoria, incluso con la API apagada. Un `NetmanConfig` en `cmd/mcp` configura
su dirección, ciclo HTTP y middlewares globales del router interior. Los structs
MCP reciben un scope con contexto y petición nula. Mueve a un paquete importable
los providers compartidos que estén en `cmd/server`.

En CI, `netman mcp generate -check ./cmd/mcp` comprueba los generados.
`netman mcp inspect ./cmd/mcp` imprime el catálogo JSON v1 de declaraciones
estáticas antes de aplicar el hook y la política por actor.

### MCP en un binario aparte

Desde la raíz del módulo, genera primero el contrato del servidor y crea el
segundo comando con `netman mcp init -remote ./cmd/mcp`. Si ese destino está
ocupado por el MCP propio, usa otro directorio. El comando copia
`cmd/server/mcp.json` a `cmd/mcp/mcp.pinned.json` y genera el cliente HTTP.
`-manifest` permite fijar otro archivo local. Configura en el segundo binario
su autenticación, autorización, URL de API, URL del montaje MCP de A y
delegación por destino. Ambas URLs deben compartir esquema, host y puerto
y usar HTTPS, salvo en loopback (`localhost`, `127.0.0.0/8` y `::1`).
A confirma en vivo la exposición, la decisión para
el actor y tenant y los metadatos efectivos. Los guards de la API vuelven a
autorizar cada petición. `Remove` compara patrones con el `routeId` y
devuelve error si no coincide con ninguna ruta. La cabecera reservada
`Netman-Route` permite a A comprobar que B sigue apuntando a la ruta
expuesta y al patrón que eligió el router.

Para actualizar el contrato, reemplaza la copia fijada con el manifiesto
revisado y ejecuta `netman mcp generate -remote ./cmd/mcp`. En CI usa
`netman mcp generate -remote -check ./cmd/mcp` para comprobar la copia y el generado
sin acceder al servicio. La guía [MCP](https://gucodero.github.io/netman/mcp/binario-aparte/)
detalla la configuración.

Para servir también los structs de `internal/*/api` en el segundo binario,
usa `netman mcp init -remote -local ./cmd/mcp`. En un binario remoto existente añade
`-local` junto a `-remote` a su directiva `//go:generate` y regenera. Configura
`Authenticate` y `Authorize` en el hook local `NetmanMCP`. Sus parámetros
adicionales son módulos singleton de Newman. B autoriza y despacha las
operaciones locales sin consultar la API ni delegarle credenciales. Si un
listado o una llamada a una ruta confirma un renombre que colisiona con un
tool local, B retira ambos para ese actor y tenant. La colisión se conserva
en memoria hasta otra consulta exitosa o un reinicio. Los tools locales
libres de colisiones siguen disponibles cuando falla la API. Una copia con
`routes: []` permite arrancar sin `RemoteConfig`. Usa
`netman mcp generate -remote -local -check ./cmd/mcp` para comprobar también los
adaptadores y el grafo de B.

### MCP como gateway

`netman mcp gateway init ./mcp-gateway` crea un módulo para publicar
herramientas a partir de operaciones HTTP de varios servicios. Para los
servicios con netman, fija una copia local de sus manifiestos en
`gateway.yaml` y configura en `NetmanMCP` la autenticación
del gateway y la delegación por servicio. La política vigente confirma
cada ruta por `routeId`, actor y tenant. Los filtros `include` y `exclude`
operan sobre los IDs del servicio. Cada servicio debe tener un `prefix`
único que cumpla `[a-z0-9_-]+`. El gateway publica `<prefix>.<nombre vigente>`
cuando el nombre vigente no contiene puntos. Una llamada consulta únicamente
al servicio dueño de ese prefijo. Con OAuth, configura `Delegate` en cada
servicio.

`netman mcp gateway generate` compila los contratos locales. En CI,
`netman mcp gateway generate -check` comprueba la salida sin red. Desde
una compuesta de `AddTool` en `tools.go`, `mcp.CallGatewayRoute` invoca
un servicio por nombre e ID con un plazo propio por salto. Cada compuesta
requiere esquemas de objeto de entrada y salida. Al propagar un fallo de disponibilidad
previo al envío a la API, incluido el vencimiento del plazo del salto, el
cliente recibe `route_unavailable`. La guía
[MCP](https://gucodero.github.io/netman/mcp/gateway/) muestra la
configuración completa.

Para servicios HTTP sin netman, fija en `openapi` un contrato OpenAPI 3.0
o 3.1 en JSON o YAML. En `operations`, declara cada `operationId` y su
`id` estable. Configura en `NetmanMCP` el hook `GatewayService.Policy`,
que confirma en cada listado y llamada la exposición y el acceso por actor
y tenant. La API recibe la credencial de su servicio. La autorización final
corresponde a sus guards. La base de `url` define el destino y el generador
ignora `servers`. TRACE y CONNECT se rechazan al fijar la operación. Las
respuestas 4xx se devuelven como errores de herramienta `http_<status>`.
El detalle o título de un Problem válido se limpia de caracteres de
control y se recorta a 512 bytes en UTF-8. Si el resultado serializado
supera el límite de salida, se usa el texto HTTP estándar.
[Servicios sin netman](https://gucodero.github.io/netman/mcp/gateway/#servicios-sin-netman)

## Generador

`go run github.com/gucodero/netman/cmd/netman ./...` corre en memoria tagman
(los `Validate`), newman (el contenedor) y netman (las rutas), cada uno
viendo lo que generaron los anteriores. Compila el resultado una sola vez y
escribe los archivos solo si todo está bien: `tagman_gen.go`,
`newman_gen.go`, `newman_structs_gen.go`, y `netman_gen.go`, `openapi.json`,
`netman_gen_test.go` y `netman_scope_gen.go`, que van en el
[paquete de salida](#lo-que-se-genera). Un archivo que ya tiene lo que netman
generaría no se reescribe. El ejemplo completo está en [examples/basic](examples/basic).

### newman.yaml

Los [módulos de newman desde structs](https://github.com/gucodero/newman#módulos-desde-structs-structs)
se registran por nombre y paquete. Cada campo es una dependencia, salvo los
marcados con `newman:"-"`. Newman busca `newman.yaml` desde el directorio
de `main` hacia arriba, hasta la raíz del módulo. Estas son las reglas que
escribe `netman init` para el módulo `example.com/app`.

```yaml
version: 1
rules:
  - structs: "*Controller"
    packages: "example.com/app/internal/*/api"
    lifetime: auto
  - structs: "*MCP"
    packages: "example.com/app/internal/*/api"
    lifetime: auto
  - structs: "*UseCase"
    packages: "example.com/app/internal/*/usecase"
    lifetime: auto
  - structs: "*Repository"
    packages: "example.com/app/internal/*/data"
    lifetime: auto
  - structs: "*DataSource"
    packages: "example.com/app/internal/*/data/datasource"
    lifetime: singleton
```

`packages` limita cada sufijo a su capa. Así, `*Repository` registra las
implementaciones de `data` y `//newman:bind` las conecta con las interfaces
de `domain`. [`netman new`](#crear-features-y-piezas-con-netman-new) activa
las reglas que necesita cada pieza.

Si agregas guards o middlewares como módulos, añade una regla cuando tengas
el primer tipo correspondiente. Por ejemplo, para el `AdminGuard` del
ejemplo, puedes añadir `structs: "*Guard"` con `lifetime: auto`. Para
middlewares, usa `structs: "*Middleware"` con `lifetime: singleton`.

Con `lifetime: auto`, un controller es singleton salvo que dependa de algo de
la petición (un módulo `Scoped`, como uno que lee `*http.Request`): entonces
newman crea uno por petición. Si una regla por capa no encuentra ningún tipo
que coincida con su sufijo y su paquete, newman avisa (NM603) y genera igual.
Netman omite NM603 para la regla compartida de `*MCP` con `lifetime: auto`
en `internal/*/api` del módulo, solo si la regla está en el `newman.yaml` de
la raíz del módulo. La de `*DataSource` avisa si todavía no hay fuentes en
`internal/*/data/datasource`.
Si falta la regla de `*UseCase` y
`HelloController` pide un `*usecase.GreetUseCase`, newman informa
`no provider for *usecase.GreetUseCase` (NM401).

### Directivas

Cada directiva va en el comentario de lo que describe, y ocupa toda su línea:

| Directiva | Va sobre | Qué hace |
|---|---|---|
| `//netman:get /users/{id}` | un método | ruta del handler: `get`, `post`, `put`, `patch` o `delete`, con un patrón de `net/http` |
| `//netman:status 201` | un método | status de la respuesta correcta, de 200 a 299 (por defecto 200); con 204 el handler devuelve `struct{}` |
| `//netman:use AdminGuard Gzip` | un método o el tipo del controller | guards y middlewares, en orden: un nombre del paquete del controller o `pkg.Nombre`; sobre el tipo valen para todas sus rutas |
| `//netman:prefix /users` | el tipo del controller | se antepone a la ruta de cada handler del controller |
| `//netman:title Users API` | el paquete de `main` | título de la API en `openapi.json` |
| `//netman:version 1.2.0` | el paquete de `main` | versión de la API en `openapi.json` |
| `//netman:openapi /openapi.json` | el paquete de `main` | ruta en la que la aplicación sirve `openapi.json` |
| `//netman:tool readonly` | un método de un struct `*MCP` | declara una herramienta MCP |
| `//netman:resource orders://shop/status` | un método de un struct `*MCP` | declara un recurso o plantilla MCP |
| `//netman:prompt preview` | un método de un struct `*MCP` | declara un prompt MCP |
| `//netman:mcp /mcp` | un método, el tipo del controller o el paquete de `main` | selecciona rutas, excluye con `-` o fija el ID con `id=RouteID` en el método, o monta el transporte en el paquete |

Con `//netman:prefix /users`, `//netman:get /{id}` es `GET /users/{id}`, y
`//netman:get /` es `GET /users`. El prefijo puede tener wildcards, como
`/orgs/{org}`, que los `In` de sus rutas leen con `path:"org"`. Las directivas
del paquete de `main` se explican en [OpenAPI](#openapi).

Las de un método van en el comentario de un método exportado con receptor
puntero, de firma
`func (c *X) Nombre(ctx context.Context, in In) (Out, error)`. `In` es un
struct (`struct{}` si no lee nada) y `Out` se responde como JSON; si no se
puede codificar, la respuesta es un 500 con el error en el log.

### Guards y middlewares

`//netman:use` acepta dos cosas:

- **Guard:** un módulo de newman con `Allow(ctx, r) error`. Corre dentro del
  scope de la petición, antes de leer `In`.
- **Middleware:** un módulo con `Wrap(next http.Handler) http.Handler`
  (`netman.Wrapper`), o una función o variable de tipo
  `func(http.Handler) http.Handler` (`netman.Middleware`). Así sirve cualquier
  middleware estándar.

Un middleware envuelve la petición entera, antes de los guards. netman lo
construye una sola vez, al armar el router: un módulo tiene que ser singleton
(NT303). Si no se puede construir, la aplicación no arranca: `netman.Run()`
sale con 1.

En el comentario del controller, `//netman:use` vale para todas sus rutas, y
va por fuera de los de cada ruta:

```go
// UsersController no deja cachear sus respuestas.
//
//netman:use NoStoreMiddleware
type UsersController struct{ ... }

//netman:get /users
//netman:use Deprecated
func (c *UsersController) List(ctx context.Context, in ListUsersIn) ([]UserOut, error)
```

Aquí `GET /users` pasa por `NoStoreMiddleware`, después por `Deprecated` y
después por el handler. Para un `pkg.Nombre`, el archivo importa el paquete;
si solo lo nombra la directiva, el import va con `_` y se busca por el nombre
del paquete. Un middleware es un módulo por la regla `structs: "*Middleware"`
de [newman.yaml](#newmanyaml).

### La petición: `In`

- Cada campo lleva de dónde viene: `path:"id"`, `query:"limit"`,
  `header:"X-Id"` o `cookie:"session"`. El campo `Body` es el JSON del cuerpo
  (no va en `GET` ni `DELETE`).
- Un parámetro es `string`, `bool`, un entero, un float, un tipo con esos
  tipos de base o uno con `UnmarshalText([]byte) error`; en query y header,
  también un slice de ellos (`?tag=a&tag=b`). Un valor que no se puede leer es
  un 400 con el nombre del parámetro. Un `UnmarshalText` de un argumento que
  devuelve solo `error` y no recibe un `[]byte` es NT203; con cualquier otra
  forma netman no lo llama, lee el tipo de base y avisa (NT207). Un tipo con
  `UnmarshalText` lleva también `MarshalText`, con el que lo escribe el
  cliente de pruebas; si falta, netman avisa (NT206).
- Cada `{nombre}` de la ruta tiene su campo `path:"nombre"`, y al revés.
- Los tags `validate` los convierte tagman en `Validate()`, que netman llama
  antes del handler: un error es el 422 de arriba, con cada campo en su lugar.

### Lo que se genera

Todo va en el **paquete de salida**: el paquete `main` de los analizados que
llama a `netman.Run` (con el nombre con el que importa
`github.com/gucodero/netman`; un import `_` o `.` no cuenta). netman lo busca
antes de generar, sin compilar, así que puede correr desde el directorio de
`main` o desde la raíz del módulo con `main` en `cmd/app`. Sin ninguno, o con
varios (dos aplicaciones bajo el mismo directorio), no genera (NT012): CI
corre `netman -check` por aplicación, nombrando sus paquetes
(`netman -check ./cmd/api ./internal/...`). Si el paquete de salida cambia,
netman borra los archivos que generó en el anterior y el `newman_gen.go` que
newman dejó ahí, que newman no borra: sin él, un paquete `main` que se quedó
sin `func main` no compila (`function main is undeclared in the main
package`). Lo borra en un paquete que fue de salida (tenía un
`netman_gen.go` de netman), tenga o no `func main`, y en un paquete `main`
sin `func main`; en los dos casos, salvo que declare `NewmanApplication`, que
es un programa de newman. Un paquete `main` con `func main` que nunca tuvo un
`netman_gen.go` de netman conserva el suyo: puede ser otro programa de
newman. `-check` lo informa como los demás archivos que sobran (`stale`).
En el paquete de salida netman no borra ninguno de sus archivos (ver
[Límites](#límites)). Con un archivo de un paquete `main` a medio escribir,
netman informa el error de sintaxis antes de validar la entrada o un
`NewmanScope` propio.

- `NewmanScope(ctx context.Context, r *http.Request)`, en un archivo propio,
  `netman_scope_gen.go`: lo que trae cada petición al scope de newman, que
  netman abre con `newmanBeginScope(r.Context(), r)`. La aplicación no lo
  declara. Una declaración de la app detiene la generación con NT010 en
  el paquete de salida o NT013 en otro paquete.
- Un `init` que registra la aplicación con `netman.Register`: los singletons
  eager (`newmanStart`), la configuración (`netmanConfig`), el router
  (`netmanRouter`) y el cierre (`newmanClose`), que `netman.Run()` usa en ese
  orden. Solo va en un paquete `main`, porque Go tiene uno por binario y
  `netman.Register` hace `panic` si se llama dos veces.
- `netmanConfig() (netman.Config, error)`: llama a `NetmanConfig` con sus
  módulos, o devuelve `netman.Config{}` si la app no la declara.
- `netmanRouter() (http.Handler, error)`: construye los middlewares y arma el
  router; `netman.Run()` lo usa y no arranca si falla.
- `netmanHandler() http.Handler`: el router, para probar con `httptest`:
  `netman.Handler(netman.Config{}, netmanHandler())`.
- Por cada ruta, una función que abre el scope de la petición
  (`newmanBeginScope(r.Context(), r)`), corre los guards, lee y valida `In`,
  llama al handler y cierra el scope con su error (`End(err)`) antes de
  responder: una transacción del scope se confirma o se deshace antes de que
  el cliente vea la respuesta.

El código de la aplicación puede usar además lo que declaran los archivos de
newman, por ejemplo en un subcomando de `main` que quiere los módulos sin el
servidor: `newmanStart()` y `newmanClose()`, `newmanInstance`,
`newmanContainer()`, `newmanBeginScope(ctx, r)` y los constructores de los
módulos desde structs, como `users.NewUsersController(...)`. Un nombre que se
les parece y que newman no declara es un error como el del compilador:
`undefined: newmanOther`, de tagman (TM001) o de netman (NT001). Lo que queda
fuera está en [Límites](#límites).

### Configuración del servidor: `NetmanConfig`

Sin más, el servidor usa los defaults de `netman.Config`. Para cambiarlos, la
app declara `NetmanConfig` en el paquete de `main`. Sus parámetros son módulos
de newman, como los de un constructor, y tienen que ser singletons, porque el
servidor se configura una sola vez:

```go
func NewSettingsSingleton() (*Settings, error) { ... } // lee el entorno

func NetmanConfig(s *Settings) netman.Config {
	return netman.Config{
		Addr:         s.Addr,
		MaxBodyBytes: s.MaxBodyBytes,
		Middlewares:  []netman.Middleware{cors.Default().Handler},
	}
}
```

Puede devolver `(netman.Config, error)`. `netman.Run()` la llama después de
`newmanStart()`; si devuelve un error, no arranca.

- `Middlewares` envuelve todas las rutas, por fuera de los middlewares de cada
  ruta. Un módulo middleware entra por aquí como su método: `m.Wrap`.
- `newNetmanClient()` usa la misma configuración, salvo el logger: las pruebas
  ven los middlewares globales y el límite del cuerpo.
- Con `netman dev`, el socket es el de `-addr`, y `Addr` no se usa.

### Pruebas: netmanClient

`netman_gen_test.go` tiene un cliente con un método por ruta, que recibe su
`In` y devuelve su `Out`. Arma la petición como la mandaría un cliente HTTP
(los valores cero de los parámetros no se mandan) y la sirve en memoria con el
router que sirve `netman.Run()`. Un status de error vuelve como un
`*netman.Problem`. Con `newmanReplace(t)` se reemplazan los módulos que la
ruta usa:

```go
func TestDelete(t *testing.T) {
	newmanReplace(t).UsersRepository(fakeRepo)

	c := newNetmanClient()
	c.Header.Set("X-User", "admin") // va en cada petición
	_, err := c.UsersControllerDelete(users.DeleteUserIn{ID: 7})

	var p *netman.Problem
	if errors.As(err, &p) && p.Status == http.StatusNotFound { ... }
}
```

Al ser un `_test.go`, `httptest` no llega al binario.

Las rutas se prueban así, o con `netmanHandler()` en un `httptest.Server`. Una
prueba que llama a `main()` no sirve: `netman.Run()` se queda sirviendo hasta
el `-timeout` de `go test` o, si la aplicación no arranca, sale del proceso
de pruebas. Para probar cómo arranca la aplicación (que sale con 1 si falla
`NetmanConfig`, por ejemplo), la prueba corre el binario de pruebas en un
proceso hijo que llama a `main()`:

```go
func TestMain(m *testing.M) {
	if os.Getenv("APP_RUN_MAIN") == "1" {
		main() // no devuelve: netman.Run() sale del proceso
	}
	os.Exit(m.Run())
}

func TestStart(t *testing.T) {
	// Si la aplicación arranca, sirve hasta que el plazo la mata.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	// APP_MAX_BODY=x es un valor que NetmanConfig rechaza.
	cmd.Env = append(os.Environ(), "APP_RUN_MAIN=1", "PORT=0", "APP_MAX_BODY=x")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("main no salió: %v\n%s", err, out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !bytes.Contains(out, []byte("netman: configuring the server")) {
		t.Errorf("%v\n%s", err, out)
	}
}
```

### OpenAPI

`openapi.json` describe la API en OpenAPI 3.1 y se versiona en el repo:
`netman -check` en CI falla si quedó desactualizado.

El archivo es de netman, y lo dice su marca: `"x-generator": "netman"` en la
raíz del documento. netman solo reemplaza un `openapi.json` que generó él: el
que tiene la marca, o el que escribió netman v0.3.0 o anterior, que no la
tiene y se reconoce por su contenido. Ese tiene en la raíz `openapi`, `info`,
`paths` y `components`, y nada más; su `openapi` es `"3.1.0"`; y su
`components.schemas.Problem` es el esquema de `netman.Problem`, que netman
escribe igual en todos sus documentos. No hace falta que tenga al lado su
`netman_gen.go`, y la siguiente generación le pone la marca.

Cualquier otro `openapi.json` donde va el de netman, en el paquete de
salida, es de la aplicación, también si está junto a un `netman_gen.go` generado:
netman no genera nada y lo informa (NT009), para que lo muevas o le cambies
el nombre. Si es uno que netman generó y alguien editó, bórralo: netman lo
vuelve a escribir. Cuando netman borra un `netman_gen.go` que quedó en otro
paquete, borra el `openapi.json` de al lado solo si lo generó él, con la
misma regla; el de la aplicación se queda donde está.

El comentario del paquete de `main` da `info`: su texto es la descripción, y
las directivas dan el título, la versión y, si se quiere, la ruta en la que
se sirve el archivo:

```go
// Command users administra los usuarios.
//
//netman:title Users API
//netman:version 1.2.0
//netman:openapi /openapi.json
package main
```

- Sin `//netman:title`, el título es el último elemento de la ruta del paquete
  de `main`. Sin `//netman:version`, la versión es `0.0.0`.
- Con `//netman:openapi`, la app responde `GET /openapi.json` con el mismo
  archivo, que va como constante en `netman_gen.go`. Pasa por los middlewares
  de `NetmanConfig`, que pueden protegerlo. Si choca con una ruta, es NT103.

- Cada ruta es una operación: `operationId` es `ControllerMétodo`, el tag es el
  controller sin `Controller`, y el comentario del handler da `summary` (su
  primera oración) y `description`. El comentario del tipo del controller
  describe el tag. Si dos controllers dan textos distintos al mismo tag,
  NT108 avisa y se conserva la primera descripción.
- OpenAPI no tiene `{path...}` ni `{$}`: `/files/{path...}` es el path
  `/files/{path}`, y `/items/{$}` es `/items/`. Dos rutas que así quedan con
  el mismo path y el mismo método son una sola operación: `openapi.json`
  describe la última y netman avisa de la otra con NT107. La app sirve las
  dos.
- Un parámetro lleva el esquema de cómo lo lee netman: el de su tipo de base,
  o `string` si tiene `UnmarshalText` (`time.Time`, con `format: date-time`),
  y entonces sus reglas solo dicen si es obligatorio. El comentario de documentación
  encima del campo de `In` describe el parámetro.
- El cuerpo y la respuesta llevan el esquema de su tipo Go como
  lo escribe `encoding/json`: nombres de los tags `json`, un campo con la
  opción `string` como `string`, campos embebidos promovidos (entre dos con
  el mismo nombre queda el menos profundo), punteros que admiten `null`,
  `time.Time` como `date-time`, `[]byte` en base64. Un slice o un map `nil`
  se escribe como `null`, y el esquema no lo dice: es `array` u `object`.
  Los comentarios de documentación encima de los campos describen las
  propiedades JSON, incluso junto a un `$ref`. El de cada struct con nombre
  describe su componente. En un bloque `type (...)`, cada tipo usa su
  propio comentario. Los comentarios se recogen dentro del módulo de la
  aplicación, incluso para DTO importados de otros paquetes de ese módulo.
  Los DTO de otros módulos aportan su esquema sin sus descripciones. Se
  conservan los nombres y los párrafos del comentario. Se omiten las notas al
  final de la línea, las directivas y las descripciones vacías. Cada
  instancia de un tipo genérico es un componente distinto, con el nombre de
  sus argumentos: `Page[User]` es `Page_User`, `Page[[]User]` es
  `Page_UserList`, `Page[*User]` es `Page_NullableUser` y
  `Page[map[string]User]` es `Page_MapOfUser`. Dos tipos con el mismo nombre
  en paquetes distintos son dos componentes: el segundo lleva el nombre de su
  paquete delante (`OtherUser`).
- Las respuestas de error (400, 413, 415, 422 y `default`) usan el esquema
  `Problem`.
- Las reglas de tagman pasan a JSON Schema:

| Regla de tagman | JSON Schema |
|---|---|
| `required` | en `required` del objeto; strings con `minLength: 1`, slices con `minItems: 1`, maps con `minProperties: 1`, números con `not: {const: 0}`, `bool` con `const: true`; un puntero deja de admitir `null` |
| `min`, `max`, `len` | `minimum`/`maximum`, `minLength`/`maxLength`, `minItems`/`maxItems` o `minProperties`/`maxProperties` según el tipo |
| `gt`, `gte`, `lt`, `lte` | `exclusiveMinimum`, `minimum`, `exclusiveMaximum`, `maximum` |
| `eq`, `ne`, `oneof` | `const`, `not: {const}`, `enum` |
| `email`, `url`, `uuid`, `ip` | `format`: `email`, `uri`, `uuid`, `ipv4`/`ipv6` |
| `alpha`, `alphanum`, `numeric`, `lowercase`, `uppercase`, `contains`, `startswith`, `endswith` | `pattern` |
| `dive` | las reglas siguientes van en `items` o `additionalProperties` |
| `omitempty` | `anyOf` entre el valor vacío y las reglas; el valor vacío de un puntero es `null` |
| regla propia | `x-tagman-rules: [{"rule": "cuit"}]`, con `params` si los lleva |

Las reglas de un campo valen todas a la vez: de dos cotas queda la más
estricta (`min=3,required` es `minLength: 3`), y dos reglas con la misma
palabra clave van en `allOf`. Las reglas de lo que apunta un puntero (todas
menos `required`) no rechazan `null`. Una regla de un tagman más nuevo, que
netman todavía no conoce, sale en `x-tagman-rules` como una propia.

Una app de netman no declara `NewmanApplication` (NT004): su entrada es
`netman.Run()`. Los identificadores `serve`, `newNetmanClient` y los que
empiezan con `netman` están reservados en el paquete de `main`, también en sus
pruebas (NT005). Una referencia al antiguo `serve()` es un error (NT011) en
el código del paquete de salida y en sus pruebas; un `serve` que declara una
función de una prueba no cuenta. `netman.Register` y `netman.App` son del
código generado: usarlos en el paquete de salida o en sus pruebas (también
las del paquete `_test`) es un error (NT014), porque `netman_gen.go` ya
registra la aplicación y un segundo registro hace `panic`. Del código que no
es de pruebas, NT011 y NT014 ven los archivos que entran con los build tags
de la corrida (`-tags`), como el resto del análisis; de las pruebas, todos.

### CLI

```
netman [generate] [flags] [packages]

  -tags list  build tags adicionales, separados por comas (se suman a los de GOFLAGS)
  -dry-run    imprime los archivos generados en lugar de escribirlos
  -check      no escribe nada; termina con 1 si un archivo generado falta, no
              coincide o ya no debería existir (para CI)
  -json       escribe el resultado en JSON en stdout, en lugar de texto en stderr
  -inspect    como -json, y además describe las rutas (handler, posición,
              tipos, parámetros, guards, método del cliente) y los programas
              de newman y tagman
  -explain NT201
              muestra qué significa un código de netman y termina
```

`netman mcp init ./cmd/mcp` crea el MCP propio.
`netman mcp generate [-check] [directory]` genera o comprueba su salida y
`netman mcp inspect [directory]` imprime su catálogo JSON v1. Las herramientas
derivadas de rutas incluyen el método, el patrón, el estado HTTP y los
bindings. El MCP propio analiza las fuentes con los patrones de paquetes
y los tags de la directiva de generación de la API. `netman new` y la
herramienta `check` del MCP de desarrollo también usan esa selección al
planificar los generados.
`netman mcp init -remote [-manifest file] [-local] ./cmd/mcp` crea el comando HTTP.
`netman mcp generate -remote [-local] [-check] [directory]` genera o comprueba su contrato fijado.
Con `-local` genera también los adaptadores, el scope y el grafo de Newman.
`netman mcp gateway init <directory>` crea el módulo del gateway y
`netman mcp gateway generate [-check] [directory]` compila los contratos
de `gateway.yaml` o comprueba la salida. Ambos comandos `mcp … init`
aceptan un directorio nuevo o uno existente vacío.

`netman mcp dev [-C dir]` sirve el [MCP de desarrollo](#mcp-de-desarrollo)
por stdio desde el módulo de la aplicación.

`netman catalog [-md] [-check] [-out file] [-tags t] [packages]` indexa
el código de la aplicación. Consulta [Catálogo](#catálogo).

`netman init [-dir d] [module path]` crea la app y
`netman dev [-addr a] [-tags t] [packages] [-- args]` la sirve con recarga.

`-json` e `-inspect` cambian lo que netman imprime, no lo que hace: sin
`-check` también escriben los archivos generados. Para consultar las rutas sin
escribir nada, `netman -inspect -check ./...`. `-dry-run` no se combina con
`-check`, `-json` ni `-inspect`: netman termina con 2 sin hacer nada.
`netman -h`, `netman init -h`, `netman new -h`, `netman catalog -h`, `netman mcp -h` y
`netman dev -h` imprimen la ayuda de cada comando y terminan con 0.

Sin paquetes, `netman` analiza solo `.`, el paquete del directorio actual,
como el comando `go`; `netman dev` y `netman init` usan `./...`. Si un paquete
del módulo con directivas `//netman` quedó fuera de los patrones, y los
analizados lo importan o está bajo el directorio actual, netman genera igual y
lo avisa (NT008): sus rutas no se sirven.

Los diagnósticos de tagman (TMxxx) y newman (NMxxx) salen con su código, en la
misma lista y con la misma forma JSON que los de netman. Netman omite NM603
para la [regla compartida de MCP](#newmanyaml) del `newman.yaml` de la raíz
del módulo. Un archivo generado desactualizado que ya no compila no impide
regenerar.
Si faltan entradas en `go.sum`, netman devuelve un solo error que pide
ejecutar `go mod tidy` en el módulo de la aplicación.

#### Crear features y piezas con `netman new`

```text
netman new feature [-dry-run] <feature>
netman new usecase [-dry-run] <feature> <Nombre>
netman new repository [-dry-run] --source postgres,http,cache,local <feature> <Nombre>
netman new controller [-dry-run] <feature> <Nombre>
netman new mcp [-dry-run] <feature> <Nombre>
```

Ejecuta estos comandos desde cualquier directorio del módulo, con los flags
antes de los argumentos. Escribe la feature en minúsculas ASCII, con dígitos
y guiones bajos entre palabras, y el nombre en PascalCase sin el sufijo de
la pieza. `platform` está reservado como nombre de feature. Escribe las
siglas como una palabra en PascalCase, por ejemplo `HttpClient`.
`netman new usecase orders CreateOrder` escribe
`internal/orders/usecase/create_order.go` con `CreateOrderUseCase`. Si Go
interpretaría el nombre del archivo como un test o un archivo de plataforma,
netman añade `_usecase` o `_model` al nombre de archivo.

`new feature` crea los cinco paquetes con `doc.go` bajo `internal/<feature>`
(`domain`, `usecase`, `data`, `data/datasource` y `api`). Las piezas
requieren los paquetes `domain` y `usecase` y una única entrada que llame a
`netman.Run()`. Para cada capa de la pieza, añaden una regla a
`newman.yaml` de la raíz si ningún tipo nuevo está cubierto. Si todos están
cubiertos por reglas activas, las conservan con sus tiempos de vida y
comentarios. Si solo algunos están cubiertos, el comando sale con 1 antes
de escribir, también con `-dry-run`. El mensaje indica el archivo y la línea
de las reglas que cubren cada tipo, enumera los tipos sin regla y pide usar
una regla que los cubra a todos. Si el receptor nuevo no está cubierto,
`netman new mcp` añade una regla exacta para su tipo y paquete cuando
alguna regla ya cubre otro struct MCP del módulo. Si ningún struct MCP
está cubierto, añade la regla compartida `*MCP` de `init` para
`internal/*/api`. Las reglas nuevas usan `lifetime: auto`. Al regenerar,
newman comprueba los solapamientos (NM602).
Los comandos de pieza
rechazan un `newman.yaml` en el directorio de la entrada o en cualquier
directorio entre la entrada y la raíz. El esqueleto solo escribe sus cinco
archivos.

La fuente `local` prepara datos en el proceso, sin drivers, con
`XxxLocalDataSource`, su representación privada `xxxLocalRow` y su mapper.
El repositorio prueba las fuentes indicadas en orden y pasa a la
siguiente al recibir `domain.ErrNotFound`. Usa el modelo que ya declare
`domain` o crea uno mínimo. El controller publica `GET /<nombre>/{id}`
y responde 501 hasta que conectes la operación. `-dry-run` imprime los
destinos, su contenido y el diff de YAML sin escribir ni generar. Newman
valida la configuración original y el resultado de la edición antes de
escribir o mostrar el plan.

Si la generación falla, netman retira los archivos nuevos y restaura el
YAML. Si falla la escritura de los generados, conserva la pieza y el YAML
para que puedas corregir el problema de E/S y volver a generar.

Para la API, `-check` incluye `mcp_gen.go` y `mcp.json` cuando hay
contrato MCP. Usa `netman mcp generate -check ./cmd/mcp` para el MCP propio. Al quitar el
montaje y la última selección se retira el manifiesto que lleva la marca de netman y se conserva
el Go vacío en el paquete de salida. En `-inspect`, `program.api.mcp` da
la ruta de montaje y `program.routes[].mcp` da el `routeId` y el nombre base
de la selección estática. `program.mcpOperations` describe los métodos de
structs, incluidos el contrato y su ubicación.

#### Catálogo

```sh
netman catalog ./...
netman catalog -md -out docs/catalog.md ./...
netman catalog -check ./...
```

El catálogo guarda una pieza por línea en `catalog.jsonl` en la raíz del
módulo. `-md` escribe el mismo contenido en `catalog.md`. Con `-out`, las
rutas relativas parten del directorio actual y el directorio de destino
debe existir. `-check` compara el destino byte a byte, sin escribir, y
termina con 1 si falta o difiere. Sin patrones usa `./...`. `-tags` añade
build tags a los de `GOFLAGS`.

Cada pieza tiene `kind`, `id`, `doc`, `at` relativo al módulo, `uses` y
`usedBy`. Las rutas incluyen el método, el patrón y, si tienen selección
MCP estática, `mcpName`. Su ID es `route:<routeId>`, con el valor de
`//netman:mcp id=` cuando se declara y el `operationId` de OpenAPI en los
demás casos. Cualquier ID duplicado aborta el catálogo e indica ambas ubicaciones.
Los símbolos usan el paquete relativo al módulo y el nombre, por ejemplo
`internal/hello/usecase.GreetUseCase` o `.Símbolo` en el paquete raíz. Al normalizar un tipo para un ID, los
paquetes externos llevan el prefijo `ext:`, como `ext:example.org/lib.T`.
`feature` aparece donde aplica la estructura por capas. Cada relación
indica su evidencia, como `call` para una llamada del
handler, `injection` para una dependencia de Newman o `binding` para un
enlace del puerto con su implementación. Consulta el [formato y las clases
de piezas](doc/diseno-mcp.md#7-catálogo-y-mcp-de-desarrollo) o la
[guía Catálogo](https://gucodero.github.io/netman/mcp/catalogo/).

#### MCP de desarrollo

Ejecuta `go tool netman mcp dev` desde el módulo si netman está declarado
como herramienta en `go.mod`. Con el binario instalado puedes seleccionar
otro directorio de la aplicación con `netman mcp dev -C dir`. El cliente
habla MCP por stdin y stdout. Los diagnósticos de arranque y los mensajes
del generador van a stderr.

`find` busca en el catálogo en memoria, `feature` lista piezas y rutas con
sus relaciones, y `route` recibe un ID, un nombre MCP o `METHOD /pattern`.
`find` y `feature` permiten continuar con `cursor`. Si cambia el catálogo,
repite la consulta desde la primera página. El catálogo se actualiza
al detectar cambios en los archivos Go del módulo o en la configuración
que afecta al análisis. Además de los metadatos, compara el contenido
cuando la resolución del reloj del sistema de archivos podría ocultar un
cambio reciente.
`check` devuelve diagnósticos y deriva. `explain` consulta un código NT
incluso cuando el análisis falla.

`new` devuelve el plan de `netman new -dry-run` por defecto. Para aplicar,
repite los mismos argumentos con `apply: true` y la `revision` obligatoria
de la vista previa emitida por ese servidor. Si cambia el módulo o
reinicias el servidor, pide otra vista previa. Ante un fallo, el servidor
revierte los cambios propios que siguen intactos y devuelve los pendientes
en `remaining`.

Las escrituras se confinan al módulo. Go puede leer dependencias externas,
incluidos `replace` locales, que quedan fuera de la revisión. El servidor
desactiva `go.work` y las descargas para sus comandos después de arrancar.
El comando `go tool` que lo inicia usa el entorno de Go del cliente. La
guía del sitio incluye la configuración para Claude Code y Codex.

#### La salida JSON

`-json` e `-inspect` escriben en stdout un objeto, que es la interfaz para
otros programas (CI, agentes):

| Campo | Qué trae |
|---|---|
| `version` | la versión de esta forma: hoy `1` |
| `ok` | `false` si hubo errores o, con `-check`, si algún archivo no está al día |
| `error` | por qué netman no pudo correr o escribir; no va si no hubo error |
| `diagnostics` | los problemas del código, errores y avisos, o `[]` si no hay ninguno: `file`, `line`, `column`, `severity` (`error` o `warning`), `code`, `message`, `details` y `doc` |
| `files` | los archivos generados: `file` (ruta absoluta) y `status` |
| `program` | solo con `-inspect`: `package`, `routes`, `api`, `server`, `newman` y `tagman` |

El `status` de un archivo es `up-to-date`, `out-of-date`, `missing` o `stale`
con `-check`, y `up-to-date`, `written` o `removed` cuando netman escribe.

Compatibilidad:

- `version` sube cuando un cambio puede romper a quien lee la salida: un
  campo que se quita o cambia de nombre, de tipo o de significado, u otros
  valores de `status`.
- Un campo nuevo no la sube: quien lee la salida ignora los campos que no
  conoce.
- `program.newman` y `program.tagman` son los `Program` de newman y de tagman,
  tal como los definen esos módulos en la versión que requiere el `go.mod` de
  netman. Su forma sigue las versiones de esos módulos, no `version`: puede
  cambiar cuando netman los actualiza.

La forma completa, campo por campo, está en
[cmd/netman/testdata/json.golden](cmd/netman/testdata/json.golden). Una prueba
la compara con los tipos de Go que se serializan, así que un cambio de forma
no pasa inadvertido; se actualiza con `go test ./cmd/netman -update`.

Los otros comandos son [`netman init`](#empezar-netman-init) y
[`netman dev`](#desarrollo-con-recarga-netman-dev).

### Como librería: `gen`

[`github.com/gucodero/netman/gen`](gen/gen.go) hace lo mismo desde otro
programa, con la forma de los `gen` de tagman y newman:

```go
res, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}})
if err != nil { ... }  // no se pudo correr: falta go, se canceló ctx
if !res.OK() { ... }   // problemas en el código: res.Diagnostics
err = res.Write()      // o res.Check(), como -check
```

`res.Apply()` escribe como `Write` y devuelve además qué hizo con cada
archivo: `written`, `removed` o `up-to-date`.
`res.CheckIn(root)` y `res.ApplyIn(root)` usan un `*os.Root` abierto en la
raíz del módulo para limitar las operaciones a ese directorio.

### Límites

- tagman corre antes de que newman declare lo que hay en sus archivos, y deja
  pasar el código de la aplicación que lo usa solo por el nombre. De ahí
  salen dos restricciones, que no alcanzan a las pruebas:
  - Un struct que embebe un tipo de `newman_gen.go` no puede usar lo que
    recibe de él. Con `type unit struct{ *newmanScope }`, `u.End(err)` es
    `u.End undefined (type unit has no field or method End)` (TM001). Con un
    campo con nombre, `u.scope.End(err)`, funciona.
  - Un campo con tag `validate` no puede tener un tipo que use uno de esos
    identificadores, ni directamente ni dentro de otro tipo: tagman todavía
    no sabe qué reglas admite (TM004).
- `go generate ./...` lista los paquetes y sus archivos antes de correr
  nada, y después lee cada archivo: si netman borró uno que todavía no leyó,
  termina con `generate: open …: no such file or directory` y código 1.
  netman ya escribió y borró todo lo que tocaba, y la segunda corrida
  termina con 0. Le pasa a un archivo que deja de generarse en un paquete
  que go generate recorre después del que tiene la línea `//go:generate`, o
  en ese mismo paquete después de ese archivo: los de netman en el paquete
  de salida anterior y el `newman_gen.go` que newman dejó ahí, al mover
  `main` a un paquete que va antes (de `cmd/app` a la raíz); un
  `tagman_gen.go` cuando su paquete se queda sin tags `validate`, y un
  `newman_structs_gen.go` cuando se queda sin módulos desde structs. Sus
  propios archivos del paquete de salida netman no los borra.

## Diagnósticos

Los problemas se informan como los del compilador, con un código estable:

```
users/users.go:12:2: netman: field Name has no source; tag it with path, query, header or cookie, or name it Body for the JSON of the body (NT201)
```

<!-- diagnostics:begin -->
| Código | Qué pasa | Severidad |
|---|---|---|
| NT001 | El código no compila | error |
| NT002 | Ningún paquete coincide con los patrones | error |
| NT003 | El NewmanScope de la aplicación no tiene los parámetros (ctx context.Context, r *http.Request) | retirado |
| NT004 | Una app de netman no declara NewmanApplication: su entrada es netman.Run() | error |
| NT005 | El paquete de salida declara un identificador reservado para netman | error |
| NT006 | Ningún método tiene una directiva de ruta | aviso |
| NT007 | NetmanConfig no tiene la forma func NetmanConfig(módulos...) (netman.Config, error) | error |
| NT008 | Un paquete con directivas //netman, que los analizados importan o que está bajo el directorio, quedó fuera de los patrones: sus rutas no se sirven | aviso |
| NT009 | Donde va openapi.json hay un archivo que netman no generó | error |
| NT010 | La aplicación declara NewmanScope, que declara netman: sobra | error |
| NT011 | El código llama a serve(): main llama a netman.Run() | error |
| NT012 | No se sabe en qué paquete generar la aplicación: ningún paquete main de los analizados llama a netman.Run, o lo llaman varios | error |
| NT013 | La aplicación declara NewmanScope en un paquete que no es el de main | error |
| NT014 | La aplicación registra su propia aplicación: netman_gen.go la registra | error |
| NT101 | Directiva //netman mal escrita o fuera de lugar | error |
| NT102 | Ruta inválida | error |
| NT103 | Dos rutas coinciden con las mismas peticiones | error |
| NT104 | El handler no tiene la firma func (c *T) M(ctx context.Context, in In) (Out, error) | error |
| NT105 | El controller no es un módulo de newman | error |
| NT106 | Status inválido para la respuesta | error |
| NT107 | Dos rutas son la misma operación en OpenAPI, que no tiene {name...} ni {$}: openapi.json describe solo la última | aviso |
| NT108 | Dos controllers dan descripciones distintas al mismo tag de OpenAPI | aviso |
| NT201 | Campo de In sin origen, con varios o mal escrito | error |
| NT202 | Los parámetros de la ruta no coinciden con los campos path de In | error |
| NT203 | Tipo de parámetro que netman no sabe leer | error |
| NT204 | Body en un método que no lleva cuerpo | error |
| NT205 | El código generado no puede nombrar el tipo o el campo | error |
| NT206 | Un parámetro con UnmarshalText no tiene MarshalText: el cliente de pruebas no sabe escribirlo | aviso |
| NT207 | Un parámetro tiene un UnmarshalText con otra firma: netman no lo llama, y lee el parámetro por su tipo de base | aviso |
| NT301 | Nombre desconocido en //netman:use | error |
| NT302 | Lo de //netman:use no es un guard ni un middleware | error |
| NT303 | Un middleware se construye con el router: no puede ser scoped | error |
| NT401 | Una capa importa un paquete fuera de sus límites | aviso |
| NT402 | Un modelo de dominio declara un tag de transporte o persistencia | aviso |
| NT501 | Directiva MCP inválida o fuera de lugar | error |
| NT502 | El montaje MCP entra en conflicto con una ruta HTTP | error |
| NT503 | Nombre de herramienta MCP inválido o repetido | error |
| NT504 | Parámetro sin binding MCP compatible | error |
| NT505 | Una ruta MCP carece de comentario | aviso |
| NT506 | La extensión NetmanMCP falta o tiene una firma inválida | error |
| NT507 | Un destino MCP está ocupado por un archivo ajeno | error |
| NT508 | Receptor MCP inválido | error |
| NT509 | Firma o DTO de MCP inválido | error |
| NT510 | URI de recurso MCP inválida o solapada | error |
| NT511 | Falta un destino MCP válido | error |
| NT512 | Dependencia de una operación MCP no disponible en el proceso | error |
| NT513 | Falta la regla de Newman para el receptor MCP | error |
| NT901 | Error interno de netman | error |
<!-- diagnostics:end -->

NT006, NT008, NT107, NT108, NT206, NT207, NT401, NT402 y NT505 son avisos: netman los informa y genera igual. Los demás
en uso son errores. Con uno, no escribe ningún archivo. NT003 está retirado. `netman -explain NT201`
muestra el título, la severidad y la URL de la documentación.
`netman -explain NT003` muestra `(retired)`.
`netman -explain all` lista todos los códigos y sus títulos.

### Avisos de arquitectura

Consulta la [guía Estructura](https://gucodero.github.io/netman/guias/estructura/)
para ejemplos de imports y mappers.

Netman activa NT401 y NT402 si el módulo del paquete de salida contiene
`internal/<feature>/usecase` con algún archivo Go regular de producción que
declare `package usecase`. Descubre la señal incluso si los patrones o los
tags excluyen ese archivo. Ignora enlaces, tests, generados y módulos
anidados al buscar la señal.

NT401 comprueba los imports directos en los paquetes `domain`, `usecase`,
`data`, `data/datasource` y `api` incluidos por los patrones y los tags.
Los subpaquetes son destinos con los mismos límites que su capa.
`cmd/server` e `internal/platform` pueden importar cualquier paquete.
NT402 pide mover los tags `json` o `db` de los structs de `domain` a tipos
de `api` o `data/datasource`, respectivamente, y convertir los valores en
esa frontera.

| Capa | Imports permitidos |
|---|---|
| `domain` | Estándar con exclusiones, `internal/platform/clock` y el `domain` de cualquier feature |
| `usecase` | Estándar con exclusiones, el `domain` de cualquier feature y el `usecase` de otra feature |
| `data` | Estándar con exclusiones, su propio `domain` y `data/datasource`, e `internal/platform` |
| `data/datasource` | Biblioteca estándar, su propio `domain`, `internal/platform` y dependencias externas |
| `api` | Biblioteca estándar, `domain` y `usecase` de cualquier feature, y el runtime de netman |

«Estándar con exclusiones» deja fuera `net/http`, `database/sql` y sus subpaquetes.

Estos avisos salen al generar y con `-check`, también en `-json`, y aparecen
en el registro de `netman dev`. Con todos los generados al día, `-check`
termina con código 0 aunque haya avisos.

## Desarrollo con recarga: `netman dev`

```
netman dev [-addr a] [-tags t] [packages] [-- argumentos de la aplicación]
```

Desde la raíz del módulo, el patrón por defecto `./...` incluye todas las
features. Desde `cmd/server`, usa `netman dev ../../...` para incluirlas.
Genera el código, compila el [paquete de salida](#lo-que-se-genera), el paquete `main`
que llama a `netman.Run`, y sirve la aplicación desde el directorio donde
corre. Con cada cambio la reinicia. Go no puede reemplazar código dentro de
un proceso en marcha, como el HMR de Node, así que `netman dev` hace solo el
trabajo necesario:

1. **Socket abierto.** Abre el socket (`-addr`, o `:$PORT`, o `:8080`) y se lo
   pasa a cada proceso nuevo. Durante el reinicio, las peticiones esperan en
   vez de fallar.
2. **Sin generar si no hace falta.** Revisa los `.go`, `newman.yaml`, `go.mod`
   y `go.sum` del módulo, sin contar los archivos generados. De los tests solo
   cuentan los del paquete de salida, y solo por lo que declaran, que el
   generador lee: cambiar el cuerpo de un test no genera ni reinicia, tampoco
   en un paquete `main`.
   - Si solo cambió el cuerpo de una función fuera de un paquete `main`, no
     genera: compila y reinicia. En los archivos de un paquete `main` que no
     son tests el generador lee también los cuerpos (la llamada a
     `netman.Run`, los usos de `serve`), y cualquier cambio genera. La excepción es una generación que falló: queda
     pendiente, y el siguiente cambio genera aunque solo toque un cuerpo.
   - Si cambió cualquier otra cosa (una firma, un tipo, un tag, una directiva,
     un comentario fuera de un cuerpo, el comentario del paquete o un
     `//go:build`), vuelve a generar todo.
3. **Sin reescribir lo que no cambió.** Un archivo generado que queda igual no
   se reescribe, para no invalidar la caché de compilación de Go. Así, Go
   recompila solo los paquetes afectados.
4. **Cancelar lo viejo.** Si otro archivo cambia durante una generación o un
   build, cancela ese trabajo y empieza de nuevo.
5. **Si algo falla, sigue la versión anterior.** Cuando la generación o el
   build fallan, muestra el error y la versión anterior sigue atendiendo.
6. **Apagado ordenado.** Detiene la versión anterior con SIGTERM, con el
   apagado ordenado del servidor, antes de arrancar la nueva. La espera 15
   segundos, un plazo fijo que no sigue el `ShutdownTimeout` de
   `NetmanConfig`: si no terminó, la mata y lo avisa. Si `netman dev`
   muere sin poder detenerla (un `kill -9`, por ejemplo), la aplicación lo
   nota y se apaga sola, sin quedarse con el socket. Un segundo Ctrl-C
   termina `netman dev` sin esperar a que la aplicación se apague.

Pasar el socket solo funciona en macOS y Linux: en Windows `netman dev`
termina de inmediato con un error que lo dice (dentro de WSL es Linux, y
funciona). Mientras no compiló ninguna versión, las peticiones esperan en el
socket.

## Desarrollo

Para trabajar en netman mismo:

```sh
gofmt -l .              # sin salida
go vet ./...
go test ./...           # la suite entera
go test -short ./...    # segundos: salta las pruebas que corren los generadores o compilan una app
go test ./gen -update   # reescribe los .golden y los generados de examples/basic
```

CI corre las tres primeras en cada push a `main` y en cada pull request.
Después de `-update`, revisa el `git diff`: cada cambio tiene que ser
intencional. Cómo está organizado el repositorio, cómo se agrega un fixture o
un código de diagnóstico y las demás reglas están en [AGENTS.md](AGENTS.md).

## Versiones

netman sigue el [versionado semántico](https://semver.org/lang/es/). Mientras
la versión sea 0.x, una versión menor (de 0.3 a 0.4) puede traer cambios
incompatibles. Lo que cambia en cada versión está en
[CHANGELOG.md](CHANGELOG.md), con los cambios incompatibles marcados.

Es API, y un cambio incompatible en ella se anota:

- el runtime (el paquete `netman`, con `netman.Run`) y el paquete
  [`gen`](#como-librería-gen). La [API del código generado](#runtime)
  (`Param`, `Register`, `App` y los demás) cambia junto con el código
  que la llama, y se vuelve a generar al actualizar; un cambio incompatible
  en ella también se anota;
- el paquete `netman/mcp`, incluidos los tipos del SDK de MCP que usa en su
  API de prompts, recursos, plantillas y conexiones en memoria. netman fija
  la versión de ese SDK en `go.mod`;
- las directivas `//netman:` y los nombres del código generado que usa una
  aplicación: `netmanHandler` y `newNetmanClient`;
- la salida de `-json` e `-inspect`, que lleva
  [su propia versión](#la-salida-json);
- el catálogo de operaciones que imprime `netman mcp inspect` como JSON v1;
- el formato JSONL y los IDs del [catálogo de código](#catálogo);
- los códigos de los [diagnósticos](#diagnósticos): un código no cambia de
  significado ni se reutiliza. El texto de sus mensajes sí puede cambiar.

El contenido de los archivos generados no es API: `netman_gen.go`,
`netman_gen_test.go`, `netman_scope_gen.go` y `openapi.json` pueden cambiar con cualquier versión, y
por eso se vuelven a generar al actualizar.

### Actualizar

El generador y el runtime son el mismo módulo y van en la misma versión: el
código que genera una versión es para el runtime de esa versión. netman fija
además en su `go.mod` el newman y el tagman con los que se probó, y corre sus
generadores con las versiones del `go.mod` de tu aplicación. Por eso los tres
suben juntos, y después se genera:

```sh
go get github.com/gucodero/netman@latest   # sube newman y tagman a los que requiere
go generate ./...
go test ./...
```

- No subas newman ni tagman por su cuenta: netman lee lo que generan, y solo
  se prueba con las versiones de su `go.mod`.
- Los archivos generados que cambien van en el mismo commit que `go.mod`.
  `netman -check ./...` en CI falla si quedó alguno sin regenerar.
- Antes de actualizar, lee en [CHANGELOG.md](CHANGELOG.md) lo que cambió
  desde tu versión.

#### De `serve()` a `netman.Run()`

Si tu aplicación usaba `serve()`, configura `main` para llamar a
`netman.Run()`. Sin esa llamada, el generador emite NT012 y también NT010
si la app declara `NewmanScope`. Con la entrada actual, una referencia a
`serve()` en el paquete de salida o en sus pruebas es NT011.

1. `go get github.com/gucodero/netman@latest`.
2. En `main.go`, borra `NewmanScope` y su comentario, cambia
   `os.Exit(serve())` por `netman.Run()` y ajusta los imports (`goimports` lo
   hace): `func main() { netman.Run() }`.
3. Si `NewmanScope` y `NetmanConfig` están en una librería que `main` llama
   (`os.Exit(srv.Serve())`), pasa `NetmanConfig` y las directivas
   `//netman:title`, `//netman:version` y `//netman:openapi` al paquete
   `main`, borra `NewmanScope` y la función que envolvía `serve`, y llama a
   `netman.Run()` desde `main`. Con `netman.Run()` en `main` y `NewmanScope`
   todavía en la librería, el error es NT013.
4. En el `AGENTS.md` de la aplicación, cambia la regla de `NewmanScope` («do
   not remove it») y la de «`serve()` is the entry point» por las del
   template nuevo: `main` es `func main() { netman.Run() }`, y `NewmanScope`
   lo declara netman. Si no, un agente los vuelve a poner.
5. Pruebas que llaman a `serve()`: las rutas se prueban con
   `newNetmanClient()` o `netmanHandler()`, y el arranque, con el proceso
   hijo de [Pruebas](#pruebas-netmanclient).
6. El código que corría después de `serve()` (`code := serve(); flush();
   os.Exit(code)`) no tiene lugar con `netman.Run()`, que sale del proceso:
   lo que hay que cerrar va en un módulo de newman, que `netman.Run()` cierra
   con `newmanClose`. Si no alcanza, `netman.Serve` sirve `netmanHandler()`
   sin salir del proceso. Si llamabas a `netman.Main`, usa `netman.Serve`
   con el contexto que controle el apagado.
7. `go generate ./...` y `go test ./...`, y un commit con los archivos
   generados, `netman_scope_gen.go` incluido, y `go.mod`.
   `netman -check ./...` en CI comprueba que estén al día.

## Licencia

[MIT](LICENSE). El gopher del logo y de la ilustración está basado en el Go
Gopher de Renée French, con licencia
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
