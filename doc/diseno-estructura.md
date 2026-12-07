# Diseño: estructura de aplicaciones por features

> **Decisiones del 2026-12-06.** La estructura por features, `netman new`
> y los avisos de capas salen en netman v0.6.0. El retiro de `serve()` y
> el cambio de severidad de NT010 y NT011 se reservan para v0.7.0.
> La referencia del código actual es netman v0.5.0 con la guía y newman
> v0.7.0 (`CHANGELOG.md:12`, `go.mod:6`). Las rutas de newman se citan
> relativas a su módulo v0.7.0.

## 1. Resumen y decisiones aprobadas

La aplicación se organiza por feature dentro de `internal/`. Los paquetes
tienen un `doc.go` desde que se crea el esqueleto con `new feature`. Cada
feature crece dentro de las mismas cuatro capas. `data/datasource` es un
paquete de la capa de datos.

```text
cmd/server/
  main.go                       netman.Run() y go:generate
  config.go                     si la aplicación define NetmanConfig
  main_test.go                  pruebas HTTP con el cliente generado
  …                             código generado y openapi.json
internal/
  orders/
    domain/
      order.go                  Order y sus invariantes
      errors.go
      order_repository.go       interfaz
    usecase/
      create_order.go           CreateOrderUseCase y su input
      create_order_test.go
    data/
      order_repository.go       implementación y //newman:bind
      datasource/
        order_postgres.go       OrderPostgresDataSource
        order_postgres_row.go   representación externa privada
        order_postgres_mapper.go
    api/
      orders_controller.go
      orders_dto.go
      orders_mapper.go
      problems.go
  customers/
  platform/                     reloj, pool, cliente HTTP, autenticación
newman.yaml
```

| Pieza | Responsabilidad | Abstracción |
|---|---|---|
| `domain` | Entidades y objetos de valor sin tags, reglas en métodos, errores e interfaces de repositorio | Una interfaz por repositorio, sustituible en pruebas |
| `usecase` | Un struct `…UseCase` por archivo con un único `Execute(ctx, in)`. Orquesta repositorios y puede recibir otro caso de uso concreto | Struct concreto. Las reglas compartidas viven en métodos del dominio |
| `data` | `…Repository` implementa la interfaz con `//newman:bind`. Elige y orquesta fuentes usando entidades del dominio | Implementación concreta, incluso para una sola fuente |
| `data/datasource` | `…DataSource` integra cada sistema externo. Posee sus representaciones privadas `…Row`, `…Response` y `…Request` y los mappers `toDomain` y `fromDomain`. Recibe y devuelve entidades del dominio | Struct concreto, probado por integración |
| `api` | `…Controller`, contratos In/Out en `…_dto.go`, `toOut` y `(in X) toInput()` en `…_mapper.go`, traducción de errores a Problem en `problems.go` | Struct concreto, probado por HTTP |
| `cmd/server` | Arranque, configuración, pruebas HTTP y composición generada | Puede importar todas las capas |

Una petición de escritura llama a `Execute`, que coordina las interfaces
de repositorio. En una lectura sin reglas el controller usa directamente
la interfaz de repositorio. Por ejemplo, el caso de uso de pedidos puede
recibir un `customers/domain.CustomerRepository` o un caso de uso concreto
de clientes. La dirección permitida entre features pasa por `domain` o
`usecase`, según la capa de origen. El transporte y los detalles de
persistencia son privados de cada feature.

El diseño registra una prueba con newman v0.7.0. Las reglas
con `packages` por capa permiten `domain.OrderRepository` junto con
`data.OrderRepository`. Dos features con tipos homónimos también generan,
aunque aparece un reemplazo como `UsecaseCreateTaskUseCase2`. Esa prueba
previa es evidencia del diseño, pendiente de convertirse en fixture
reproducible en los PRs de implementación.

## 2. `netman new`

### Sintaxis y alcance

```text
netman new feature [-dry-run] <feature>
netman new usecase [-dry-run] <feature> <Nombre>
netman new repository [-dry-run] --source postgres,http,cache <feature> <Nombre>
netman new controller [-dry-run] <feature> <Nombre>
```

Los flags van antes de los argumentos, como en el parser de netman
(`cmd/netman/main.go:76`). Se acepta un subconjunto ASCII predecible.
`<feature>` sigue `^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`; se reservan
`platform` y las palabras clave de Go. `<Nombre>` sigue
`^([A-Z][a-z0-9]+)+$` y se pasa sin el sufijo de la pieza
(`UseCase`, `Repository` o `Controller`, según el comando). Por ejemplo,
`CreateOrder` produce `CreateOrderUseCase` y `create_order.go`. Esta
primera gramática requiere `HttpClient` para un nombre con siglas.
Se rechazan separadores de ruta, nombres reservados del sistema de archivos
y colisiones que difieran solo en mayúsculas. Para `--source` la lista es
obligatoria, sin espacios, elementos vacíos ni repetidos, y acepta cualquier
subconjunto ordenado de `postgres,http,cache`.

