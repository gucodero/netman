# Registro de cambios

Lo que cambia en netman para quien lo usa, por versión. El formato es el de
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/), y las versiones
siguen el [versionado semántico](https://semver.org/lang/es/): mientras la
versión sea 0.x, una versión menor puede traer cambios incompatibles, que aquí
van marcados con **Incompatible**. Qué es API y cómo actualizar está en
[Versiones](README.md#versiones), en el README.

## [Sin publicar]

Al actualizar hay que volver a generar con `go generate ./...`: cambian
`netman_gen.go` y `netman_gen_test.go`, y `openapi.json` si la API usa lo que
se nombra abajo. El código generado por v0.3.0 sigue compilando con este
runtime.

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

### Cambiado

- **NT005** cubre también `newNetmanClient` y los identificadores reservados
  que declaran las pruebas del paquete de `main`, y se informa antes de correr
  tagman: antes terminaba en un TM001 o en un NT901.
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

[Sin publicar]: https://github.com/gucodero/netman/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/gucodero/netman/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/gucodero/netman/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/gucodero/netman/releases/tag/v0.1.0
