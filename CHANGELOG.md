# Registro de cambios

Lo que cambia en netman para quien lo usa, por versión. El formato es el de
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/), y las versiones
siguen el [versionado semántico](https://semver.org/lang/es/): mientras la
versión sea 0.x, una versión menor puede traer cambios incompatibles, que aquí
van marcados con **Incompatible**. Qué es API y cómo actualizar está en
[Versiones](README.md#versiones), en el README.

## [Sin publicar]

## [0.14.0] - 2026-12-11

### Cambiado

- **Incompatible**. Se retiran el binario MCP por HTTP (`-remote`, `-local` y
  `-manifest`), el gateway MCP y sus API de generación, despacho y política.
  Retira el comando HTTP anterior del módulo o archívalo fuera de él, aunque
  uses otro destino. `go generate ./...` falla en sus directivas con `-remote`.
  Crea el MCP propio con `netman mcp init` en un destino vacío, normalmente
  `cmd/mcp`. El comando ejecuta las rutas en memoria. Para reunir
  proyectos, usa mcpman v0.1.0 con un `cmd/mcp` por proyecto y mueve las
  herramientas compuestas a un `cmd/mcp` propio. La importación de OpenAPI
  de terceros y la delegación por destino quedan sin sustituto.
- `netman mcp init` prepara las dependencias del comando MCP que crea.

## [0.13.1] - 2026-12-09

### Arreglado

- Netman omite el aviso NM603 de la regla MCP que instala `init` mientras no haya receptores.

## [0.13.0] - 2026-12-08

### Agregado

- MCP propio en memoria con un grafo independiente de Newman. `netman init`
  crea `cmd/mcp` y expone el saludo. `netman mcp inspect ./cmd/mcp` imprime el
  catálogo estático JSON v1.

### Cambiado

- **Incompatible**. El binario HTTP se crea con `netman mcp init -remote`.
  Para migrar uno existente, añade `-remote` a su directiva `mcp generate` y regenera.

### Arreglado

- El MCP propio, `netman new` y el `check` del MCP de desarrollo respetan
  los patrones de paquetes y los tags de la directiva de la API. La generación
  verifica los archivos compartidos antes de escribir y comprueba el destino
  de todos los generados privados.
- NT511 exige un hook con firma válida en el destino MCP. El catálogo del MCP
  propio incluye el método, la ruta, el estado y los bindings de cada herramienta HTTP.
- `netman dev` evita regeneraciones innecesarias al editar solo el cuerpo
  de una función fuera de un paquete `main`, incluso justo después de terminar
  una compilación. Si ya hay una compilación exitosa, arranca su binario
  antes de compilar el cambio pendiente y sigue atendiendo si ese cambio falla.

## [0.12.0] - 2026-12-08

### Agregado

- Structs `*MCP` en `internal/<feature>/api`: operaciones que solo existen
  en el MCP, sin ruta HTTP ni OpenAPI. Newman los construye por llamada,
  como un controller. `//netman:tool`, `//netman:resource` (URI fija o
  plantilla; JSON, texto o blob) y `//netman:prompt` declaran sus métodos.
  `Authorize` filtra los listados y decide cada llamada antes de construir
  el receptor; los recursos se autorizan y responden con la URI canónica,
  y el método lee la identidad con `mcp.PrincipalFromContext`. Los
  argumentos inválidos de un tool devuelven `isError` con
  `recovery.fields`; los de recursos y prompts, `-32602` con el detalle en
  `error.data`. Diagnósticos NT508–NT513.
- `netman new mcp <feature> <Name>` crea el receptor; `netman init`
  instala la regla `*MCP` de Newman. `-inspect`, el catálogo y el MCP de
  desarrollo (`new` con `kind: "mcp"`) muestran las operaciones.
- `netman mcp init -local` y `netman mcp generate -local [-check]`: el
  binario MCP aparte sirve los structs del módulo con su propio grafo de
  Newman y su `Authenticate` y `Authorize` locales, obligatorios. Las
  operaciones locales no consultan la API ni delegan credenciales; si la
  API no responde, solo se retiran sus rutas. El gateway sigue importando
  solo rutas HTTP.

### Cambiado

- netman requiere newman v0.10.0.

## [0.11.0] - 2026-12-07

### Agregado

- `netman mcp dev [-C dir]`: MCP de desarrollo por stdio, confinado al
  módulo, para agentes como Claude Code o Codex (`go tool netman mcp dev`).
  `find`, `feature` y `route` consultan el catálogo en memoria; `check`
  corre el `-check` del generador; `explain` explica un código NT; `new`
  planifica como `netman new -dry-run` y solo escribe con `apply: true` y
  la `revision` de su vista previa. Si la escritura falla, revierte lo
  suyo y devuelve lo que quedó cambiado.

### Cambiado

- `netman new` rechaza destinos generados que sean enlaces simbólicos
  o estén bajo un directorio enlazado.

## [0.10.0] - 2026-12-07

### Agregado

- `netman catalog ./...` escribe `catalog.jsonl` (o `catalog.md` con
  `-md`) con las piezas de la aplicación: rutas, controllers, casos de uso,
  repositorios y sus implementaciones, fuentes de datos y piezas de dominio,
  con su doc, ubicación y relaciones `uses`/`usedBy` con evidencia. Las
  rutas se identifican como `route:<routeId>`, como en OpenAPI y MCP; el
  resto, por paquete relativo al módulo. `-check` detecta deriva sin
  escribir.
- El gateway importa servicios sin netman desde un contrato OpenAPI 3.0
  o 3.1 fijado: cada operación se elige con un ID estable, y
  `GatewayService.Policy` decide en cada listado y llamada. Un 4xx del
  servicio llega como `http_<status>`, con el `detail` de su Problem si lo
  hay. Un gateway creado con v0.9.0 necesita el `main.go` de
  `netman mcp gateway init` de esta versión para usarlo, conservando su
  `NetmanMCP`.

### Cambiado

- **Incompatible:** los contratos fijados en `gateway.yaml` deben ser
  archivos regulares dentro del módulo del gateway y ocupar como máximo
  1 MiB.
- `netman mcp init` y `netman mcp gateway init` aceptan un directorio
  existente vacío.

## [0.9.0] - 2026-12-07

### Agregado

- OAuth opcional para el MCP embebido (`Config.OAuth`): metadatos de recurso
  protegido (RFC 9728), desafíos Bearer y verificación de audiencia exacta,
  expiración y scopes. La aplicación verifica los tokens. El bearer de MCP
  nunca llega a la API; `Authenticate` puede aportar otra credencial para los
  guards. Una ruta de la API que alcance las rutas de metadatos es un error de
  arranque.
- MCP en un binario aparte con `netman mcp init ./cmd/mcp` y
  `netman mcp generate [-check]`, con un cliente HTTP generado desde un
  manifiesto fijado. En cada listado y llamada, la política del servicio
  confirma en vivo la exposición, los metadatos y la decisión por actor y
  tenant; un cambio de contrato deja la herramienta fuera hasta volver a
  fijarlo. La API solo ejecuta la ruta confirmada (`Netman-Route`). La
  credencial entrante llega a la API solo si `Remote.AcceptAudience` la
  acepta; si no, la obtiene `Remote.Delegate`. API y política comparten
  origen y usan HTTPS salvo en loopback.
- Gateway de varios servicios con `netman mcp gateway init` y
  `netman mcp gateway generate [-check]`: `gateway.yaml` con manifiestos
  fijados, prefijos obligatorios y únicos y filtros por ID. Cada llamada se
  resuelve solo en el servicio dueño del prefijo, con la política y la
  delegación de ese servicio. Las compuestas llaman a varios servicios con
  `mcp.CallGatewayRoute` y un plazo por salto.
- `//netman:mcp id=RouteID` conserva el ID publicado al refactorizar el
  código Go.

### Cambiado

- **Incompatible:** `Config.Remove` compara el patrón con los IDs de ruta,
  como el resto de métodos, y devuelve error si no hay coincidencias.

### Arreglado

- `AddTool` nombra el esquema ausente en lugar de informar JSON inválido.

## [0.8.0] - 2026-12-07

### Agregado

- Runtime MCP embebido con registro manual de rutas, herramientas compuestas,
  prompts y recursos. Aplica la autenticación y la política de la aplicación
  y despacha las rutas por el handler HTTP de netman. El autenticador indica qué valor verificado
  de `Authorization` llega a los guards y la aplicación puede reservar sus
  cabeceras de seguridad. El runtime valida los números JSON sin redondearlos,
  aplica el límite de salida también al negociar el protocolo y comprueba el
  plazo tras la autorización y justo antes de entrar al mux. El límite
  de salida se aplica también a los errores por pánico y admite un mínimo
  de 288 bytes para conservar el código de error y el ID de correlación.

- Exposición MCP por directivas, contrato `mcp.json`, montaje por
  `mcp_gen.go` y extensión de arranque `NetmanMCP`. `-check` verifica
  las salidas y `-inspect` muestra la selección estática.

### Arreglado

- Si faltan entradas en `go.sum`, el generador emite un solo error con
  `go mod tidy` como solución.
- El servidor MCP anuncia la versión de netman enlazada en el binario.

- El montaje MCP rechaza rutas HTTP que alcanzan el path reservado,
  incluidos los patrones con comodines y prefijos. Un handler de
  `Compose.MCP` puede coexistir con el montaje.

## [0.7.0] - 2026-12-07

### Agregado

- OpenAPI usa los comentarios de documentación de Go encima del campo o
  tipo para describir parámetros, propiedades JSON, componentes y tags.
  NT108 avisa cuando dos controllers documentan el mismo tag con textos
  distintos. Los comentarios se recogen en el módulo de la aplicación.
  En un bloque `type (...)` se usa el comentario propio de cada tipo.

### Cambiado

- **Incompatible**. `netman.Run()` es la entrada de la aplicación y el
  generador escribe en el paquete `main` que la llama. Cambia la entrada a
  `func main() { netman.Run() }`. Si el arranque estaba en una librería,
  mueve `NetmanConfig` y las directivas de la API a `main` y elimina la
  declaración anterior de `NewmanScope`. netman lo genera en `main`.
- **Incompatible**. `serve()` deja de generarse. NT011 rechaza sus usos y
  NT010 rechaza un `NewmanScope` propio. NT003 queda retirado. Las pruebas
  de rutas usan `newNetmanClient()` o `netmanHandler()`. Para probar el
  arranque, ejecuta `main()` en un proceso hijo.
- **Incompatible**. `netman.Main` deja de exportarse. Para servir un
  `http.Handler` dentro de un proceso, usa `netman.Serve`. Vuelve a generar
  con `go generate ./...` al actualizar.

### Arreglado

- Con un archivo de `main` a medio escribir, el generador informa el
  error de sintaxis aunque el parser recupere `netman.Run()` y
  `NewmanScope`.
- `netman -explain NT003` indica que el diagnóstico está retirado.

## [0.6.0] - 2026-12-07

### Agregado

- `netman new repository --source local` prepara una fuente de datos en el
  proceso, sin drivers, con su representación privada y su mapper.

- `netman new` crea el esqueleto de una feature o añade casos de uso,
  repositorios y controllers con reglas por capa y regeneración. El flag
  `-dry-run` muestra el plan sin escribir. Las piezas reutilizan una regla
  activa si sus patrones cubren el tipo y el paquete. Si solo algunos tipos
  nuevos de una capa están cubiertos, el comando sale con 1 antes de escribir,
  también con `-dry-run`, e indica cómo completar la cobertura con una sola
  regla. El comando solo añade reglas por capa. Newman valida el YAML
  original y el editado, también con `-dry-run`. Para reconocer las capas y
  el modelo de dominio, las piezas usan los archivos activos en la
  compilación.

- NT401 avisa de imports fuera de los límites de una capa y NT402 de tags
  `json` o `db` en structs de dominio. Se activan en módulos con un paquete
  `internal/<feature>/usecase` y aparecen al generar, con `-check` y en
  `netman dev`.

### Cambiado

- `netman init` crea el servidor en `cmd/server` y el saludo en
  `internal/hello`, con las reglas por capa de newman activas para
  reutilizarlas con `netman new`. Marca los generados como
  `linguist-generated` para que GitHub los colapse en los pull requests.

- **Incompatible:** netman requiere newman v0.9.0, que sube con él (v0.8.0
  trae el cambio incompatible; v0.9.0 agrega lo que usa `netman new`). Si dos
  módulos tienen el mismo nombre base y están en capas de
  `internal/<feature>/` (`domain`, `usecase`, `data`, `data/datasource` o
  `api`), sus métodos de `newmanReplace(t)` llevan ahora la feature:
  `OrdersCreateOrderUseCase` en lugar de `UsecaseCreateOrderUseCase`. Sin
  colisión, o fuera de esas capas, los nombres no cambian. Al actualizar,
  vuelve a generar con `go generate ./...` y corrige las llamadas que el
  compilador marque.

### Arreglado

- `netman init` detecta destinos bloqueados y módulos anidados antes de
  modificar `go.mod`. Las referencias a `netman.Run` son válidas, y para
  identificar la entrada se exige una llamada.

## [0.5.0] - 2026-12-06

### Agregado

- `netman.Run()`, que no devuelve: corre la aplicación registrada con
  `netman.Register` (una `netman.App`) con la misma secuencia y los mismos
  mensajes que `serve()`, y sale del proceso con 0, o con 1 si algo falla.
  Si nada la registró, sale con 1 y el mensaje `netman: no application is
  registered`. Ver [Runtime](README.md#runtime). `Register` y `App` son API
  del código generado, como `Main`.
- `netman_gen.go` registra la aplicación en un `init` con `netman.Register`,
  y `main` es `func main() { netman.Run() }`, que compila antes de generar.
  El `init` solo va en un paquete `main`: si el paquete de `NewmanScope` es
  una librería, netman genera ahí `serve` como antes, sin `init`.
- **NT011** (aviso): el código usa `serve()`, que está obsoleto. Sale en el
  paquete de salida y en sus pruebas (un `serve` local de una prueba no
  cuenta), con lo que hay que cambiar según dónde está.
- **NT014** (error): la aplicación usa `netman.Register` o `netman.App`, que
  son del código generado: `netman_gen.go` ya registra la aplicación, y un
  segundo registro haría `panic` al arrancar. Sale en el paquete de salida y
  en sus pruebas.
- netman declara `NewmanScope` en `netman_scope_gen.go`, un archivo generado
  nuevo: la aplicación ya no lo escribe, y `main.go` queda en
  `func main() { netman.Run() }`.
- El paquete de salida es el paquete `main` que llama a `netman.Run`, esté
  donde esté: netman puede generar desde la raíz del módulo con `main` en
  `cmd/app` (antes, la primera generación daba `undefined: serve`, TM001), y
  `netman dev` compila ese paquete (o, si es la librería de una aplicación
  de antes, el paquete del directorio donde corre, como hasta ahora). Si el paquete de salida cambia, netman
  borra lo que generó en el anterior, `netman_scope_gen.go` incluido.
- **NT010** (aviso): la aplicación declara `NewmanScope`, que ahora declara
  netman. netman usa el suyo y escribe `netman_scope_gen.go` sin
  `NewmanScope`, con la cabecera y la cláusula `package`: no lo borra,
  porque `go generate ./...` lee los archivos del paquete después de correr
  netman y terminaría con `no such file or directory`. `-check` da lo mismo
  con el archivo o sin él.
- **NT012** (error): ningún paquete `main` de los analizados llama a
  `netman.Run`, o lo llaman varios, y netman no sabe dónde generar. Un
  archivo de `main` con un error de sintaxis no da NT012: el error es el de
  sintaxis.
- **NT013** (error): la aplicación declara `NewmanScope` en un paquete que no
  es el de `main`, donde netman declara el suyo.

### Cambiado

- `serve()` queda obsoleto: se sigue generando, con `// Deprecated:`, y usarlo
  es NT011. Una versión posterior deja de generarlo. Cómo pasar a
  `netman.Run()`, también en las pruebas que llamaban a `serve()`, está en
  [Actualizar](README.md#de-serve-a-netmanrun).
- `netman init` escribe `main` como `func main() { netman.Run() }`, sin
  `NewmanScope`, y su `AGENTS.md` lo dice, además de que CI corre
  `netman -check ./...`. Cómo actualizar el de tu aplicación está en
  [Actualizar](README.md#de-serve-a-netmanrun).
- Una aplicación de antes que no llama a `netman.Run` tiene el paquete de
  salida en el de su `NewmanScope`, como hasta ahora, aunque sea una
  librería: ahí netman genera `serve` sin `init`. Hay que pasar la aplicación
  a `main` antes de que una versión posterior quite ese respaldo.
- NT003 solo sale por los parámetros de un `NewmanScope` de la aplicación;
  que newman no encuentre ninguno es un error interno (NT901). Mensajes de
  NT004 (la entrada es `netman.Run()`), NT006, NT103 y NT107, que ya no
  nombran `serve()`, y de NT303, que ya no nombra `NewmanScope`.
- `netman dev` también genera cuando cambia el cuerpo de una función de un
  archivo de un paquete `main`: el generador lee ahí la llamada a
  `netman.Run` y los usos de `serve`. El cuerpo de un test sigue sin generar
  ni reiniciar.

### Arreglado

- Si el paquete de salida cambia (`main`, o el `NewmanScope` de una
  aplicación de antes, pasa a otro paquete), netman borra también el
  `newman_gen.go` que newman dejó en el anterior, y `-check` lo informa como
  `stale`. Antes quedaba, y en un paquete `main` que se quedó sin
  `func main`, `go build ./...` fallaba con `function main is undeclared in
  the main package`. Lo borra en un paquete que fue de salida (tenía un
  `netman_gen.go` de netman), tenga o no `func main`, y en un paquete `main`
  sin `func main`; en los dos casos, salvo que declare `NewmanApplication`.
  Un paquete `main` con `func main` que nunca tuvo un `netman_gen.go` de
  netman conserva el suyo: puede ser otro programa de newman. netman lo
  analiza sin su contenido, así que no falla con NT001 si nombra código que
  se movió con `main`, como su configuración. Ver
  [Lo que se genera](README.md#lo-que-se-genera).
- [Límites](README.md#límites) explica cuándo `go generate ./...` termina con
  `generate: open …: no such file or directory` porque netman borró un
  archivo que go generate todavía no había leído, y que la segunda corrida
  termina bien.

Al actualizar hay que volver a generar con `go generate ./...`: cambian
`netman_gen.go` (el `init` y el `serve` obsoleto) y `netman_gen_test.go` (un
comentario), y hay un archivo nuevo, `netman_scope_gen.go`, que va al repo
con los demás. `netman -check ./...` en CI falla hasta entonces.

## [0.4.1] - 2026-12-06

### Cambiado

- netman requiere tagman v0.3.0 y newman v0.7.0, que suben con él
  (`go get github.com/gucodero/netman@latest`).
- A un TM001 `undefined: newmanStart` netman ya no le agrega el porqué ni el
  enlace a [Límites](README.md#límites): ese error ya no sale por usar un
  identificador de newman (ver «Arreglado»).

### Arreglado

- El código de la aplicación puede usar, fuera de las pruebas, lo que
  declaran los archivos de newman: `newmanStart`, `newmanClose`,
  `newmanInstance`, `newmanContainer`, `newmanBeginScope` y los constructores
  de los módulos desde structs (`users.NewUsersController`), por ejemplo en un
  subcomando de `main` que quiere los módulos sin el servidor. Antes era
  `undefined: newmanStart` (TM001), porque tagman corre antes de que newman
  los declare; ahora tagman se los deja a newman. Un nombre que newman podría
  declarar y no declara, como el constructor de un tipo que no existe, lo
  informa netman con el error del compilador (NT001). Lo que sigue sin poder
  hacerse está en [Límites](README.md#límites): usar lo que un struct recibe
  de un tipo de `newman_gen.go` embebido, y un tag `validate` en un campo
  cuyo tipo usa uno de esos identificadores (TM004, un código nuevo de
  tagman). Con un `newman.yaml` con errores, el constructor de un módulo
  desde structs que el código llama es para tagman un nombre sin declarar:
  junto a ese `undefined: NewItemsController` (TM001), netman informa el
  error de `newman.yaml`, que es la causa.

## [0.4.0] - 2026-12-06

Los arreglos de una auditoría de mantenibilidad de v0.3.0.

Al actualizar hay que volver a generar con `go generate ./...`: cambian
`netman_gen.go` y `openapi.json`, que ahora lleva la marca `x-generator`.
`netman_gen_test.go` cambia solo si importa un paquete de la aplicación que se
llama como una variable del código generado (ver «Arreglado»). El código
generado por v0.3.0 sigue compilando con este runtime.

### Agregado

- **NT008** (aviso): un paquete con directivas `//netman` quedó fuera de los
  patrones, y los paquetes analizados lo importan o está bajo el directorio.
  Sus rutas no se sirven; antes se perdían sin aviso, por ejemplo al correr
  `netman` sin `./...` en una aplicación con rutas en subpaquetes.
- **NT206** (aviso): un parámetro con `UnmarshalText` no tiene `MarshalText`,
  y el cliente de pruebas no sabe escribirlo.
- `netman.Respond`, que llama el código generado para escribir la respuesta.
  Si `Out` no se puede codificar (un `NaN`, un `MarshalJSON` que falla), la
  respuesta es un 500 con el error en el log; antes era un 200 vacío.
- `netman.ParentEnv` (`NETMAN_PARENT_FD`): la aplicación que arranca
  `netman dev` se apaga sola si `netman dev` muere sin detenerla (un
  `kill -9`), en lugar de quedarse con el socket.
- `netman dev` y `netman init`: un segundo Ctrl-C termina sin esperar.
- `netman init` declara el generador como herramienta del módulo (la línea
  `tool` de `go.mod`).
- El README dice qué versión de Go hace falta, cómo sumar netman a un módulo
  que ya existe, la política de versiones y cómo actualizar, y la forma y la
  compatibilidad del JSON de `-json` e `-inspect`. Este registro de cambios.
- Para quien trabaja en netman: `AGENTS.md` en la raíz y CI (`gofmt`,
  `go vet` y las pruebas en cada push a `main` y en cada pull request).
- **NT107** (aviso): dos rutas que `net/http` distingue son el mismo path y
  método en OpenAPI (`GET /files/{path}` y `GET /files/{path...}`, o
  `GET /u/{$}` y `GET /u/`). `openapi.json` describe una sola, y netman dice
  cuál deja fuera; la aplicación sirve las dos.
- **NT009**: donde netman escribe `openapi.json` hay un archivo que no generó.
  No lo reemplaza ni genera nada, tampoco si está junto a un `netman_gen.go`
  generado. Para reconocer el suyo, `openapi.json` lleva
  `"x-generator": "netman"` en la raíz. El que escribió v0.3.0 o anterior, que
  no tiene la marca, se reconoce por su contenido: solo `openapi`, `info`,
  `paths` y `components` en la raíz, `"openapi": "3.1.0"` y el esquema de
  `netman.Problem` en `components.schemas.Problem`.
- **NT207** (aviso): un parámetro cuyo tipo tiene un `UnmarshalText` de otra
  forma, que no recibe un solo argumento o no devuelve solo `error` (por
  ejemplo `UnmarshalText([]byte)` sin resultado). netman no llama a ese método
  y lee el parámetro por su tipo de base, como hacía v0.3.0; ahora lo avisa.
- `gen.Result.Apply`, que escribe como `Write` y devuelve qué hizo con cada
  archivo (`gen.Written`, `gen.Removed` o al día). `Write` y `Check` no
  cambian.
- **Runtime:** el `http.ResponseWriter` que reciben los middlewares y los
  handlers implementa `http.Flusher` y `FlushError`.
- `netman -h` lista los tres comandos (`generate`, `init` y `dev`) y dice que
  `-json` e `-inspect` también escriben los archivos, salvo con `-check`, y
  que `-dry-run` no se combina con `-check`, `-json` ni `-inspect`.
- Para quien trabaja en netman: `go test -short ./...` tarda segundos y salta
  las pruebas que corren los generadores.

### Cambiado

- **Incompatible.** **NT005** cubre también `newNetmanClient` y los
  identificadores reservados que declaran las pruebas del paquete de `main`
  (`serve`, `newNetmanClient` y los que empiezan con `netman`), y se informa
  antes de correr tagman. Uno que chocaba con el código generado ya fallaba,
  con un TM001 (`serve` en `main.go`) o con un NT901 (`netmanDo` en una
  prueba). Uno declarado en las pruebas que no chocaba, como un helper
  `netmanHelper`, se aceptaba: ahora hay que cambiarle el nombre.
- **Incompatible. Runtime:** un `*netman.Problem` con un `Status` fuera de
  400 a 599 se responde como un 500 sin detalles, con el problema original en
  el log. Antes se escribía con ese status: sin `Status`, el cliente recibía
  un 200 vacío, y con 200 o 302 el error salía como un éxito. Un handler que
  devolvía un `Problem` con un status que no es de error tiene que responder
  de otra forma.
- **Runtime:** los 400 de un cuerpo JSON cambian de texto y de puntero. Un
  cuerpo entero del tipo equivocado lleva el puntero `#` (antes `#/`). El
  error del `UnmarshalJSON` o del `UnmarshalText` de un tipo responde «the
  body has a value that cannot be read» (antes «the body is not valid JSON»),
  y un error al leer el cuerpo, «the body could not be read». Los punteros
  escapan `~` y `/`, no incluyen el nombre Go de un struct embebido, y un
  campo desconocido va como una sola clave.
- **Runtime:** la causa de un `Problem` 4xx (`WithCause`) queda en la línea de
  log de la petición, en el atributo `err`, en nivel `INFO` y hasta 1 KiB.
  Antes solo se registraba la de un 5xx.
- **OpenAPI:** un parámetro se describe por cómo lo lee netman: `string` si
  su tipo tiene `UnmarshalText` (`time.Time` conserva `format: date-time`), o
  su tipo de base. Antes seguía a `MarshalJSON` y `MarshalText`.
- **OpenAPI:** los campos de un struct siguen las reglas de `encoding/json`:
  la opción `string` del tag da `string`, `json:"-,"` es la clave `-`, y entre
  dos campos con el mismo nombre queda el menos profundo. `required` ya no
  repite nombres.
- **OpenAPI:** las reglas de tagman de un campo valen todas a la vez. De dos
  cotas queda la más estricta (`min=3,required` es `minLength: 3`) y dos
  reglas con la misma palabra clave van en `allOf`. `required` en un puntero
  deja de admitir `null` y ya no agrega `minLength: 1`; en un `bool` es
  `const: true`; en un struct ya no agrega `minProperties: 1`. Las reglas de
  lo que apunta un puntero dejan pasar `null`. `alpha` y `alphanum` ya no
  aceptan la cadena vacía.
- **OpenAPI:** el `summary` de una operación es la primera oración del
  comentario aunque termine en un fin de línea; antes era el párrafo entero.
- Los mensajes de **NT101** dicen dónde va una directiva que está fuera de
  lugar: «//netman:get goes in the doc comment of a method of a controller,
  not of the package of main».
- A un TM001 `undefined: newmanStart` (u otro identificador de
  `newman_gen.go` usado fuera de las pruebas) netman le agrega el porqué y el
  enlace a [Límites](README.md#límites).
- `netman dev` también vuelve a generar cuando cambia lo que declaran las
  pruebas del paquete de `main`.
- `netman init`, con un netman compilado en su repositorio fuera de un commit
  etiquetado o con cambios sin confirmar, agrega la última versión publicada
  en lugar de una pseudo-versión que puede no existir.
- **Incompatible. Runtime:** `Config.ShutdownTimeout` negativo espera sin
  plazo a las peticiones en curso. Antes `Serve` devolvía «shutting down:
  context deadline exceeded» en cuanto había una. Ahora `MaxBodyBytes` y todos
  los plazos siguen una sola regla: 0 es el valor por defecto y un negativo es
  ninguno.
- **Runtime:** un panic que llega con la respuesta ya empezada se registra
  como `ERROR` y corta la conexión; antes el cliente recibía la respuesta a
  medias como si fuera completa. Un flush cuenta como respuesta empezada.
- `openapi.json` lleva `"x-generator": "netman"`. Después de actualizar,
  `netman -check` da `openapi.json` y `netman_gen.go` por desactualizados una
  vez; `go generate ./...` lo arregla, también si el `openapi.json` de v0.3.0
  no tiene al lado su `netman_gen.go` (un repo que versiona `openapi.json` y
  no los archivos Go).
- Al borrar un `netman_gen.go` que quedó en otro paquete, netman borra el
  `openapi.json` de al lado solo si lo generó él (con la marca, o el de v0.3.0
  o anterior); antes borraba cualquiera. El de la aplicación se queda donde
  está.
- El `newman.yaml` de `netman init` trae activa solo la regla `*Controller`.
  Las de `*Service`, `*Repository`, `*Guard` y `*Middleware` van comentadas y
  se activan con el primer tipo de cada clase: la aplicación nueva genera sin
  avisos NM603.
- `netman init` agrega los módulos antes de escribir sus archivos, y si un
  paso posterior falla quita lo que escribió: se puede volver a ejecutar.
- `netman -h`, `netman init -h` y `netman dev -h` terminan con 0, no con 2.
- Sin `-check`, netman se detiene con un error si un archivo generado existe y
  no se puede leer; antes lo reemplazaba.
- `netman dev` en Windows termina de inmediato con un error que lo dice, en
  lugar de fallar en cada ciclo.
- `netman dev` avisa cuando mata la aplicación por no terminar 15 segundos
  después de `SIGTERM`.
- Se aceptan alias de `context.Context`, `*http.Request`, `http.Handler` y
  `netman.Config` en handlers, guards, middlewares y `NetmanConfig`.
- Los mensajes escriben los tipos con el nombre de su paquete
  (`http.Handler`, `api.Level`), no con la ruta de import entera. Un paquete
  de la aplicación que se llama `http`, `context` o `netman` sale con su ruta
  de import, para no confundirlo con el que el mensaje pide.
- Dos casos que terminaban en NT901 «please report it» tienen su diagnóstico.
  Un parámetro cuyo tipo tiene un `UnmarshalText` que devuelve `error` y no
  recibe un `[]byte` (`UnmarshalText(string) error`, o con `...byte`) es
  NT203. `//netman:use` con una función genérica es NT302.
- `//netman:use` con una constante es NT302, que dice qué es; antes era NT301,
  «nothing named», de un nombre que existe.
- Un fallo interno del generador sale como NT901 con el archivo y la posición;
  antes era un error sin código.

### Arreglado

- `netman init`: `go mod tidy` quitaba de `go.sum` las dependencias del
  generador, y `go run github.com/gucodero/netman/cmd/netman` fallaba con
  `missing go.sum entry`. Una aplicación creada con v0.3.0 o anterior se
  arregla con `go get -tool github.com/gucodero/netman/cmd/netman@versión`.
- El `AGENTS.md` que escribe `netman init` mostraba un ejemplo de ruta con
  comentarios después de las directivas, que copiado tal cual daba NT106 y
  NT301.
- Un controller de un paquete sin tipos propios daba NT901.
- Un helper de las pruebas del paquete de `main` llamado `url`, `json` o
  `strconv` chocaba con los imports del código generado (NT901); también con
  una prueba a medio escribir.
- **OpenAPI:** cada instancia de un tipo genérico tiene su componente
  (`Page_User`, `Page_UserList`, `Page_NullableUser`), y dos tipos con el
  mismo nombre en paquetes distintos ya no se pisan.
- **OpenAPI:** un tipo que se contiene a sí mismo sin ser un struct
  (`type Tree map[string]Tree`) o un struct que se embebe a sí mismo
  terminaban el generador con un desborde de pila.
- `//netman:openapi` con una ruta que choca con otras dos terminaba en un
  panic de `net/http`.
- `netman dev` no generaba cuando cambiaba el comentario del paquete
  (`//netman:title`, `//netman:version`, `//netman:openapi`) o un
  `//go:build`. Tampoco reintentaba una generación fallida si el cambio
  siguiente solo tocaba el cuerpo de una función.
- **Runtime:** una carrera de datos al registrar el error de un handler que
  responde después del plazo de un `http.TimeoutHandler`.
- Si netman genera código que `gofmt` no acepta, que es un bug de netman, el
  error muestra el archivo y las líneas alrededor.
- Dos controllers cuyos nombres generados chocaban daban NT901: `Controller`
  y `CallController` con el mismo método, o `Controller` y `ParamsController`
  si la ruta del primero valida. Ahora la segunda ruta lleva un número en su
  `operationId` y en el método del cliente (`CallControllerGet2`). Los nombres
  de una aplicación que ya generaba no cambian.
- Un paquete de la aplicación llamado como una variable numerada del código
  generado daba NT901: `mw0` con un middleware función, o `g0` con el tipo de
  un request. Ahora se importa con otro nombre (`mw0pkg`), y también los
  llamados `cfg`, `h`, `k` o `T`, que no fallaban (`cfg2`).
- **Runtime:** `json.Marshal` de un `netman.Problem` por valor (también dentro
  de un slice o de un map) escribía los campos Go y la causa, no el cuerpo
  `problem+json`.
- **Runtime:** un status informativo (1xx, como 103 Early Hints) quedaba como
  el status de la línea de log, y un panic después de él no se respondía.
- `netman dev -tags x` compilaba sin los tags de `GOFLAGS`, con los que sí
  generaba.
- `netman init -dir app` sin `go.mod` ni ruta de módulo dejaba creado el
  directorio vacío.
- En el log de `netman dev`, los avisos de la generación se pegaban a la línea
  «generated the code».

## [0.3.0] - 2026-12-05

### Agregado

- El `info` de OpenAPI sale del comentario del paquete de `main`: su texto es
  la descripción, y `//netman:title` y `//netman:version` dan el título y la
  versión.
- `//netman:openapi /openapi.json` sirve el `openapi.json` desde la
  aplicación.
- `//netman:prefix` sobre el tipo del controller: la ruta de cada handler es
  relativa al prefijo.

## [0.2.0] - 2026-12-05

### Agregado

- Middlewares por ruta y por controller: `//netman:use` acepta, además de
  guards, un módulo con `Wrap(next http.Handler) http.Handler`
  (`netman.Wrapper`) o una función `func(http.Handler) http.Handler`
  (`netman.Middleware`), y también va sobre el tipo del controller.
  `netman init` suma la regla `*Middleware` a `newman.yaml`.
- `NetmanConfig`: la aplicación configura el servidor con módulos de newman.
  `Config.Middlewares` envuelve todas las rutas.
- **NT007** (`NetmanConfig` sin la forma esperada) y **NT303** (un middleware
  no puede ser scoped).

### Cambiado

- **NT301** y **NT302** valen también para los middlewares: un nombre
  desconocido en `//netman:use`, y uno que no es un guard ni un middleware.

## [0.1.0] - 2026-12-05

### Agregado

- El runtime: errores RFC 9457 (`netman.Problem`), binding, validación con
  422 por campo, y el servidor con sus defaults.
- El generador: rutas, binding, validación, guards y `serve()`, encadenando
  tagman, newman y netman en memoria, con `-check`, `-dry-run`, `-json` y
  `-explain`.
- `openapi.json` en OpenAPI 3.1, con las reglas de tagman como JSON Schema.
- El cliente de pruebas (`newNetmanClient`) e `-inspect`.
- `netman init` y `netman dev`.

[Sin publicar]: https://github.com/gucodero/netman/compare/v0.14.0...HEAD
[0.14.0]: https://github.com/gucodero/netman/compare/v0.13.1...v0.14.0
[0.13.1]: https://github.com/gucodero/netman/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/gucodero/netman/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/gucodero/netman/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/gucodero/netman/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/gucodero/netman/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/gucodero/netman/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/gucodero/netman/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/gucodero/netman/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/gucodero/netman/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/gucodero/netman/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/gucodero/netman/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/gucodero/netman/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/gucodero/netman/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/gucodero/netman/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/gucodero/netman/releases/tag/v0.1.0