Basta ejecutar el comando desde cualquier directorio del módulo. Se
reutilizan `runGo` y la consulta `go env GOMOD` de `readModule`.
Hoy `readModule` exige el `go.mod` del directorio recibido y lee sus
datos con `go mod edit -json`. Para `new` se obtiene primero la raíz,
y se llama a `readModule` desde ella. `init` conserva su contrato
(`internal/project/project.go:270`, `:303`, `:110`).

Los comandos de pieza ejecutan la selección de `gen` desde la raíz con
`./...` y reutilizan la selección de `ownFiles`/`findOut`. Esa
selección busca un paquete `main` que llame a `netman.Run` y sabe
distinguir el import de un identificador local. Hoy tiene un respaldo por
`NewmanScope` para aplicaciones antiguas; `new` requiere la llamada
explícita. Funciona con `main` en la raíz, `cmd/server` o cualquier otro
directorio del módulo. Si falta la entrada o hay varias, falla antes de
escribir y muestra la causa y los candidatos. `new feature` solo necesita
la raíz del módulo. Las fuentes nuevas siempre van en
`<raíz>/internal/<feature>` (`gen/gen.go:115`, `:451`, `:620`,
`:659`, `:667`, `:755`).

### Plantillas

Se muestran las sustituciones para el módulo `example.com/shop`.
Los ejemplos de las tres piezas son independientes dentro de `orders`.
Se formatea cada archivo Go antes de escribirlo.

**`netman new feature orders`** solo escribe los cinco `doc.go` bajo
`internal/orders`. `usecase/doc.go` hace visible el paquete desde el
primer día. Los comandos de pieza requieren ese esqueleto o una feature
equivalente creada a mano con los paquetes `domain` y `usecase`.

```text
domain/doc.go           // Package domain contains the orders models and rules.
                        package domain
usecase/doc.go          // Package usecase contains the orders operations.
                        package usecase
data/doc.go             // Package data implements the orders repositories.
                        package data
data/datasource/doc.go  // Package datasource contains the orders integrations.
                        package datasource
api/doc.go              // Package api exposes orders over HTTP.
                        package api
```

El primer comando de pieza crea `domain/errors.go` si falta. Si ya
existe, la pieza usa los símbolos existentes y la generación valida
que estén disponibles.

```go
package domain

import "errors"

var (
	ErrNotFound = errors.New("not found")
	ErrNotImplemented = errors.New("not implemented")
)
```

El primer `new controller` crea `api/problems.go` si falta. Si ya existe, el controller
usa su función `problem(error) error`; la generación comprueba la firma.

```go
package api

import (
	"errors"
	"net/http"

	"example.com/shop/internal/orders/domain"
	"github.com/gucodero/netman"
)

func problem(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return netman.NotFound("not found")
	case errors.Is(err, domain.ErrNotImplemented):
		return netman.NewProblem(http.StatusNotImplemented, "not implemented")
	default:
		return err
	}
}
```

**`netman new usecase orders CreateOrder`** escribe
`usecase/create_order.go`. La firma empieza con un input extensible y
`error`; el autor añade los campos, los repositorios y, si corresponde,
un resultado de dominio. La plantilla falla explícitamente hasta entonces.

```go
package usecase

import (
	"context"

	"example.com/shop/internal/orders/domain"
)

type CreateOrderInput struct{}

type CreateOrderUseCase struct{}

func (*CreateOrderUseCase) Execute(context.Context, CreateOrderInput) error {
	return domain.ErrNotImplemented
}
```

**`netman new repository --source postgres,http orders Stock`** escribe
`domain/stock.go`, `domain/stock_repository.go`,
`data/stock_repository.go` y tres archivos por fuente. El modelo inicial
es deliberadamente mínimo. Si `domain` ya declara el tipo, el repositorio
usa esa declaración y deja los mappers de la fuente como puntos de
implementación, sin asumir campos del modelo existente.

```go
// domain/stock.go
package domain

type Stock struct{ ID string }
```

```go
// domain/stock_repository.go
package domain

import "context"

type StockRepository interface {
	Find(ctx context.Context, id string) (Stock, error)
}
```

```go
// data/stock_repository.go
package data

import (
	"context"
	"errors"

	"example.com/shop/internal/orders/data/datasource"
	"example.com/shop/internal/orders/domain"
)

// StockRepository reads stock from its configured sources.
//
//newman:bind domain.StockRepository
type StockRepository struct {
	postgres *datasource.StockPostgresDataSource
	http     *datasource.StockHTTPDataSource
}

func (r *StockRepository) Find(ctx context.Context, id string) (domain.Stock, error) {
	stock, err := r.postgres.Find(ctx, id)
	if !errors.Is(err, domain.ErrNotFound) {
		return stock, err
	}
	return r.http.Find(ctx, id)
}
```

