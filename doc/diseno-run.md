# Diseño: `netman.Run()` y `NewmanScope` declarado por netman

> **Aprobada el 2026-12-06**, con las recomendaciones de
> [Decisiones](#decisiones). Escrita sobre netman v0.4.1 (newman v0.7.0,
> tagman v0.3.0), antes de escribir el código. Cuando se implemente, este documento pasa a
> ser registro histórico, como [diseno-generadores.md](diseno-generadores.md),
> y la referencia vigente vuelve a ser el [README](../README.md).
>
> Lo que aquí se afirma del código lleva el archivo y la línea de v0.4.1. Lo
> que dice «probado» salió de tres prototipos hechos en copias de los repos,
> que no se tocaron (ver [Evidencia](#evidencia-de-los-prototipos)).
>
> **Los prototipos usaban otra numeración de diagnósticos** que la de la
> [sección 5](#5-diagnósticos), y no coincidían entre sí. Las salidas
> citadas aquí llevan ya los códigos finales: el comportamiento se probó, el
> texto exacto no. Antes de aprobar la propuesta hay que volver a correr con
> los códigos y mensajes finales los casos marcados «probado», y el PR que
> agregue los códigos parte de la tabla de la sección 5, no de los diffs de
> los prototipos.
>
> Revisado el 2026-12-06 por tres revisores (corrección, compatibilidad y
> decisiones de netman); sus hallazgos comprobados contra el código están
> incorporados.

## 1. Resumen

Hoy el `main.go` de una app de netman tiene dos cosas de firma fija que el
usuario escribe a mano:

```go
// Command tareas is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import (
	"context"
	"net/http"
	"os"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with these values.
func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { os.Exit(serve()) }
```

(Es el `main.go` que escribe `netman init`,
`internal/project/template/main.go.tmpl`.)

Con este diseño queda:

```go
// Command tareas is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
```

Por qué:

- **`NewmanScope` es boilerplate de firma fija.** netman solo acepta
  `(ctx context.Context, r *http.Request)` (NT003,
  `internal/analysis/analysis.go:365-367`): el usuario no puede escribir otra
  cosa, así que no aporta nada que la escriba. Lo declara netman.
- **`os.Exit(serve())` no compila antes de generar.** `serve` vive en
  `netman_gen.go`; sin él, `go build` y el editor dan `undefined: serve`.
  netman lo esquiva en la generación con un stub en el overlay
  (`internal/codegen/stub.go`), pero solo en el paquete del directorio donde
  corre (`gen/gen.go:456`), y eso es el primer punto de «Límites» del README
  (README:618-620). Con `netman.Run()`, `main` llama a una función del
  runtime, que existe siempre: compila antes de generar nada.
- **`os.Exit` va por dentro**, como pidió Pablo: `Run` no devuelve.
- **Se quita boilerplate, no semántica.** Las rutas siguen explícitas en sus
  directivas; lo único que deja de escribirse es lo que tiene una sola forma
  posible.

## 2. API nueva del runtime

Un archivo nuevo en la raíz, `run.go`:

```go
// App is what netman_gen.go registers with Register: the pieces of the
// application that Run starts, serves and closes. Generated code fills it;
// it is not meant for applications.
type App struct {
	Start  func() error                 // newmanStart: los singletons eager
	Close  func() error                 // newmanClose
	Config func() (Config, error)       // netmanConfig
	Router func() (http.Handler, error) // netmanRouter
}

// Register records the application that Run serves. netman_gen.go calls
// it from an init function.
func Register(app App)

// Run runs the application that netman_gen.go registered and exits the
// process. It never returns.
func Run()
```

`netman_gen.go` agrega:

```go
func init() {
	netman.Register(netman.App{Start: newmanStart, Close: newmanClose, Config: netmanConfig, Router: netmanRouter})
}
```

### Comportamiento

- **`Run`** hace lo que hoy hace la plantilla de `serve()`
  (`internal/codegen/codegen.go:226-265`), en el mismo orden y con los mismos
  mensajes: `Start` → `Config` → `Router` → `netman.Main(cfg, h)` → `Close`.
  Si `Start`, `Config` o `Router` fallan, llama a `Close` igual. La secuencia
  pasa de una plantilla generada a una función del runtime, `run(App) int`,
  que se prueba con funciones de mentira en `go test -short`, sin correr
  generadores. `Run` es `os.Exit(run(app))`: los `defer` de `run` y de `Main`
  se ejecutan antes de salir.
- **Códigos de salida**, los de hoy más un caso:

  | Código | Cuándo | Mensaje (slog, nivel ERROR) |
  |---|---|---|
  | 0 | apagado ordenado tras SIGINT o SIGTERM | — |
  | 1 | falla el arranque | `netman: starting the application` |
  | 1 | falla `NetmanConfig` | `netman: configuring the server` |
  | 1 | no se puede construir un middleware | `netman: building the router` |
  | 1 | el servidor termina con error | `netman: the server stopped` |
  | 1 | falla el cierre (también tras un 0) | `netman: closing the application` |
  | 1 (decisión 4) | no hay ninguna aplicación registrada | `netman: no application is registered: netman_gen.go is missing or was generated by another version of netman; run go generate ./... in the package of main` |

  El 2 no sirve para separar este caso: es el código con el que Go termina
  un `panic` sin recuperar (por ejemplo, un constructor eager de newman que
  hace `panic` en `newmanStart`, que no los recupera,
  `examples/basic/newman_gen.go:180`) y el de un `flag.FlagSet` con
  `ExitOnError` (probado con Go 1.26.4: `panic` → 2, `flag -nope` → 2). Lo
  que distingue el caso es el mensaje, que es estable.
- **Sin código generado** (antes del primer `go generate`, o con
  `netman_gen.go` borrado): `main` compila, y el binario sale con 1 y el
  mensaje de arriba. El mismo mensaje cubre el caso más común al actualizar:
  un `netman_gen.go` de v0.4.x compila con el runtime nuevo (su `serve` llama
  a `netman.Main`, que sigue existiendo, `server.go:73-82`) pero no tiene
  `init`.
- **`Register`** hace `panic` si se llama dos veces o si al `App` le falta
  una función, como `database/sql.Register`. El código generado no puede
  provocarlo: netman solo escribe el `init` con `Register` cuando el paquete
  de salida se llama `main`, y Go admite un solo `main` por binario. Hace
  falta la condición porque **en v0.4.1 el paquete de salida no tiene que ser
  `main`**: es el de `NewmanScope`, sea cual sea su nombre
  (`internal/analysis/analysis.go:336-349` compara solo la ruta, y newman
  escribe `newman_gen.go` junto a `NewmanScope` en cualquier paquete,
  `newman/gen/gen.go:433-438`). Una app de hoy puede tener `NewmanScope`,
  `NetmanConfig` y `netman_gen.go` en una librería `srv` con
  `func Serve() int { return serve() }`, y hasta dos de esas librerías en
  un mismo binario (probado con v0.4.1: genera, compila y responde). Con un
  `init` en cada una, ese binario haría `panic` al arrancar (probado con el
  prototipo: `panic: netman: Register called twice` en
  `srv2/netman_gen.go:16`). En un paquete de salida que no es `main` netman
  sigue generando solo `serve`, como hoy, con avisos (sección 6). Lo único
  que queda para el `panic` es una llamada a mano (decisión 6).
- **`Run` en un test:** no se detecta. Un test que llama a `main()` con
  código generado registrado no termina con el `panic` de `os.Exit`: se queda
  sirviendo hasta el `-timeout` de `go test` (10 minutos por defecto), o sale
  con 1 si el puerto está ocupado (probado: `INFO netman: listening` y
  después `panic: test timed out after 15s`). El
  `panic: unexpected call to os.Exit(0) during test` de Go solo aparece si
  el proceso recibe una señal, y con `os.Exit(1)` no aparece. Importar
  `testing` en el runtime para detectarlo lo metería en todos los binarios
  (ver [Alternativas](#alternativas-descartadas)). Se documenta: las pruebas
  de rutas usan `newNetmanClient()` y `netmanHandler()`, que no cambian, y
  las del arranque corren el binario de pruebas en un proceso hijo (como
  `configerr`, sección 7).
- **Los `defer` de `main` no corren**, porque `Run` sale del proceso. Se
  documenta: lo que hay que cerrar es un módulo de newman, que `Run` cierra
  con `newmanClose`. `main` puede seguir teniendo otras ramas antes de
  `netman.Run()` (un subcomando que usa `newmanStart` y `newmanClose`, como
  dice el README, 377-382).
- **`netman dev`** le sigue pasando `NETMAN_LISTENER_FD` y
  `NETMAN_PARENT_FD`, que lee `netman.Serve` (`server.go:98-150`), al que se
  llega por `Run` → `run` → `Main` → `Serve`, como hoy por `serve` → `Main`.
  Pero cambia en dos cosas (sección 4, `internal/dev`):
  - Hoy compila `.` de su directorio (`internal/dev/dev.go:331-333`, `:359`,
    con `Dir: cwd` en `cmd/netman/commands.go:73`). Con la regla del paquete
    de salida, `netman dev` desde la raíz con `main` en `cmd/app` genera bien
    en `cmd/app` y después compila la raíz: si es una librería,
    `go build -o exe .` escribe un archivo `ar` y el arranque falla con
    `exec format error`; si no hay Go, falla el build; si es otro
    `package main`, arranca otro programa sin avisar (probado:
    `file` dice `current ar archive`). Pasa a compilar el directorio del
    paquete de salida (el de `netman_gen.go` en `res.Files`), que es también
    el `mainDir` de `scan`.
  - `shape` (`dev.go:503-509`) no hashea los cuerpos de las funciones, porque
    «es lo único que los generadores no leen». Con este diseño sí leen
    cuerpos: el paquete de salida sale de la llamada a `netman.Run` dentro
    de `main`, y NT011 de los usos de `serve`. Pasar de `os.Exit(serve())` a
    `netman.Run()` no dispararía la generación. `shape` hashea completos los
    archivos de `package main`, y el comentario cambia.

### Por qué respeta las decisiones

- **Sin reflection:** el código generado le pasa al runtime valores de
  función con tipo, en un `init`, como los drivers de `database/sql`. Nada se
  busca por nombre en tiempo de ejecución. El runtime solo suma `sync` y
  `log/slog` de la librería estándar: `TestDependencies` (`deps_test.go:14`)
  sigue pasando (probado).
- **Una sola forma:** `main` es `func main() { netman.Run() }`. `serve()`
  queda obsoleto en v0.5.0 (aviso NT011) y desaparece en v0.6.0 (error), y un
  `NewmanScope` de la aplicación sigue el mismo camino (NT010; fuera del
  paquete de salida, NT013, error desde v0.5.0).
- **Seguro por defecto:** los defaults del servidor no cambian; `Run` usa
  `Main` y `Serve` como hoy.
- **Pensado para agentes:** cada paso de la migración tiene un código estable
  con el texto exacto que hay que poner en `details`.

### Qué pasa con `serve()`

- **v0.5.0:** se sigue generando, igual que hoy, con un párrafo
  `// Deprecated: main calls netman.Run(), which serves what init registers.`
  (el editor lo tacha). Las apps que no migraron siguen compilando y
  funcionando. Usarlo es el aviso NT011.
- **v0.6.0:** deja de generarse. El stub lo sigue declarando
  (`func serve() int { return 0 }`, `stub.go:29`), para que un uso que quedó
  **en el paquete que llama a `Run`** (otra rama de `main`, o sus pruebas)
  dé NT011, ahora error, con la corrección, en vez de un `undefined: serve`
  de tagman (TM001). No cubre el caso principal de una app de v0.4.x, que
  no llama a `Run`: ahí no hay paquete de salida y sale NT012 antes de
  tagman, con el detalle de reemplazar `os.Exit(serve())` (sección 6, «Las
  apps de v0.4.x en v0.6.0»). Tampoco cubre un `serve` envuelto en una
  librería (`srv.Serve`): esa librería ya no es el paquete de salida y da
  TM001; el detalle de NT012 y el de NT010 lo anticipan. `serve` sigue
  reservado (NT005, `internal/analysis/analysis.go:35`).
- **`netman.Main`:** en v0.5.0 lo usan `run` y el `serve` obsoleto. En v0.6.0
  ya no lo llama ningún código generado (decisión 5).

## 3. `NewmanScope` declarado por netman

### Dónde se declara

En un archivo generado propio, **`netman_scope_gen.go`**, de contenido fijo:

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

- Los nombres de import empiezan con `netman`, que está reservado (NT005,
  `analysis.go:39-41`): no chocan con ninguna declaración del paquete (en Go,
  un nombre de import no puede repetir uno del paquete).
- **Por qué un archivo propio y no dentro de `netman_gen.go`:** newman lee el
  archivo del overlay, y sus posiciones (NM404, `program.newman.scope` de
  `-inspect`) son las de ese contenido. Dentro de `netman_gen.go`, newman ve
  el stub y no el archivo real, y las posiciones no coinciden: probado, NM404
  salía en `netman_gen.go:12:39` cuando la función real estaba en la línea 17.
  Con un archivo fijo, lo que newman lee en el overlay es byte a byte lo que se
  escribe (probado: `netman_scope_gen.go:12:45`, la línea real). Además el
  stub de `netman_gen.go` y `Generate` no cambian (decisión 2).

### Cómo lo ve newman

Sin ningún cambio en newman:

- newman busca `NewmanScope` por nombre entre las funciones de los paquetes
  que carga (`newman/internal/analysis/analysis.go:217`, `ScopeName` en :34),
  y los carga con el overlay que le pasa netman (`gen/gen.go:142`).
- Escribe `newman_gen.go` junto a `NewmanScope` cuando no hay
  `NewmanApplication` (`newman/gen/gen.go:430-438`).
- El overlay ya es contrato: «`Config.Overlay` son archivos que todavía no
  existen en disco» (newman README:1382; `Config.Overlay` en
  `newman/gen/gen.go:72-75`).
- El código de newman nunca llama a `NewmanScope`: solo copia sus parámetros
  en `newmanBeginScope`.

Probado desde cero, sin ningún archivo generado en disco y con `NewmanScope`
solo en el overlay: se escriben los 7 archivos, `newman_gen.go` trae
`newmanBeginScope(ctx context.Context, r *http.Request)`, y `go test`,
`go vet` y `-check` pasan.

tagman tampoco cambia: recibe `netman_scope_gen.go` en el overlay como hoy
recibe el stub (`gen/gen.go:126`).

### El paquete de salida

Hoy el paquete de salida es el de `NewmanScope`: newman pone ahí
`newman_gen.go`, y netman sus archivos al lado (`gen/gen.go:165-166`). Sin un
`NewmanScope` de la app, netman tiene que elegirlo **antes** de correr tagman,
porque tiene que saber dónde poner `netman_scope_gen.go` en el overlay.

**Regla:** el paquete de salida es el único paquete `main` de los patrones
que nombra `Run` del runtime (`<nombre del import de github.com/gucodero/netman>.Run`;
se ignoran los imports `_` y `.`). Si ninguno lo nombra, el que declara
`NewmanScope` (una app de antes; aviso NT010), que en v0.5.0 puede no ser
`main`: ahí netman genera `serve` y no el `init` (sección 2, `Register`).
En v0.6.0 ese respaldo desaparece: el paquete de salida tiene que ser `main`.

- Se detecta solo con el parser, en `ownFiles` (`gen/gen.go:391`), que ya
  lista los paquetes y parsea archivos: no cuesta otra corrida de `go list`.
- **Un archivo que no parsea no da NT012.** Un `main.go` a medio escribir es
  lo normal con `netman dev`. Hoy `ownFiles` lo salta («tagman reports it»,
  `gen/gen.go:486-488`) porque tagman corre después. Si la regla cortara con
  NT012, el error de sintaxis no se informaría nunca, y el detalle («write
  main as...») llevaría a un agente a reescribir un `main` que ya está bien
  (probado con el prototipo: `func helper() { x := }` junto a
  `func main() { netman.Run() }` da solo NT012). `findOut` parsea con
  `parser.AllErrors` y busca `Run` en el AST parcial; si no lo encuentra y
  algún archivo de un paquete `main` raíz no parseó, no informa NT012 ni
  NT013: la corrida sigue sin paquete de salida hasta tagman, que informa el
  error de sintaxis. Fixture: `main.go` con un error de sintaxis y
  `netman.Run()` → el error de sintaxis, no NT012.
- Es explícito: la marca es la línea que el usuario escribe en `main`.
- El stub de `netman_gen.go` y `netman_scope_gen.go` van al paquete de
  salida, esté o no en el directorio donde corre netman. Hoy el stub va solo
  al paquete de `cfg.Dir` (`gen/gen.go:456-458`).

| Caso | Hoy (v0.4.1) | Con la regla |
|---|---|---|
| `main` en la raíz, `go generate ./...` desde ahí | funciona | funciona (probado) |
| `main` en `cmd/app`, `netman ./...` desde la raíz, primera generación | `cmd/app/main.go:11:23: tagman: undefined: serve (TM001)` (probado) | genera en `cmd/app` (probado) |
| `netman -check ./...` desde la raíz con `cmd/app` | igual que arriba si falta `netman_gen.go` | 0 (probado) |
| `cmd/app` (llama a `Run`) y `cmd/tool` (otro `main`) | — | elige `cmd/app` (probado) |
| dos paquetes `main` llaman a `Run` | — | NT012; nombrando uno solo (`-check ./cmd/app ./tasks`), 0 (probado) |
| `go generate` desde `cmd/app` con `./...` y controllers fuera | NT008 y NT006 | igual: NT008 y NT006 (probado) |
| ningún `main` llama a `Run` ni hay `NewmanScope` | NT003 | NT012 (probado) |
| el `main` se mueve de paquete | — | escribe en el nuevo y borra `netman_gen.go`, `netman_gen_test.go`, `openapi.json` y `netman_scope_gen.go` del viejo (probado). El `newman_gen.go` viejo queda, como hoy |
| netman corre en un paquete que no es `main` (`hello/`) | NM003 | NT012: no llama a `Run` (con la alternativa de exigir solo `NewmanScope` en el stub, generaba una app entera en `hello/`, probado) |
| `main.go` con un error de sintaxis y `netman.Run()` | el error de sintaxis (tagman) | el error de sintaxis (tagman), no NT012 (falta probarlo con el cambio de `findOut`) |
| `NewmanScope` en una librería `srv` y `main` con `os.Exit(srv.Serve())` (v0.4.x) | funciona (probado) | v0.5.0: genera en `srv`, solo `serve`, sin `init`, con NT010 y NT011 que dicen que hay que pasar a `main`. v0.6.0: NT012 |
| `netman dev` | corre en el directorio de `main` | igual; suma `netman_scope_gen.go` a los archivos que no vigila |
| `netman dev` desde la raíz con `main` en `cmd/app` | primera generación: TM001; después compila la raíz (librería: `exec format error`) | genera en `cmd/app` y compila `cmd/app` (sección 2) |
| `netman init` | escribe en el directorio actual | igual, con el `main.go` nuevo |

### La app que ya declara `NewmanScope`

Si netman pone su `NewmanScope` y la app tiene el suyo, tagman da
`netman_gen.go:12:6: tagman: NewmanScope redeclared in this block (TM001)`
(probado). Por eso `ownFiles` busca un `NewmanScope` de la app al parsear,
antes de tagman:

- **En el paquete de salida:** aviso NT010, netman no escribe
  `netman_scope_gen.go` (y borra el que haya) y se usa el de la app, como hoy.
  NT003 sigue revisando sus parámetros. Si ese paquete no es `main` (el
  respaldo de una app de v0.4.x), NT010 lleva otro detalle: pasar
  `NewmanScope`, `NetmanConfig` y las directivas de la API a `main`, que
  llama a `netman.Run()`.
- **En otro paquete que el de salida:** error NT013 (newman vería dos,
  NM107). Es un código propio, no NT012 ni NT010: ahí sí hay un paquete de
  salida, y la severidad es la del código (`internal/diag/diag.go:42-49`),
  así que NT010, aviso en v0.5.0, no puede cubrir un caso que tiene que ser
  error.
- **Sin paquete de salida** (NT012): el `NewmanScope` de la app se informa en
  la misma corrida, como NT010, para que el agente tenga todas las
  correcciones a la vez.
- **En v0.6.0:** NT010 pasa a error, y `ownFiles` corta antes de tagman, como
  hoy con NT005 (`gen/gen.go:114-116`), salvo el caso del archivo que no
  parsea (arriba).

Un `netman_scope_gen.go` con la cabecera que está en otro paquete se reduce
en el overlay a su cláusula `package` y se borra, como los `netman_gen.go`
viejos (probado).

## 4. Cambios por repo

### newman

**Ningún cambio de código ni versión nueva.** netman pasa a depender de que
un `NewmanScope` que solo está en `Config.Overlay` cuente como declarado, y
eso ya sale de que el overlay se lee «como si estuviera en disco». Para que
quede fijado como contrato (opcional, sin tag):

- una prueba en `newman/gen/gen_test.go`: un `NewmanScope` solo en el overlay
  hace que `newman_gen.go` vaya a su directorio;
- una frase en «Como librería» del README de newman, cerca de la línea 1382.

### tagman

Ningún cambio.

### netman

**Runtime (raíz)**

- `run.go` (nuevo): `App`, `Register`, `Run`, `run(App) int` y
  `var exit = os.Exit` para las pruebas. No hay `run`, `Run` ni `exit` en la
  raíz hoy.
- `run_test.go` (nuevo): fallos de `Start`, `Config` y `Router` (1, y `Close`
  llamado una vez); apagado por señal (0, o 1 si `Close` falla); `Run` sin
  registro (el código de la decisión 4 y el mensaje); registro doble y `App`
  incompleto (panic).
- `server.go:73-75`: el comentario de `Main` deja de decir que `serve` lo
  devuelve desde `main`.
- `doc.go:14`: `Register` y `App` se suman a la lista de la API del código
  generado; un párrafo para `Run`.

**`internal/codegen`**

- `codegen.go:67-79` (`Generate`): `g.register()` escribe el `init` con
  `netman.Register`, **solo si el paquete de salida se llama `main`**. En
  v0.5.0, `g.serve()` sigue, con `// Deprecated:`. En v0.6.0 se quita (y el
  paquete de salida ya es siempre `main`).
- `codegen.go:1` (comentario de paquete), `codegen.go:226-230` y `:295-298`
  (comentarios de `serve` y `netmanHandler`): dejan de decir
  `os.Exit(serve())` y «serve uses netmanRouter».
- Nuevo `scope.go`: `const ScopeFilename = "netman_scope_gen.go"` y
  `func Scope(pkg string) []byte`, de contenido fijo.
- `stub.go`: sin cambios en v0.5.0. En v0.6.0 sigue declarando `serve`
  aunque `Generate` ya no lo haga; su comentario lo explica.

**`gen`**

- `gen.go`, `ownFiles` (:391-498) y `own` (:350-373): `findOut` elige el
  paquete de salida con la regla de la sección 3 (con `parser.AllErrors` y
  sin NT012 si un archivo de `main` no parsea), detecta el `NewmanScope` de
  la app y reporta NT010, NT012 y NT013 en una lista nueva `own.app`, todos
  en la misma corrida. El stub va al paquete de salida.
  `netman_scope_gen.go` entra en el overlay (si la app no declara
  `NewmanScope`), y los de otros paquetes se reducen a la cláusula
  `package`.
- `gen.go`, `run` (:98-189): corta antes de tagman si `own.app` trae errores
  (como con `own.reserved`, :114); agrega `netman_scope_gen.go` a `Files` y
  borra los viejos.
- `gen.go`, `verify` (:574): `netman_scope_gen.go` cuenta como archivo de
  netman: si no compila, es NT901.
- `gen.go`, `testNames` (:506): además busca usos de `serve` en los
  `_test.go` del paquete de salida → NT011. El análisis no carga las
  pruebas, así que sin esto un test que usa `serve` solo fallaría en
  v0.6.0, con un `undefined: serve` que `verify` además descarta, porque
  está en un `_test.go` del usuario (`gen/gen.go:611-618`). Hoy `testNames`
  parsea con `parser.SkipObjectResolution` (:535), y así no se distingue el
  `serve` generado de uno local del test (`serve := func(...) {...}`), que
  es Go válido: NT005 solo prohíbe `serve` en el bloque del paquete. Para
  esta búsqueda se parsea **sin** `SkipObjectResolution` y cuenta todo
  `*ast.Ident` `serve` de `file.Unresolved` (el que el archivo no resuelve,
  o sea del paquete), sea llamada o no (`f := serve` también). Fixture: un
  `serve` local en un test, que no da NT011.

**`internal/analysis`**

- `analysis.go:206-210` (`Load`): «no NewmanScope found» ya no es algo del
  usuario; pasa a NT901 («newman found no NewmanScope, which netman
  declares»).
- `analysis.go:351-379` (`checkProgram`): recorre `TypesInfo.Uses` del
  paquete de salida; un uso de `serve` cuyo objeto está en un stub
  (`a.cfg.Stubs`), hecho desde un archivo que no es generado, es NT011 en la
  posición del uso (probado: sale en la primera generación y con un
  `netman_gen.go` ya escrito). Mensaje nuevo de NT004 (:356).
- `analysis.go:239` (NT006), `handler.go:144,153,169` (NT103),
  `handler.go:677` (NT303) e `internal/openapi/openapi.go:69`: dejan de
  nombrar `serve()` y `NewmanScope` (ver sección 5).
- `analysis.go:32-35` (`reserved`): `serve` sigue reservado mientras el stub
  lo declare. El comentario lo dice.
- `analysis_test.go:86` (`TestGeneratedNames`) y `gen/gen_test.go:363`
  (`TestStub`): ignoran `init`, que no declara ningún identificador. Hoy
  fallan con él: `netman declares init, which IsReserved does not reserve`
  (probado). En v0.6.0, `TestStub` admite `serve` en el stub sin estar en el
  archivo real.

**`internal/diag`**

- `codes.go`: NT010, NT011, NT012 y NT013 (sección 5), con sus títulos;
  NT003 y NT004 con título nuevo.
- `codes_test.go:54` (`noFixture`): en v0.6.0, NT003 deja de salir y se
  excusa ahí como retirado.

**`internal/project`**

- `template/main.go.tmpl`: el `main.go` nuevo de la sección 1.
- `template/AGENTS.md.tmpl:79-81`: «`main` is `func main() { netman.Run() }`.
  netman declares `NewmanScope` in `netman_scope_gen.go` (each request brings
  its `context.Context` and `*http.Request`): do not declare it, nor
  `NewmanApplication`.» Sin bloque ```` ```go ````: `TestAgentsExamples` mete
  cada bloque en `package users`.
- `testdata/agents/main.go` y `testdata/readme/main.go`: `netman.Run()`.
- `readme_test.go:93`: `imports(blocks[1], "main", "github.com/gucodero/netman")`.
- `project_test.go:25`: la lista de `TestInit` suma `netman_scope_gen.go`.

**`internal/dev`**

- `dev.go:446-449` (`generated`): suma `codegen.ScopeFilename`; si no,
  escribirlo dispara otro ciclo (`TestGenerated`, `dev_test.go:205`, lo
  exige). El comentario «as serve() runs it» cambia.
- `dev.go:331-333` y `buildArgs` (:354-360): compila el directorio del
  paquete de salida (el de `netman_gen.go` en `res.Files`, guardado para los
  ciclos que no generan), no `.`; ese directorio es el `mainDir` de `scan`
  (:461). La app arranca en `d.dir`, como hoy.
- `dev.go:503-536` (`shape`): un archivo de `package main` se hashea
  completo; el comentario deja de decir que los generadores no leen
  cuerpos. Prueba: cambiar `os.Exit(serve())` por `netman.Run()` dispara la
  generación.

**`cmd/netman`**

- `main_test.go:48` y `:187`: 7 archivos en vez de 6. `-explain` muestra los
  códigos nuevos sin cambios de código. La salida `-json` no cambia de forma:
  `version` sigue en 1.

## 5. Diagnósticos

Nuevos:

| Código | Severidad | Título (README) | Mensaje |
|---|---|---|---|
| NT010 | aviso en v0.5.0, error en v0.6.0 | La aplicación declara NewmanScope, que declara netman: sobra | `NewmanScope is declared by netman, in netman_scope_gen.go; delete this one` |
| NT011 | aviso en v0.5.0, error en v0.6.0 | El código llama a serve(): main llama a netman.Run() | `serve() is deprecated: netman_gen.go registers the application, and netman.Run() runs it` |
| NT012 | error | No se sabe en qué paquete generar la aplicación: ningún paquete main de los analizados llama a netman.Run, o lo llaman varios | ver abajo |
| NT013 | error | La aplicación declara NewmanScope en un paquete que no es el de main | `NewmanScope is declared in X, but netman.Run is called in Y, where netman declares it; delete this one` |

Esta es la numeración final. Los prototipos usaban otra (`run`: NT010 =
llamada a `serve`; `scope`: NT010 = sin `Run`, NT011 = varios, NT012 =
`NewmanScope` declarado, y el de otro paquete como NT003): no se copia de
sus diffs.

- **NT010**, en la posición del `NewmanScope` de la app. Details: `each
  request brings its context.Context and *http.Request; netman begins the
  scope of newman with them`, `if AGENTS.md says to keep NewmanScope,
  replace that rule: netman declares NewmanScope in netman_scope_gen.go`, y
  en v0.5.0 `a later version of netman rejects it`. Si el paquete no es
  `main` (el respaldo de v0.4.x), además: `the application is generated in
  the package main that calls netman.Run(): move NetmanConfig and the
  //netman:title, //netman:version and //netman:openapi directives there,
  and delete NewmanScope`. En v0.5.0 netman usa el `NewmanScope`
  de la app y no escribe `netman_scope_gen.go`.
- **NT011**, en la posición del uso. El detalle depende de dónde está:
  - en `package main`: `write main as: func main() { netman.Run() }`;
  - en un `_test.go`: `to test routes, use newNetmanClient() or
    netmanHandler(); to test how the application starts, run the test binary
    as a subprocess that calls main(), as gen/testdata/configerr does`;
  - en un paquete que no es `main` (`srv.Serve`): `move NewmanScope,
    NetmanConfig and the directives of the API to the package main, which
    calls netman.Run()`;
  - siempre: `if AGENTS.md says that serve() is the entry point, replace
    that rule: main calls netman.Run()`.

  Probado en v0.5.0 (con el prototipo `run`, que lo numeraba NT010):
  `main.go:24:23: netman: warning: serve() is deprecated: ...`, genera
  igual, y `-check -json` da `ok: true` con el aviso. Falta volver a
  correrlo con NT011 y los detalles de arriba.
- **NT012**, dos mensajes con el mismo significado (no hay un único paquete
  `main` que llame a `netman.Run`):
  - ninguno: `no package main among the analyzed packages calls netman.Run;
    netman generates the application in the one that does`. Details:
    `write main as: func main() { netman.Run() }`, `if main calls
    os.Exit(serve()), replace it with netman.Run()`, `netman ./... analyzes
    the packages below the current directory: run it from the directory of
    main or from the root of the module`. No sale si un archivo de un
    paquete `main` no parsea (sección 3).
  - varios: `packages a, b call netman.Run; netman generates one application
    per run`. Details: `name the packages of one application, as in netman
    ./cmd/api ./internal/...`.
- **NT013**, en la posición del `NewmanScope`. Es error desde v0.5.0:
  netman declara el suyo en el paquete de salida, y newman vería dos
  (NM107). Details: los de NT010 sobre `AGENTS.md`.

Cada uno necesita su fixture en `gen/testdata` (`TestEveryCodeHasFixture`,
`internal/diag/codes_test.go:64`) y su fila en la tabla del README
(`TestREADME`, `codes_test.go:13`). En v0.5.0 el párrafo de avisos
(README:672) pasa a «NT006, NT008, NT010, NT011, NT107, NT206 y NT207».

Que cambian:

| Código | Antes | Después |
|---|---|---|
| NT003 | título «Falta NewmanScope(...), o tiene otros parámetros» | «El NewmanScope de la aplicación no tiene los parámetros (ctx context.Context, r *http.Request)». El caso «no NewmanScope found» pasa a NT901. En v0.6.0 deja de salir (retirado) |
| NT004 | `generated serve() is its entry point; call it from main as os.Exit(serve())`; título «...su entrada es serve()» | `netman.Run() is its entry point; write main as func main() { netman.Run() }`; título «...su entrada es netman.Run()» |
| NT006 | `serve() answers 404 to every request` | `the application answers 404 to every request` |
| NT103 | `net/http would refuse both when serve() starts` | `... when the server starts` |
| NT107 (`openapi.go:69`) | `serve() serves both` | `the server serves both` |
| NT303 | `a value of NewmanScope` | `a value of the request (context.Context or *http.Request)` |

Los mensajes de newman que nombran `NewmanScope` (NM401, NM404…) quedan como
están: siguen siendo ciertos, y apuntan a `netman_scope_gen.go`.

**Severidad que sube.** `codes.go:8-9` dice que un código no cambia de
significado ni se reutiliza; la severidad sale del registro (`diag.go:49`) y
no es parte del significado. Que NT010 y NT011 pasen de aviso a error en
v0.6.0 se marca **Incompatible** en el CHANGELOG (decisión 3).

## 6. Compatibilidad y migración

### Las apps de hoy en v0.5.0

| La app tiene | Qué pasa |
|---|---|
| `NewmanScope` y `os.Exit(serve())` | genera como hoy, con NT010 y NT011 (probado). El paquete de salida es el de su `NewmanScope` |
| `NewmanScope` y `netman.Run()` | NT010; genera y funciona (probado) |
| sin `NewmanScope` y `os.Exit(serve())` | NT012, con el detalle de reemplazar `serve` |
| sin `NewmanScope` y `netman.Run()` | la forma nueva |
| un test que usa `serve` | NT011 (por `testNames`), con el detalle de las pruebas |
| `NewmanScope`, `NetmanConfig` y `serve` en una librería `srv`; `main` con `os.Exit(srv.Serve())` | genera como hoy en `srv`: `serve`, sin `init`. NT010 y NT011 con el detalle de pasar a `main` (falta probarlo con los detalles finales; el prototipo daba NT011 con el detalle de `main`, que ahí no aplica) |
| dos librerías así en un binario | igual que arriba en cada una; sin `init`, no hay `panic` de `Register` |
| `main` con `netman.Run()` y `NewmanScope` en `srv` | NT013 |

`netman -check ./...` en CI falla hasta regenerar, como en cualquier
actualización: hay un archivo nuevo, `netman_scope_gen.go`, y `netman_gen.go`
cambia.

### En v0.6.0

- `serve` deja de generarse; usarlo es NT011, error.
- Un `NewmanScope` de la app es NT010 (o NT013 fuera del paquete de salida),
  error. NT003 deja de salir.
- Sin la app de antes, ya no hay paquete de salida «por `NewmanScope`»: solo
  `netman.Run`, y el paquete de salida tiene que ser `main` (**Incompatible**
  para las apps con el paquete de salida en una librería).

### Las apps de v0.4.x en v0.6.0

Saltar de v0.4.x a v0.6.0 es lo normal con `go get @latest`. Sin
`netman.Run` no hay paquete de salida, así que `ownFiles` corta antes de
tagman: NT011, que sale del análisis, no llega. Por eso NT012 lleva el
detalle de `serve`, y el `NewmanScope` de la app sale en la misma corrida.

| La app tiene | Qué ve en v0.6.0 |
|---|---|
| `NewmanScope` y `os.Exit(serve())` en `main` | NT012 (con el detalle de reemplazar `serve`) y NT010, juntos |
| `NewmanScope` en `srv`, `main` con `os.Exit(srv.Serve())` | NT012 y NT010 (con el detalle de pasar a `main`), juntos. Al poner `netman.Run()` en `main` sin mover nada: NT013 |
| `NewmanScope` y `netman.Run()` en `main` | NT010, error |
| `netman.Run()` sin `NewmanScope` y un test que usa `serve` | NT011, error |

Un fixture `legacy` (la forma de v0.4.x) fija la primera fila con su golden.

### Pasos para quien actualiza

1. `go get github.com/gucodero/netman@v0.5.0`.
2. En `main.go`: borrar `NewmanScope` y su comentario, cambiar
   `os.Exit(serve())` por `netman.Run()` y ajustar los imports (goimports lo
   hace).
3. Si `NewmanScope` y `NetmanConfig` están en una librería que `main` llama
   (`os.Exit(srv.Serve())`): pasar `NetmanConfig` y las directivas
   `//netman:title`, `//netman:version` y `//netman:openapi` al paquete
   `main`, borrar `NewmanScope` y la función que envolvía `serve`, y llamar a
   `netman.Run()` desde `main`.
4. En el `AGENTS.md` de la app, cambiar la regla de `NewmanScope` y la de
   «`serve()` is the entry point» por la del template nuevo. La de hoy dice
   «do not remove it» (`AGENTS.md.tmpl:79-81`): un agente lo volvería a
   poner. Los detalles de NT010 y NT011 lo recuerdan.
5. Pruebas que llaman a `serve()`: las de un error de `NetmanConfig` o del
   router comprueban el `panic` de `newNetmanClient()` (como ya hace
   `configerr`); las del código de salida corren el binario de pruebas en un
   proceso hijo con `main()` (sección 7, `configerr`). Lo mismo va en
   «Pruebas» del README.
6. Código que corría después de `serve()` (`code := serve(); flush();
   os.Exit(code)`), que `Run` no permite: lo que hay que cerrar va en un
   módulo de newman con `Close`, que `Run` cierra; si no alcanza,
   `netman.Serve` con `netmanHandler()` sirve sin salir del proceso.
7. `go generate ./...` y `go test ./...`; commit de los archivos generados,
   `netman_scope_gen.go` incluido, con `go.mod`. `netman -check ./...` en CI
   (ver [Riesgos](#riesgos)).

Los pasos van en «Actualizar» del README y en el CHANGELOG. No hay un
`netman fix` (ver [Alternativas](#alternativas-descartadas)).

### CHANGELOG

```markdown
## [0.5.0]

### Agregado

- `netman.Run()`: la entrada de una aplicación, que ya no devuelve. `main`
  es `func main() { netman.Run() }` y compila antes de generar. Sirve lo que
  `netman_gen.go` registra en un `init` con `netman.Register` (`netman.App`),
  y sale con 0, o con 1 si algo falla o si no hay código generado (con un
  mensaje propio).
- netman declara `NewmanScope` en `netman_scope_gen.go`, un archivo
  generado nuevo: la aplicación ya no lo escribe.
- El paquete de salida es el paquete `main` que llama a `netman.Run`: netman
  puede generar desde la raíz del módulo con `main` en `cmd/app`. Antes, la
  primera generación daba `undefined: serve` (TM001). `netman dev` compila
  ese paquete.
- Diagnósticos NT010 y NT011 (avisos), NT012 y NT013.

### Cambiado

- `serve()` queda obsoleto: se sigue generando, y usarlo es NT011. Las
  pruebas que lo llaman tienen otra forma en «Actualizar».
- Si el paquete de `NewmanScope` no es `main`, netman genera `serve` como
  antes, sin `init`: hay que pasar la aplicación a `main` antes de v0.6.0.
- `netman init` escribe el `main.go` nuevo y su `AGENTS.md` dice que
  `NewmanScope` lo declara netman. Cómo actualizar el de tu aplicación está
  en «Actualizar».
- NT003 solo sale por los parámetros de un `NewmanScope` de la aplicación.
  Mensajes de NT004, NT006, NT103, NT107 y NT303.

## [0.6.0]

### Cambiado

- **Incompatible:** `serve()` ya no se genera; llamarlo es NT011, ahora
  error.
- **Incompatible:** un `NewmanScope` de la aplicación es NT010, ahora error.
  NT003 ya no se informa.
- **Incompatible:** el paquete de salida tiene que ser el paquete `main` que
  llama a `netman.Run`; una aplicación con `NewmanScope` en una librería da
  NT012.
- **Incompatible** (decisión 5): `netman.Main` deja de estar
  exportado; usa `netman.Serve`.
```

### Versiones

- **netman v0.5.0:** todo lo de arriba, sin nada incompatible: las apps de
  hoy siguen generando, con avisos, también las que tienen el paquete de
  salida en una librería (por eso el `init` solo va en `main`).
- **netman v0.6.0:** los avisos pasan a error y `serve` deja de generarse.
- **newman y tagman:** sin versión nueva. netman sigue requiriendo newman
  v0.7.0 y tagman v0.3.0.

## 7. Impacto en docs, ejemplo, fixtures, init, dev y la guía

| Qué | Cambio | Tamaño |
|---|---|---|
| Código Go de netman | runtime, codegen, gen, analysis, diag, project, dev, cmd (sección 4) | unos 10 archivos, 250-350 líneas, más las pruebas de `run_test.go` |
| `gen/testdata` | 36 de los 37 fixtures declaran `NewmanScope` y llaman a `os.Exit(serve())`; se reescriben con un script (sin `os`, con `netman`; `context` y `net/http` solo si se usan). `noscope` (`NewmanApplication` sin `Run`) espera **solo NT012**: NT012 corta en `ownFiles`, antes de tagman, y NT004 sale de `checkProgram`, después de newman (`internal/analysis/analysis.go:352-354`); hoy su golden trae solo NT003, porque `Load` termina antes de `checkProgram`. NT004 lo cubre `hasapp` migrado a `netman.Run()` (con `NewmanApplication` y sin `NewmanScope` propio), que llega a `checkProgram`: hay que confirmarlo con un prototipo antes de fijar los goldens. Fixtures nuevos para NT010, NT011 (en `main`, en un test y en una librería), NT012, NT013, `NewmanScope` en una librería (v0.5.0), un `main.go` que no parsea, un `serve` local en un test (sin NT011) y `legacy` para v0.6.0 | 25 de 27 `diagnostics.golden` cambian (se corren las líneas de `main.go`); solo `foreignspec` y `unexported` quedan igual. `go test ./gen -update` |
| `configerr` y `routererr` | sus `main_test.go` llaman a `serve()` y esperan 1. Pasan a un `TestMain` que corre `main()` con `FIXTURE_RUN_MAIN=1`, y una prueba que lanza `os.Args[0]` con `-test.run=^$` y `PORT=0`, y comprueba 1 y el mensaje | probado: pasan en unos 5 s |
| `gen/gen_test.go` | `:221` y `:243` (6 → 7 archivos; `func serve() int` → `netman.Register`), `:508`, `TestStaleElsewhere` y `TestSpecOwner` (`:840`, `:872`, `:893` usan `func serve() int` como contenido de un stub viejo: siguen valiendo) | pocas líneas |
| `examples/basic` | `main.go:20-24` (sin `NewmanScope` ni `context`; `os` y `net/http` se quedan), el comentario de `NetmanConfig` («serve calls it once»), y se regenera | 1 archivo más (`netman_scope_gen.go`) |
| `netman init` | template de `main.go` y `AGENTS.md` (este además dice que CI corre `netman -check ./...`), testdata | 4 archivos |
| `netman dev` | un nombre más en `generated`, compilar el paquete de salida, `shape` con los archivos de `main` completos, y sus pruebas | unas 30 líneas |
| README | estado (13), init (43), «Empezar» y «En un módulo que ya existe» (`netman -check ./...` en CI, ver Riesgos; paso 3, 136-138), «Cómo se ve» (110-118), «junto a NewmanScope» (249, 452), «serve()» (322, 406, 420), «Lo que se genera» (361-386), «Runtime»: Servidor y API del código generado (231-240, con `Register` y `App`), «Pruebas» (el proceso hijo para probar el arranque), NT004/NT005 (525-528), «Límites» (617-620: el primer punto desaparece), tabla y avisos (645-672), «Versiones» (746-756: `serve` obsoleto, `netman.Run`, y `netman_scope_gen.go` en la lista de archivos generados que no son API), «Actualizar» (pasos de migración) | unas 17 secciones |
| CHANGELOG, `AGENTS.md` del repo (:96 nombra los fixtures sin controllers; :205 nombra `serve` como API) | entradas de la sección 6 | — |
| `site/src` | 25 archivos nombran `serve()` o `NewmanScope` (guías, referencia, tutorial, `DiagnosticsExplorer.astro`). `src/data/diagnostics.json` se regenera con `npm run diagnostics` | 25 archivos |
| `site/tutorial` | 13 pasos: `main.go` (dos variantes), `netman_gen.go` regenerado, `netman_scope_gen.go` nuevo, `AGENTS.md` (copias del template), y `PASOS.md`. Se comprueba con `npm run verify` (`scripts/verify-tutorial.sh`). Las grabaciones guardan solo respuestas HTTP: no cambian | 13 × 4 archivos más `PASOS.md` |
| `doc/diseno-generadores.md` | registro histórico: no cambia | — |

## 8. Alternativas descartadas, riesgos y decisiones

### Alternativas descartadas

- **Buscar lo generado por nombre en runtime (reflection o `plugin`).**
  Contra «sin reflection».
- **`netman.Run(serve)`:** `main` no compila antes de generar
  (`undefined: serve`), que es lo que se quiere arreglar.
- **`os.Exit(netman.Run())`:** Pablo pidió que el `os.Exit` vaya por dentro.
- **Que netman genere `main`:** `main.go` dejaría de existir antes de
  generar (`function main is undeclared`) y la app no podría tener
  subcomandos. Es menos explícito.
- **`Register(func() int)` con un `serve` generado:** menos API, pero la
  secuencia de arranque sigue en una plantilla que solo se prueba corriendo
  generadores. Ver decisión 1.
- **`NewmanScope` dentro de `netman_gen.go`:** funciona (probado), pero las
  posiciones de newman apuntan a líneas del stub. Ver decisión 2.
- **Paquete de salida = el del directorio donde corre netman, que tiene que
  ser `main`:** no usa nada explícito de la app, es ambiguo con dos `main` en
  el módulo y deja sin arreglar el caso de `cmd/app` desde la raíz.
- **Cambiar newman para que no necesite `NewmanScope`** (por ejemplo, los
  parámetros del scope en `Config`): pide una versión de newman, y el overlay
  ya alcanza.
- **`netman fix`** (reescribir `main.go` con `astutil`): agrega CLI para una
  sola migración, y netman nunca escribe archivos que no son generados. Los
  diagnósticos llevan el texto exacto en `details`, que un agente aplica.
- **Rutas implícitas:** Pablo las descartó; lo explícito importa.
- **Detectar en `Run` un binario de pruebas** (`testing.Testing()` o
  `strings.HasSuffix(os.Args[0], ".test")`) para salir rápido en vez de
  quedarse sirviendo: lo primero mete `testing` en todos los binarios, y lo
  segundo es una heurística sobre el nombre del ejecutable. Se documenta el
  cuelgue y la forma de probar el arranque.
- **Un `NewmanScope` fuera del paquete de salida como tercer mensaje de
  NT012:** ahí el paquete de salida sí se conoce, y la corrección es otra
  (borrar la función); un código no cambia de significado
  (`internal/diag/codes.go:8-9`). Va en NT013.

### Riesgos

- **`main` compila sin código generado.** Es lo que se pidió, pero cambia
  cuándo se nota que falta la generación: un `netman_gen.go` sin commitear,
  o un build en Docker o CI con los generados en `.gitignore`, deja de ser
  un error de `go build` y pasa a ser un binario que compila, se despliega
  y sale con código distinto de 0 al arrancar. Choca con «seguro por
  defecto» (fallar lo antes posible). Mitigación: `netman -check ./...` en
  CI, que es lo que detecta un `netman_gen.go` que falta o que no es el de
  esta versión; decirlo en README «Empezar», «En un módulo que ya existe» y
  «Actualizar», y en el `AGENTS.md` del template. El mensaje de `Run` dice
  qué hacer. Opcional: que `netman init` deje un paso de CI.
- **Los `defer` de `main` no corren** con `Run`. Mitigación: documentarlo en
  el comentario de `Run` y en el README; lo que se cierra va en un módulo.
- **Dos apps de netman en un módulo:** `netman -check ./...` desde la raíz
  da NT012, como hoy da NM107 por dos `NewmanScope`. Se documenta que CI
  corre `-check` por app (`netman -check ./cmd/a ./internal/...`).
- **`netman.Run` desde un paquete que no es `main`** (un `main` que llama a
  una función de otro paquete que llama a `Run`): NT012. Es a propósito (una
  sola forma), y el detalle lo dice. Las apps de v0.4.x con el paquete de
  salida en una librería tienen su migración en la sección 6.
- **Un `newman_gen.go` viejo queda** cuando el `main` se mueve de paquete.
  Ya pasa hoy (newman no lo borra); queda fuera de este cambio.
- **El tamaño del cambio en la guía** (25 páginas y 13 pasos): va en su
  propio PR, después del código.

### Decisiones

Pablo aprobó el 2026-12-06 la recomendación de cada pregunta: `Register(App)`
con el nombre `App`; `netman_scope_gen.go`; los dos pasos (avisos en v0.5.0,
errores en v0.6.0); código de salida 1; `Main` interno en v0.6.0; y NT014
para `Register` y `App` usados a mano. Las preguntas, como se plantearon:


1. **Forma de `Register`.** ¿`Register(App)` con las cuatro funciones, o
   `Register(func() int)` con un `serve` generado? *Recomiendo `App`*: la
   secuencia pasa al runtime y se prueba en `-short`, `serve` puede
   desaparecer del código generado, y se pueden agregar campos sin cambiar la
   firma. ¿`App` como nombre, o uno que diga más que es del código generado?
2. **Archivo de `NewmanScope`.** ¿`netman_scope_gen.go` (posiciones exactas,
   un séptimo archivo) o dentro de `netman_gen.go` (sin archivo nuevo, con
   NM404 y `-inspect` apuntando a líneas del stub)? *Recomiendo
   `netman_scope_gen.go`.*
3. **Transición.** ¿Avisos NT010 y NT011 en v0.5.0 y errores con los mismos
   códigos en v0.6.0, o errores directo en v0.5.0 (0.x lo permite)?
   *Recomiendo los dos pasos*, como se acordó para `NewmanScope`, con la
   subida de severidad marcada **Incompatible**.
4. **Código de salida sin código generado.** ¿1, o uno que Go no use (3)?
   El 2 queda fuera: Go sale con 2 por un `panic` sin recuperar y por
   `flag.ExitOnError` (sección 2), así que no separa nada. *Recomiendo 1*,
   como los demás fallos del arranque: un supervisor trata igual cualquier
   código distinto de 0, y lo que distingue el caso es el mensaje, que es
   estable. El 3 solo sirve si alguien va a ramificar por código de salida.
5. **`netman.Main` en v0.6.0**, cuando ningún código generado lo llama.
   ¿Pasa a interno o se queda exportado? *Recomiendo interno*: es «API del
   código generado» (README:232-240), que puede cambiar entre versiones, y
   `netman.Serve` ya sirve un `http.Handler` para quien lo quiera. Como el
   runtime es API (README:744-746), va marcado **Incompatible** en el
   CHANGELOG de 0.6.0, con `netman.Serve` y `netmanHandler()` como
   alternativa para quien corría código después de `serve()`.
6. **`netman.Register` y `netman.App` usados a mano.** Tienen que ser
   exportados (los llama `netman_gen.go` desde `main`), y permiten
   `netman.Register(netman.App{Router: miRouter, ...}); netman.Run()`: un
   arranque que no pasa por el generador ni por sus diagnósticos, y, junto
   al `init` generado, un `panic` de registro doble al arrancar. Esconder
   `Main` (decisión 5) y dejar esto abierto no es coherente con «una sola
   forma». ¿Se rechaza? *Recomiendo rechazarlo* con un código nuevo de error
   (NT014, «La aplicación registra su propia aplicación: netman_gen.go la
   registra»), con el mismo recorrido de `TypesInfo.Uses` que NT011 en el
   paquete de salida: un uso de `netman.Register` o `netman.App` desde un
   archivo que no es generado. Details: `netman_gen.go registers the
   application; main calls netman.Run()`. Solo ve el paquete de salida (el
   análisis no carga otros paquetes con tipos); fuera de él queda el
   comentario de `App` y el `panic`. La alternativa es documentarlos como
   `Param` o `Respond`, que tampoco se rechazan.

## 9. Plan de implementación

Cada PR deja `go test ./...` en verde.

1. **netman: runtime.** `run.go`, `run_test.go`, `doc.go`, comentario de
   `Main`, README «Runtime» y «Versiones», CHANGELOG «Agregado». No lo usa
   nadie todavía.
2. **netman: registro y `serve` obsoleto.** `init` con `netman.Register`
   (solo en `package main`) y `// Deprecated:` en `serve`; NT011 (análisis y
   `testNames` con resolución de objetos, y sus detalles por lugar); NT014 (decisión 6); `TestStub` y
   `TestGeneratedNames` ignoran `init`; mensajes de NT004, NT006, NT103 y
   NT107; los `main.go` de los fixtures y de `examples/basic` pasan a
   `netman.Run()` (todavía con `NewmanScope`); `configerr` y `routererr` con
   proceso hijo; fixture de NT011; template de `init` con `netman.Run()`
   (`TestInit` exige cero avisos); README y CHANGELOG.
3. **netman: `NewmanScope` de netman y paquete de salida.** `codegen.Scope`,
   `findOut` en `ownFiles` (con el caso del archivo que no parsea), `verify`,
   `dev` (paquete de salida y `shape`), NT010, NT012 y NT013, NT003 y el caso
   de `Load` a NT901, NT303; fixtures sin `NewmanScope` y fixtures nuevos;
   conteos de archivos (6 → 7); template de `init` y `AGENTS.md.tmpl`;
   `examples/basic`; README («Cómo se ve», «En un módulo que ya existe»,
   «Lo que se genera», «Límites», «Actualizar») y CHANGELOG.
   Los PR 2 y 3 se pueden juntar para regenerar los goldens una sola vez; por
   separado se revisan mejor.
4. **newman (opcional, en paralelo):** prueba y frase del README sobre
   `NewmanScope` en el overlay. Sin tag.
5. **netman: guía.** `site/tutorial` regenerado y `site/src` con
   `npm run verify` y `npm run diagnostics`.
6. **netman v0.5.0:** CHANGELOG con fecha, tag.
7. **netman v0.6.0** (después): `serve` fuera de `Generate` (el stub lo
   mantiene), NT010 y NT011 a error, sin respaldo por `NewmanScope` (el
   paquete de salida tiene que ser `main`), fixture `legacy` con su golden,
   NT003 retirado en `noFixture`, `Main` según la decisión 5 (interno), CHANGELOG con
   **Incompatible**.

Antes del PR 2, volver a correr con la numeración y los mensajes finales los
casos marcados «probado» (NT011 con `-check -json`, la tabla de la sección 3)
y los que este documento deja «falta probarlo».

## Evidencia de los prototipos

Tres prototipos en copias de netman (sin `.git`, `site`, `node_modules` ni
`dist`), con `GOWORK=off GOFLAGS=` y Go 1.26.4, sobre newman v0.7.0 y tagman
v0.3.0 sin cambios. Están en el scratchpad de la sesión, que no es durable:
`/private/tmp/claude-501/s/034394517683/scratchpad/run-diseno/run`,
`/private/tmp/claude-501/s/034394517683/scratchpad/run-diseno/scope` y
`/private/tmp/claude-501/s/034394517683/scratchpad/run-diseno/impacto`.

- **Runtime** (`run/netman`): `run.go` y `run_test.go` pasan
  (`TestRun*`, `TestRegister*`, `TestDependencies`). `examples/basic` con el
  `init` y `netman.Run()`: responde en `/users/1` y `/openapi.json`, sale con
  0 tras SIGTERM o SIGINT, y con 1 y `netman: configuring the server` con
  `BASIC_MAX_BODY=x`. Sin archivos generados: `go build` compila y el binario
  sale con 2 (el prototipo usaba 2; ver decisión 4); con el `main` de hoy,
  `main.go:24:23: undefined: serve`. Con
  los fixtures migrados, `init` excluido en `TestStub` y
  `TestGeneratedNames`, NT011 en el README y su fixture: `go test ./gen
  -update` y `go test ./...` terminan con 0.
- **`NewmanScope`** (`scope/netman`, diff en `scope/prototipo-b.diff`): el
  tutorial 07 con un módulo scoped que lee `*http.Request` y
  `context.Context` genera desde cero con `NewmanScope` solo en el overlay y
  responde 200 en `/tasks/2`. Los casos de la tabla de la sección 3, las
  posiciones de NM404 en las dos variantes, y los diagnósticos de las apps
  de antes (con su numeración: NT010 = sin `Run`, NT011 = varios, NT012 =
  `NewmanScope` declarado; el de otro paquete lo daba como NT003).
  La suite del prototipo falla solo en `TestREADME`,
  `TestEveryCodeHasFixture` (faltaban tabla y fixtures) y en las pruebas que
  leen `examples/basic`, que no se migró.
- **Impacto** (`impacto`): el tutorial 01 con `netman.Run()` y `NewmanScope`
  en el stub genera, pasa `vet`, `test` y `-check`. Una app con su
  `NewmanScope` y el de netman da TM001 por redeclaración; netman corrido
  desde `hello/` con `NewmanScope` en todos los stubs generaba una app entera
  en `hello/` y después NM107 desde la raíz: de ahí la regla del paquete de
  salida y que solo el paquete de salida reciba `NewmanScope`. Los conteos de
  fixtures, goldens y archivos de `site` salen de ahí y se comprobaron con
  `grep` sobre v0.4.1.
