<h1 align="center"><img src="doc/gopher-logo.svg" alt="netman" width="200"></h1>

Framework para APIs REST en Go inspirado en NestJS y Angular: controllers,
services, repositories y guards, con la inyección de dependencias de
[newman](https://github.com/gucodero/newman) por detrás y la validación de
[tagman](https://github.com/gucodero/tagman). Todo se genera al compilar: sin
reflection en runtime.

> **Estado: en diseño.** Este README describe la API acordada hasta ahora;
> todavía no hay código.

## Cómo se ve

```go
package users

// Módulos desde structs: el sufijo los registra (newman.yaml) y newman infiere
// su vida: singleton, o uno por petición si dependen de algo por petición.
type UsersController struct {
	users *UsersService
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
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

func main() { os.Exit(serve()) } // serve() es generado
```

Esa línea corre tagman, newman y el generador de netman, en ese orden. Cada
herramienta se puede usar sola.

## Decisiones

<img src="doc/gopher.svg" alt="El gopher de netman: un cartero con bolso y un sobre 200" width="150" align="right">

- **Una sola forma de hacer cada cosa.** El generador rechaza las demás con un
  error que explica la forma correcta.
- **Directivas para las funciones, tags para los campos.** Ruta, verbo, status
  y guards van en directivas sobre el método. De dónde viene cada dato (`path`,
  `query`, `header`, `cookie`, `Body`) y cómo se valida van en tags.
- **Ruta completa en cada handler**, sin prefijo en el controller: un `grep`
  encuentra el handler de cualquier ruta.
- **Una firma de handler:** `(ctx, In) (Out, error)`.
- **Errores en RFC 9457** (`application/problem+json`): `netman.NotFound(...)`
  y similares. Cualquier otro error es un 500 sin detalles para el cliente.
- **Pocos conceptos:** Controller, Service, Repository, Guard y Middleware. Los
  interceptors de Nest son middleware, los pipes son binding y validación, y
  los filters, errores. Sin `@Module`: el paquete es el módulo.
- **Seguro por defecto:** límite de body, timeouts, JSON estricto, recover,
  request ID y logs con `slog`.
- **Pensado también para agentes:** errores con código estable y salida
  `-json`, `netman inspect --json` con las rutas y sus tipos, `openapi.json`
  versionado en el repo con `-check` en CI, cliente tipado para pruebas, y
  `netman init` con un `AGENTS.md`.

## Desarrollo con recarga: `netman dev`

Go no puede reemplazar código dentro de un proceso en marcha como el HMR de
Node, así que `netman dev` reinicia el proceso, pero hace solo el trabajo
necesario:

1. Observa los archivos y sabe exactamente cuáles cambiaron.
2. Con el grafo de paquetes (`go list -deps`) calcula qué paquetes quedan
   invalidados, y vuelve a correr solo los generadores afectados: tagman en los
   paquetes de DTOs que cambiaron, newman si cambió el grafo de dependencias, y
   netman si cambiaron rutas. Un cambio dentro del cuerpo de una función no
   regenera nada.
3. No reescribe un archivo generado si queda igual, para no invalidar la caché
   de compilación de Go, que recompila solo los paquetes afectados.
4. Mantiene abierto el socket del servidor y se lo pasa al proceso nuevo: las
   peticiones esperan durante el reinicio en vez de fallar.

## Licencia

MIT