La plantilla emite un intento por fuente en el orden indicado y devuelve
la última llamada directamente. Solo `ErrNotFound` permite probar la
siguiente fuente. Para una sola fuente se emite una llamada, sin el import
de `errors`. El orden se documenta como punto de partida para una
lectura; repoblar un caché o coordinar escrituras pide una decisión de la
aplicación.

```go
// data/datasource/stock_postgres.go
package datasource

import (
	"context"

	"example.com/shop/internal/orders/domain"
)

type StockPostgresDataSource struct{}

func (*StockPostgresDataSource) Find(context.Context, string) (domain.Stock, error) {
	return domain.Stock{}, domain.ErrNotImplemented
}
```

```go
// data/datasource/stock_postgres_row.go
package datasource

type stockPostgresRow struct{ ID string }
```

```go
// data/datasource/stock_postgres_mapper.go
package datasource

import "example.com/shop/internal/orders/domain"

func (r stockPostgresRow) toDomain() domain.Stock {
	return domain.Stock{ID: r.ID}
}

func (*StockPostgresDataSource) fromDomain(s domain.Stock) stockPostgresRow {
	return stockPostgresRow{ID: s.ID}
}
```

Para HTTP se emiten `stock_http.go`, `stock_http_response.go` y
`stock_http_mapper.go`, con las mismas firmas y cuerpos sustituyendo
`StockPostgresDataSource` por `StockHTTPDataSource` y
`stockPostgresRow` por `stockHTTPResponse`. Su struct es
``type stockHTTPResponse struct { ID string `json:"id"` }``. Si se
selecciona caché se emiten `stock_cache.go`, `stock_cache_entry.go` y
`stock_cache_mapper.go`, con `StockCacheDataSource` y
`type stockCacheEntry struct{ ID string }`. Los receptores permiten
repetir los nombres privados del mapper dentro del paquete. Las fuentes
arrancan sin drivers ni clientes. El autor añade el acceso real y, si hay
escrituras HTTP, su `…Request`.

**`netman new controller orders Orders`** escribe
`api/orders_controller.go`, `api/orders_dto.go` y `api/orders_mapper.go`.
Se reserva la ruta GET derivada del nombre, con palabras separadas por
guiones. Una petición válida recibe 501 hasta que se conecte la operación.
Si la ruta ya existe, la generación informa el conflicto y se revierte
el comando. El mapper queda listo para conectar un caso de uso o una
lectura de repositorio.

```go
// api/orders_controller.go
package api

import (
	"context"

	"example.com/shop/internal/orders/domain"
)

//netman:prefix /orders
type OrdersController struct{}

//netman:get /{id}
func (*OrdersController) Get(context.Context, GetOrdersIn) (OrdersOut, error) {
	return OrdersOut{}, problem(domain.ErrNotImplemented)
}
```

```go
// api/orders_dto.go
package api

type GetOrdersIn struct {
	ID string `path:"id"`
}

type OrdersOut struct {
	ID string `json:"id"`
}
```

```go
// api/orders_mapper.go
package api

func (in GetOrdersIn) toInput() string { return in.ID }

func (*OrdersController) toOut(id string) OrdersOut { return OrdersOut{ID: id} }
```

### Reglas de newman

```yaml
version: 1
rules:
  - structs: "*Controller"
    packages: "example.com/shop/internal/*/api"
    lifetime: auto
  - structs: "*UseCase"
    packages: "example.com/shop/internal/*/usecase"
    lifetime: auto
  - structs: "*Repository"
    packages: "example.com/shop/internal/*/data"
    lifetime: auto
  - structs: "*DataSource"
    packages: "example.com/shop/internal/*/data/datasource"
    lifetime: singleton
```

Para cada capa de la pieza, el comando añade la regla correspondiente si
ningún tipo nuevo de esa capa está cubierto. `new usecase` usa `*UseCase`,
`new controller` usa `*Controller` y `new repository` usa
`*Repository` y `*DataSource`, porque crea tipos en ambos paquetes.
`new feature` deja intacto `newman.yaml`, incluso si todavía no existe.
Así cada regla nueva tiene tipos desde su primera generación y evita
NM603 por capas vacías. Si las reglas activas cubren todos los tipos nuevos
de una capa por nombre y paquete, se reutilizan con sus tiempos de vida,
incluida la regla general de controllers de `init`. Con cobertura parcial,
el comando sale con 1 antes de escribir, también con `-dry-run`. El mensaje
indica qué regla cubre cada tipo, con archivo y línea de `Rule.Position`,
enumera los tipos sin regla y pide usar una regla que los cubra a todos,
como la de la capa. El comando nunca añade reglas exactas por tipo.
Newman compara `structs` y `packages` con patrones de
ruta y rechaza dos reglas que coincidan en un tipo
(`newman v0.7.0 internal/config/config.go:95`, `:106`;
`internal/analysis/structs.go:74` del mismo módulo).

Cuando haga falta añadir reglas, leer el YAML y localizar `rules` para
insertar las entradas sin reescribir las existentes ni sus comentarios.
Crear el archivo si falta, añadir la clave si está ausente y expandir
`rules: []` cuando corresponda. Validar la configuración original y la editada con newman al preparar
el plan, también con `-dry-run`. Si la forma del YAML impide insertar
una regla, indicar el archivo y el problema. Al regenerar, newman
detecta las reglas que se solapan sobre tipos nuevos o preexistentes.
El diagnóstico indica qué reglas debe acotar el autor.

El archivo canónico para `new` es el `newman.yaml` de la raíz. Si
hay otro entre `main` y la raíz que lo ocultaría al ejecutar
`go generate`, se rechaza la operación e indica dónde consolidar la
configuración. Newman busca desde el directorio de ejecución hasta el
`go.mod` y lee el YAML del disco; el overlay de Go no lo sustituye
(`newman v0.7.0 gen/gen.go:175`, `:246`;
`internal/config/config.go:116`–`:125`, `:130` del mismo módulo). La
regeneración valida el YAML con el parser de newman.

### Escritura, regeneración y salida

1. Resolver la raíz y los destinos. Para una pieza, resolver además la
   entrada y el cambio de YAML. Comprobar todos los destinos antes de
   escribir, incluidos los enlaces simbólicos en la ruta. Un archivo de
   plantilla existente es una colisión, salvo los archivos compartidos
   que la pieza reutiliza. `new feature` rechaza un directorio de feature
   existente. Reutilizar la creación exclusiva y la limpieza de rutas
   nuevas de `init` (`internal/project/project.go:217`, `:229`, `:243`).
2. Con `-dry-run`, imprimir el listado ordenado de destinos y su contenido,
   seguido del diff de YAML si cambia. Terminar sin escribir ni ejecutar
   generadores.
3. Escribir los archivos previstos. `new feature` termina ahí. Para una
   pieza, conservar los bytes anteriores del YAML si se va a modificar,
   escribir el cambio y ejecutar `gen.Run` desde la raíz con `./...` y
   verificación habilitada. La canalización ejecuta tagman, newman y
   análisis de netman en ese orden (`gen/gen.go:142`, `:161`, `:171`).
   El comando no ejecuta `go get` ni `go mod tidy`.
4. Si falla la preparación después de escribir, o si `gen.Run` devuelve
   un error o diagnósticos de error, borrar los archivos de plantilla
   creados y los directorios creados que hayan quedado vacíos. Si se
   modificó el YAML, devolverlo a sus bytes anteriores o borrarlo si se
   creó en esta operación. Informar cualquier error de limpieza.
   `gen.Run` trabaja en memoria. Con diagnósticos de error devuelve
   únicamente diagnósticos, incluso si falla la verificación final
   (`gen/gen.go:71`, `:179`–`:182`, `:230`–`:237`, `:360`).
   Con resultado válido, `Result.Apply` escribe los generados. Si falla
   por E/S puede haber aplicado parte del resultado
   (`gen/gen.go:1024`–`:1040`, `:1048`–`:1066`). En ese caso se
   conservan las fuentes y el YAML de la pieza, se informa el error y
   se devuelve código 1. La generación normal usa `Write` sobre `Apply` (`cmd/netman/main.go:194`–`:204`;
   `gen/gen.go:1019`–`:1021`).
5. Al confirmar, imprimir en stdout `netman: created <ruta>`,
   `netman: updated newman.yaml` cuando corresponda y
   `netman: generated the code (<n> files changed)` para las piezas.
   Avisos y errores van a stderr con diagnóstico y posición cuando
   existan. Salida 0 en
   éxito, ayuda o plan válido; 2 en uso inválido; 1 si falla el estado del
   proyecto, el acceso, la generación o la escritura. Sigue las
   convenciones de `parse` y `fail` (`cmd/netman/main.go:67`, `:73`).
   Sin salida JSON para `new` en este tramo.

## 3. Avisos de arquitectura

Los avisos salen en cada generación (`go generate` o `netman ./...`),
en `netman dev` y con `-check` cuando se cumple la señal de estructura.
En el módulo dueño de `main` debe existir un
`internal/<feature>/usecase` con al menos un archivo Go regular de
producción cuya cláusula sea `package usecase`. La señal se descubre en
la raíz del módulo y es independiente de los patrones de la invocación y
de los tags de compilación. No cuentan carpetas vacías, enlaces, tests,
archivos generados ni módulos anidados. La feature tiene la gramática de
`new`, con `platform` reservado. En un repositorio con módulos anidados
solo se usa el módulo de la aplicación seleccionada. `init` y
`new feature` satisfacen la señal.

Clasificar por `PkgPath` relativo al módulo y por segmentos exactos.
`internal/x/data/datasource` se reconoce antes de `internal/x/data`.
Los cuatro paquetes directos y datasource son los emisores bajo revisión.
Para destinos, un subpaquete bajo una capa hereda su frontera. Los
paquetes propios fuera del árbol se tratan como otros paquetes del
módulo. `internal/platform` es infraestructura compartida y
`cmd/server` es composición, sin restricción de salida. Este es el
alcance propuesto de la primera comprobación:

| Origen | Imports permitidos |
|---|---|
| `domain` | Estándar salvo `net/http`, `database/sql` y sus subpaquetes. `internal/platform/clock` como primitiva inicial y `domain` de cualquier feature |
| `usecase` | Estándar con las mismas exclusiones, `domain` de cualquier feature y `usecase` de otra |
| `data` | Estándar con las mismas exclusiones, su `domain`, su `data/datasource` y `internal/platform` |
| `data/datasource` | Estándar, su `domain`, infraestructura compartida y dependencias externas como drivers y SDKs |
| `api` | Estándar, `domain` y `usecase` de cualquier feature y el runtime de netman |

La biblioteca estándar se identifica con los metadatos de Go, no por
la presencia de un punto en el nombre. Los prefijos se comparan en
límites de segmentos. Se comprueban imports directos, incluidos los
aliased, blank y dot. Quedan fuera los tests, archivos generados y
paquetes de dependencias, así como las ramas excluidas por los tags de
la corrida. Una fuga a través de un servicio técnico permitido es
posible: el análisis asegura dependencias directas. Los SDKs resultan
fuera de `domain`, `usecase` y `data` mediante la lista de destinos
permitidos. La lista inicial incluye `clock` como única primitiva
importable desde el dominio.

| Código | Título | Mensaje y posición |
|---|---|---|
| NT401 | Una capa importa un paquete fuera de sus límites | `layer %s cannot import %s`, en el literal del import. Detalle con la feature y los destinos que permite la tabla |
| NT402 | Un modelo de dominio declara un tag de transporte o persistencia | `domain field declares a %s tag; move it to an api or datasource type`, en el literal del tag. Un aviso por clave `json` o `db` detectada como tag de struct |

NT401 y NT402 están libres en el registro de códigos
(`internal/diag/codes.go:18`–`:49`). Los demás
convenios de nombres, firmas de mappers y responsabilidades quedan
documentados. El chequeo de tags se limita a `json` y `db` en los
structs de `domain`; ampliar a otras claves exige ejemplos y revisión.

Añadir la pasada en `internal/analysis/layers.go`, llamada desde
`Load` después de seleccionar el paquete de salida. Usar los AST y
los paquetes raíz ya cargados. Pedir `NeedModule` para resolver la raíz,
como ya hace la carga inicial de `ownFiles` (`gen/gen.go:454`). La carga y el control de
errores preceden a las pasadas actuales (`internal/analysis/analysis.go:189`, `:206`,
`:220`, `:224`). La pasada emite avisos por la lista habitual de
diagnósticos. El CLI ya informa diagnósticos de generación y de
`-check`, también en JSON (`cmd/netman/main.go:166`–`:195`,
`:230`–`:237`), y `dev` ya imprime los avisos de `gen.Run`
(`internal/dev/dev.go:331`, `:344`–`:345`). Los avisos por sí solos
dejan código 0. En `-check`, los generados pendientes siguen causando
código 1 (`cmd/netman/main.go:181`–`:193`; `gen/gen.go:89`–`:90`;
`gen/diagnostics.go:86`–`:93`).

Añadir ambos códigos al registro, al README y al explorador de la guía.
Los fixtures de `TestDiagnostics` ejercitan la pasada con `gen.Run`
(`gen/gen_test.go:174`–`:185`; `internal/diag/codes_test.go:64`).
Cubrir imports con alias, dependencias externas, un `data` ajeno, un
`datasource` propio, tags, composición, patrones parciales y una app sin
señal. Verificar los mismos avisos en generación normal, `dev` y
`-check` en texto y JSON. Con generados al día, comprobar código 0
aunque haya avisos y que `dev` continúe el arranque.

## 4. La aplicación que escribe `netman init`

Hoy `init` descubre sus destinos recorriendo `internal/project/template`,
los reserva antes de escribir y ejecuta generación y tidy al final
(`internal/project/project.go:55`, `:90`, `:156`, `:179`). La
plantilla actual pone el main y sus pruebas en la raíz y el controller
en `hello/` (`internal/project/template/main.go.tmpl:3`,
`internal/project/template/main_test.go.tmpl:15`,
`internal/project/template/hello/hello.go.tmpl:28`).

Mover las plantillas de main y de pruebas a `template/cmd/server/`.
El main conserva `netman.Run()`. La directiva se ejecuta desde su
paquete y usa `../../...` para incluir todas las capas. Desde la raíz se
mantienen `go generate ./...`, `go test ./...`,
`go run github.com/gucodero/netman/cmd/netman dev` y
`go tool netman -check ./...`. El arranque directo se documenta como
`go run ./cmd/server`. `dev` ya usa `./...` por defecto y obtiene
el destino de la aplicación de los archivos generados
(`internal/dev/dev.go:90`, `:331`, `:363`). La configuración
explícita `NetmanConfig`, cuando haga falta, va en `cmd/server/config.go`;
el ejemplo puede arrancar con los valores del runtime.

```go
// Command server is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ../../...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
```

Distribuir el ejemplo actual bajo `template/internal/hello/` y conservar
`GET /hello/{name}`, el parámetro `shout` y la prueba de 404. Hoy el
handler construye el saludo y decide el 404 directamente
(`internal/project/template/hello/hello.go.tmpl:29`–`:37`;
`internal/project/template/main_test.go.tmpl:15`). La aplicación nueva
queda con un recorrido funcional, sin credenciales ni procesos externos:

| Archivo nuevo bajo `internal/hello` | Contenido |
|---|---|
| `domain/greeting.go` | `Greeting` con el mensaje y un método que aplica mayúsculas |
| `domain/greeting_repository.go`, `domain/errors.go` | `GreetingRepository.Find(ctx, name) (Greeting, error)` y `ErrNotFound` |
| `usecase/greet.go` | `GreetUseCase` recibe la interfaz, lee el saludo y aplica la opción de mayúsculas por medio del modelo |
| `data/greeting_repository.go` | `GreetingRepository` con `//newman:bind domain.GreetingRepository`, llama a su única fuente |
| `data/datasource/greeting_local.go`, `greeting_local_row.go`, `greeting_local_mapper.go` | Fuente local determinista. Forma el registro base para cualquier nombre salvo `nobody`; traduce el registro a dominio y retorna `ErrNotFound` para ese nombre |
| `api/hello_controller.go`, `hello_dto.go`, `hello_mapper.go`, `problems.go` | Handler `Greet`, `GreetIn` con los tags actuales, `GreetingOut` con `message`, mappers y traducción del error por `errors.Is` |

`newman.yaml.tmpl` usa las cuatro reglas activas de la sección 2
sustituyendo el módulo por `{{.Module}}`. Cada regla encuentra un módulo
real. Guard y middleware quedan como ejemplos de configuración opcional
en la documentación. El nuevo `AGENTS.md.tmpl` en inglés abre con el
árbol de la aplicación, explica los imports y las dos fronteras de mapeo,
muestra el repositorio con bind y un `Execute`, y da el comando `new`
para cada pieza. Conserva las firmas y las instrucciones de generación y
CI que necesitan las aplicaciones. Sus ejemplos se comprueban con
`TestAgentsExamples` (`internal/project/agents_test.go:39`).
Actualizar `TestInit`, que hoy verifica los sufijos que vienen comentados,
y `TestREADMERules`, que compara literalmente el YAML del README con
la plantilla (`internal/project/project_test.go:93`;
`internal/project/readme_test.go:41`). En esa comparación, renderizar
`{{.Module}}` con el módulo del ejemplo y adaptar el fixture de
`TestREADMEExample` al YAML que muestra la documentación
(`internal/project/readme_test.go:66`).

`init` es para aplicaciones nuevas. Antes de mover sus plantillas,
conservar el rechazo de una app existente con `main` en la raíz, aunque
ya no colisione con `cmd/server/main.go`, y detectar una entrada
`netman.Run` existente en cualquier paquete. El chequeo debe ocurrir
antes de agregar módulos, como la comprobación de archivos actual
(`internal/project/project.go:90`, `:130`). Las aplicaciones
existentes eligen si reorganizarse. Pueden dejar su `main` en la raíz,
mover una feature a la vez y corregir manualmente reglas amplias de
newman al insertar las de capa. Ni `init` ni una actualización del
generador hacen esa migración.

## 5. Nombres de reemplazo en newman

En v0.7.0, `nameModules` cuenta nombres base, ante colisión antepone el
nombre declarado del paquete y luego resuelve con números. El reemplazo
deriva de ese método; los enlaces añaden `As<Interfaz>` y las colecciones
no tienen reemplazo directo (`newman v0.7.0 internal/codegen/names.go:14`,
`:26`, `:39`, `:99`, `:115`). `writeReplace` emite los métodos de
`newmanReplace(t)` que llaman los tests
(`newman v0.7.0 internal/codegen/replace.go:47`, `:86`, `:109`,
`:126`). Newman ya los presenta como interfaz de pruebas
(`newman v0.7.0 README.md:800`).

Decisión del 2026-12-06. En `internal/codegen/names.go` de newman,
cualificar por feature solo cuando colisionen los nombres base. Para el
proveedor de una capa reconocida bajo `<módulo>/internal/<feature>/`, anteponer
el nombre de la feature convertido a PascalCase según su nombre de
directorio. Usar el import path del paquete que declara el constructor
y el módulo dueño del paquete. Por ejemplo, con
`orders/usecase.CreateOrderUseCase` y
`returns/usecase.CreateOrderUseCase`, emitir
`OrdersCreateOrderUseCase` y `ReturnsCreateOrderUseCase`. Mantener el
sufijo en bindings. Para los demás paquetes conservar el prefijo por
paquete. Reservar los nombres que se conservan y reutilizar el
mecanismo de sufijos numéricos para colisiones restantes. La asignación común sirve a los nombres internos y a los
reemplazos sin cambiar el orden de construcción de dependencias.

Los proveedores sin colisión conservan el nombre que tendrían con
v0.7.0. Una aplicación con colisiones de capas existentes deberá cambiar
sus llamadas a `newmanReplace(t)` y regenerar al actualizar. Se marca
**Incompatible** para ese caso. Evitar alias de nombres numerados, que
pueden acabar seleccionando otro proveedor si cambia el conjunto de
colisiones. Introducir una segunda feature puede renombrar el reemplazo
que antes era único, como ya ocurre bajo el conteo de v0.7.0
(`newman v0.7.0 internal/codegen/names.go:26`). Publicar newman
**v0.8.0** antes de subir la dependencia en netman.

## 6. README, guía y paso 14

- README. Actualizar «Empezar», «newman.yaml», «CLI» y «Diagnósticos».
  Mostrar que `new feature` crea el esqueleto y que las piezas activan
  sus reglas. Documentar la señal de los avisos y su salida en generación,
  `dev` y `-check`, además del alcance de `-dry-run`. Dar un ejemplo de
  árbol junto con un enlace a «Estructura». Mantener «En un módulo que ya existe» para quien
  conserve su organización. Anotar los cambios del producto en «Sin
  publicar».
- Guía. Agregar `site/src/content/docs/guias/estructura.mdx` a
  «Guías» en `site/astro.config.mjs:55`. Incluir tabla de imports,
  lecturas directas, ejemplo de una escritura que pasa por un caso de
  uso, ejemplos de mappers y un cruce permitido entre features. Actualizar
  las referencias de CLI, agentes y diagnósticos. Regenerar el catálogo
  con `npm run diagnostics` (`site/package.json:14`).
- Tutorial. Agregar `site/src/content/docs/tutorial/14-estructura.mdx`
  y el módulo ejecutable `site/tutorial/14-estructura/`. Partir del
  paso 13 y conservar sus rutas observables mientras se mueven tareas a
  `internal/tasks`. Mostrar cómo acotar las reglas anteriores, agregar
  otra feature con `netman new`, completar una pieza y ejecutar
  `-check`. Mostrar un aviso de imports como ejercicio, con el código
  de la app final limpio. El paso 14 mueve la composición a `cmd/server`.
  La grabadora hoy compila `.` (`site/scripts/record.mjs:97`);
  añadir a su especificación un paquete de arranque opcional con valor
  `./cmd/server` en el paso 14 y valor predeterminado `.`. Registrar
  el paso en el índice, `PASOS.md` y la lista que alimenta la barra
  lateral (`site/astro.config.mjs:48`). Versionar sus generados y
  grabaciones. Ejecutar la verificación de tutorial, que comprueba
  grabaciones cuando hay Node (`site/scripts/verify-tutorial.sh:70`).
- Agentes. El archivo publicado en el template enseña cuándo usar cada
  subcomando, cómo terminar sus stubs y cómo probar casos de uso con
  repositorios falsos, fuentes por integración y controllers con el
  cliente HTTP de netman. Los pasos anteriores del tutorial mantienen
  las instrucciones que correspondan a su organización.

## 7. Plan de implementación y publicaciones

Cada tramo debe pasar CI por sí solo. Netman actualiza su dependencia
una vez publicado el tag de newman. Los cambios sin tag inmediato se
anotan en «Sin publicar». La estructura y `netman new` salen en
**netman v0.6.0**.

| Orden y destino | Hecho cuando | Pruebas del tramo | Publicación |
|---|---|---|---|
| 1. newman, nombres | Dos features en colisión tienen reemplazos cualificados y existe una nota de migración | Fixtures con y sin colisión, bindings homónimos, orden determinista, compilación de tests con ambos reemplazos y suite de newman | newman v0.8.0 después de fusionar |
| 2. netman, dependencia | `go.mod` y `go.sum` usan el tag publicado. Aplicaciones que ya usan reemplazos en colisión tienen instrucciones para actualizar | `go vet ./...`, `go test ./...` con la dependencia publicada y revisión de generados | Sin tag, entra en netman v0.6.0 |
| 3. netman, avisos | Generación, `dev` y `-check` emiten NT401 y NT402 con la señal acordada. Los avisos solos dejan código 0 | Fixtures, `TestEveryCodeHasFixture`, README, generación, `dev`, `-check` en texto y JSON, señal ausente, tags y patrones parciales | Sin tag, entra en netman v0.6.0 |
| 4. netman, `new` | `new feature` solo crea los cinco paquetes. Las piezas activan las reglas que faltan y generan con `main` en raíz o en otro paquete | Ayuda, nombres, YAML con comentarios y solapamientos, plan sin escrituras, colisiones, dos entradas, esqueleto sin invocar generadores, reglas activas de las piezas sin NM603, limpieza y restauración exacta del YAML ante fallo de generación, error de E/S de `Apply` y fixture integrado por comando | Sin tag, entra en netman v0.6.0 |
| 5. netman, `init` | Una aplicación nueva trae el saludo por capas, conserva la respuesta y genera sin avisos | `TestInit`, `TestAgentsExamples`, pruebas del README, `TestRun`, `go generate ./...` y `go tool netman -check ./...` desde un módulo recién creado | Sin tag, entra en netman v0.6.0 |
| 6. netman, guía y tutorial | La página «Estructura» y el paso 14 reproducen los comandos y los archivos de la versión | `npm run diagnostics`, `npm run verify`, build del sitio y revisión de las grabaciones y enlaces | Sin tag, entra en netman v0.6.0 |
| 7. netman, release | CHANGELOG con fecha, notas de actualización y tag sobre `main` con los tramos fusionados | `gofmt -l .`, `go vet ./...`, `go test ./...`, verificación del tutorial y smoke test de `init` y `new` con los módulos etiquetados | netman v0.6.0 |

Para validar el tramo 2 antes del tag se puede usar un `replace`
temporal de newman en Go. Los fixtures de aplicaciones heredan los
reemplazos del repositorio según [Cambios que cruzan repositorios](../AGENTS.md#cambios-que-cruzan-repositorios).
Retirar el `replace` al preparar el PR contra `main`. El retiro de
`serve()` y el paso de NT010 y NT011 de avisos a errores quedan para
**netman v0.7.0**. Esta decisión actualiza la versión prevista para esos
cambios en [Diseño de Run](diseno-run.md#versiones).

## 8. Riesgos y preguntas abiertas

1. **Activación.** Un módulo previo con un paquete
   `internal/<feature>/usecase` puede cumplir la señal por casualidad.
2. **Primitivas compartidas.** La primera versión permite
   `internal/platform/clock` desde `domain`. Cualquier ampliación
   requiere un caso de uso concreto.
3. **Plantillas.** La ruta inicial del controller responde 501.
   `new repository` reutiliza el tipo de dominio si ya existe.
4. **YAML y E/S.** Probar la inserción con las variantes de YAML que
   acepta newman. Una edición simultánea puede interferir con la
   operación y un fallo de E/S en `Apply` puede dejar generados parciales.
5. **Varias aplicaciones en un módulo.** Las piezas rechazan módulos con
   varias entradas. Cuando haya un caso real, queda por decidir cómo
   seleccionar la aplicación y los paquetes que se regeneran.
6. **Reemplazos.** Agregar una segunda feature con un nombre base en
   colisión puede requerir actualizar llamadas de prueba. Comprobar la
   asignación frente a nombres derivados y colisiones restantes con
   fixtures de newman.
7. **Publicación.** La estructura y `netman new` salen en v0.6.0.
   `serve()` se retira y NT010 y NT011 pasan a errores en v0.7.0.

## Evidencia del ejemplo de plantillas

Se montaron los bloques Go de la sección 2 y el main de la sección 4
en un módulo temporal `example.com/shop` con las cuatro reglas. Con
el netman de este checkout, newman v0.7.0 y `GOPROXY=off` pasaron
`go generate ./...`, `netman -check ./...` desde la raíz y
`go test ./...`. El ejemplo incluía las fuentes Postgres y HTTP, el
binding con interfaz e implementación homónimas, el caso de uso y el
controller. La prueba verifica que las plantillas compilan y generan
juntas; las operaciones siguen devolviendo el error de implementación
pendiente.
