# Diseño: netman sobre newman y tagman

> **Registro histórico.** Es el plan acordado el 2026-12-05, antes de escribir
> el código, que se implementó en tagman v0.2.0, newman v0.6.0 y netman
> v0.1.0. La referencia vigente es el [README](../README.md).
>
> - **El plan** va de «Lo que necesita netman» a «Decisiones tomadas». Habla
>   en presente de lo que entonces faltaba («hoy newman y tagman solo existen
>   como comandos») y no se actualiza. Donde nombra algo que al final se llamó
>   de otra forma o no se hizo, lo dice una nota **[entre corchetes]**.
> - **Lo implementado** está en
>   [Cambios al implementar](#cambios-al-implementar): en qué se apartó el
>   código del plan, y lo que netman agregó después (v0.2.0 y v0.3.0), que el
>   plan no cubre.

## Lo que necesita netman

`go generate` con netman corre tres generadores en orden: tagman (métodos
`Validate`), newman (contenedor) y netman (rutas, binding, `serve()` y
OpenAPI). Hoy newman y tagman solo existen como comandos, y eso no alcanza:

1. **Encadenar en memoria.** newman tiene que ver los `tagman_gen.go` nuevos y
   netman los dos anteriores, sin escribir nada entre pasos: si un paso falla
   no se escribe ningún archivo, y `-check` compara los tres juntos.
2. **Saber qué se generó.** netman llama a los módulos de newman desde su
   código (necesita los nombres de los accesores) y arma el `openapi.json` con
   las reglas de tagman (`min`, `max`, `email`, `oneof`…).
3. **Diagnósticos uniformes.** `netman -json` junta los NMxxx, TMxxx y los
   suyos (NTxxx) en una sola lista con la misma forma.
4. **Cancelar.** `netman dev` aborta una generación en curso cuando cambia otro
   archivo.

Correr en el mismo proceso no trae problemas de versiones: `go run
github.com/gucodero/netman/cmd/netman` usa la lista de módulos del proyecto,
así que el generador de tagman que corre es el de la misma versión que el
runtime de tagman que compila el proyecto.

## 1. Paquete `gen` en newman y tagman

`github.com/gucodero/newman/gen` y `github.com/gucodero/tagman/gen`, con la
misma forma. Lo que hoy está en `internal/generator` pasa a este paquete; los
comandos quedan como una capa fina sobre él.

```go
package gen

type Config struct {
	Dir      string
	Patterns []string
	Tags     []string            // se suman a los de GOFLAGS
	Overlay  map[string][]byte   // archivos de pasos anteriores, aún sin escribir
	NoVerify bool                // quien orquesta verifica una sola vez al final
}

func Run(ctx context.Context, cfg Config) (*Result, error)

type Result struct {
	Files       []File       // ruta, contenido (nil: se borra) y estado
	Diagnostics []Diagnostic // también las advertencias
	Program     *Program     // qué se generó; nil si hay errores
}

func (r *Result) OK() bool                    // sin errores
func (r *Result) Overlay() map[string][]byte  // Files listo para el paso siguiente
func (r *Result) Check() ([]FileStatus, error)
func (r *Result) Write() error                // atómico; no toca lo que no cambió

type Diagnostic struct { // misma forma JSON en los dos, la de newman -json
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Severity string   `json:"severity"` // error | warning
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Details  []string `json:"details,omitempty"`
	Doc      string   `json:"doc"`
}
```

- **Errores:** `Run` devuelve `error` solo por fallas del entorno (no está
  `go`, se canceló el contexto); los problemas del código del usuario van en
  `Diagnostics`. Hoy los dos los mezclan en el `error`.
- **`Program` de newman:** el que ya imprime `-inspect`, con un campo nuevo por
  módulo, `Accessor`: la expresión que lo obtiene (`newmanInstance.dbSingleton()`
  o `s.usersControllerScoped()`). Así netman no adivina nombres. **[El campo
  `Accessor` no existe: el `Program` ya traía `method`, `inScope` y `field`,
  y con ellos netman arma la expresión.]**
- **`Program` de tagman:** los structs con `Validate` y, por campo, su ruta
  JSON, sus reglas con argumentos y si valida elementos o un valor anidado. De
  ahí sale el esquema de OpenAPI.
- **tagman `-json`** (pendiente desde v0.1.0) se implementa sobre esto, con el
  mismo formato que `newman -json`.

## 2. `netman generate`, paso a paso

```
tagman.Run(NoVerify)                       → overlay A
newman.Run(Overlay: A, NoVerify)           → overlay A+B, Program de newman
netman: análisis (con A+B) + codegen       → overlay A+B+C
verificación única: compila con A+B+C      → TM901 / NM901 / NT901 según el archivo
Write() de los tres, o Check() con -check
```

- Una sola verificación en vez de tres (cada una cuesta ~0,1–0,2 s).
- **Archivos propios desactualizados:** newman deja de usar el build tag
  `newmangen` y, como tagman, ignora sus `newman_gen.go` con un overlay. Así
  ningún paso depende de tags y un archivo viejo de un paso no rompe al
  siguiente.
- Cada herramienta sigue funcionando sola y genera exactamente lo mismo que
  dentro de netman: `newman -check` en CI no se contradice con `netman -check`.

## 3. Cómo netman usa el contenedor

- **Controllers, services, repositories y guards son módulos de newman**
  desde structs: `netman init` escribe un `newman.yaml` con una regla
  `structs` por sufijo (`*Controller`, `*Service`, `*Repository` y `*Guard`),
  y `lifetime: auto` decide si cada uno es singleton o uno por petición.
  **[Desde v0.2.0 hay una quinta regla, `*Middleware`. Las cinco están en el
  [README](../README.md#newmanyaml); `netman init` escribe activa la de
  `*Controller` y comentadas las demás, hasta que haya un tipo de cada
  clase.]**
- **`NewmanScope` lo declara el usuario** en `main.go` (lo escribe `netman
  init`): `func NewmanScope(ctx context.Context, r *http.Request) {}`. netman
  lee sus parámetros en el `Program` de newman y acepta solo esos dos tipos
  (otro parámetro es un diagnóstico NT con la explicación).
- **`serve()`** (en `netman_gen.go`, paquete `main`) abre un scope por
  petición con `newmanBeginScope(r.Context(), r)`, obtiene el controller con su
  `Accessor` **[con `newmanInstance.<method>()` o `s.<method>()`]**, hace el
  binding, llama a `Validate`, al handler, y cierra el scope con `End(err)`.
- **Sin `NewmanApplication`** en una app de netman: el punto de entrada es
  `serve()`. Para eso newman genera además `newmanStart()` (construye los
  singletons `eager`) y `newmanStop()` (cierra los singletons) **[se llama
  `newmanClose()`, que newman ya generaba]**, y `runApp` pasa a usarlos.
  netman rechaza un `NewmanApplication` con un diagnóstico.
- **Pruebas:** el cliente tipado de netman usa los `newmanReplace` que newman
  ya genera para sustituir módulos.

## 4. Errores de validación en la respuesta

netman responde 422 con `application/problem+json` (RFC 9457) y un error por
campo:

```json
{
  "type": "about:blank",
  "title": "Unprocessable Entity",
  "status": 422,
  "detail": "the request has invalid values",
  "errors": [
    {"in": "body",  "pointer": "#/contacts/1/phone", "rule": "required", "detail": "is required"},
    {"in": "query", "name": "limit", "rule": "max", "params": ["100"], "detail": "must be at most 100"}
  ]
}
```

Para el `pointer` netman necesita la ruta por segmentos: hoy `FieldError.Path`
es un string (`contacts[1].phone`, `labels[x]`), y una clave de mapa con `.` o
`]` no se puede separar sin ambigüedad. En tagman v0.2.0:

- `FieldError.Path` pasa a ser `tagman.Path`, una lista de segmentos (campo,
  índice o clave): `Path.String()` da el texto de hoy y `Path.Pointer()` el
  JSON Pointer;
- `FieldError` y `Errors` se serializan a JSON con `path`, `pointer`, `rule`,
  `params` y `message`.

Rompe el código generado por v0.1.0 (se regenera con `go generate`), y el
costo se paga solo cuando un campo falla: validar un valor correcto sigue sin
reservar memoria.

En un `In` de netman, el primer segmento dice de dónde vino el dato: el campo
`Body` es el cuerpo y los demás llevan su tag (`path`, `query`, `header`,
`cookie`), que también da el `name` del error.

## 5. OpenAPI desde las reglas

Cada regla de tagman pasa a JSON Schema (`required`, cotas, `enum`, `format`,
`pattern`), y una regla propia queda en `x-tagman-rules`. La tabla vigente,
regla por regla, está en el [README](../README.md#openapi).

## 6. Orden de trabajo

1. **tagman v0.2.0:** paquete `gen`, `-json`, `Program` y segmentos de ruta.
2. **newman v0.6.0:** paquete `gen`, `Accessor` en el `Program` **[no se
   agregó]**, overlay en vez del tag `newmangen`, `newmanStart`/`newmanStop`
   **[`newmanClose`]**.
3. **netman v0.1.0:** análisis de controllers y rutas, binding, `serve()`,
   errores RFC 9457, `generate` con `-check` y `-json`. Después OpenAPI, el
   cliente tipado, `inspect` **[es el flag `-inspect`, no un comando]**,
   `init` y `dev`.

## Decisiones tomadas

- **`FieldError.Path` como segmentos** (sección 4), con el cambio incompatible
  en tagman v0.2.0 (implementado en gucodero/tagman#4).
- **Sin `NewmanApplication` en apps de netman** (sección 3): `serve()` es la
  entrada, y newman genera `newmanStart` y `newmanClose` **[en el plan,
  `newmanStop`]**.
- **El paquete se llama `gen`** y no va en la raíz del módulo, para que el
  runtime que importa cada proyecto no arrastre `go/packages`.

## Cambios al implementar

- **Sin campo `Accessor`:** el `Program` de newman ya decía cómo llegar a cada
  módulo con `method` (más `inScope`) y `field`. netman arma la expresión:
  `newmanInstance.<method>()` o `s.<method>()`.
- **`newmanClose` en vez de `newmanStop`:** newman ya generaba `newmanClose`.
  Sin `NewmanApplication`, genera siempre `newmanStart` y `newmanClose`, y
  escribe `newman_gen.go` junto a `NewmanScope` sin necesitar `-out`.
- **Archivos de pasos posteriores:** tagman y newman corren antes que netman,
  pero `main` llama a `serve()`, que está en `netman_gen.go`. netman les pasa en
  el overlay un `netman_gen.go` mínimo (`codegen.Stub`) que declara, sin
  hacer nada, lo que el archivo real declara aparte de las rutas: `serve`,
  `netmanConfig`, `netmanHandler`, `netmanRouter`, `netmanOpenAPI` y
  `netmanOpenAPISpec`. Así un archivo que falta o quedó viejo no los rompe, y
  el código de la aplicación puede usar cualquiera de esos nombres. Una prueba
  compara el stub con el archivo generado. A tagman además le vacía los
  archivos de newman, que pueden no compilar. Ni tagman ni newman tuvieron que
  cambiar para esto. **[Sí para lo que declaran los archivos de newman: sin
  ellos, tagman informaba `undefined: newmanStart` en el código que los usa.
  Desde tagman v0.3.0 y newman v0.7.0, netman le pasa a tagman
  `newman.Declares` como `Config.Pending`: tagman deja pasar por su nombre lo
  que newman puede declarar, y lo que al final nadie declara lo informa
  netman al cargar los paquetes con los archivos de newman (NT001). Los
  nombres y la cabecera de los archivos de los dos generadores, que netman
  copiaba, salen de sus paquetes `gen`.]**
- **OpenAPI:** `openapi.json` se genera junto a `netman_gen.go`, en
  OpenAPI 3.1 (JSON Schema 2020-12, que admite reglas al lado de un `$ref`).
  `info` sale del comentario del paquete de `main` (`//netman:title`,
  `//netman:version` y su texto), y `//netman:openapi` lo sirve desde una
  constante de `netman_gen.go`, sin `go:embed`, para no depender del overlay.
  JSON no tiene dónde poner la cabecera `Code generated` de los archivos Go:
  el documento lleva `"x-generator": "netman"` en la raíz, y netman solo
  reemplaza un `openapi.json` con esa marca o uno de v0.3.0 o anterior, que
  no la tiene y se reconoce por su contenido: `openapi`, `info`, `paths` y
  `components` en la raíz y nada más, `"openapi": "3.1.0"` y el esquema de
  `netman.Problem` en `components.schemas.Problem`. Cualquier otro es de la
  aplicación, esté o no junto a un `netman_gen.go` generado (NT009). Con la
  misma regla borra el que quedó en otro paquete junto a un `netman_gen.go`
  generado; el de la aplicación lo deja.
- **`netman generate`** es también el comando sin subcomando:
  `netman [flags] ./...`.
- **`netman dev` corre la cadena entera o nada:** el plan no decía cómo
  decide `netman dev` qué volver a generar, y no lo hace por generador. Con
  cada cambio revisa si solo cambiaron cuerpos de funciones, comparando cada
  archivo sin esos cuerpos. En ese caso no genera, salvo que la última
  generación haya fallado: esa queda pendiente y se reintenta con el
  siguiente cambio. Si no, corre la cadena entera, que tarda alrededor de un
  segundo. La caché de compilación de Go se encarga del resto.
- **`netman init`** agrega netman, newman y tagman en las versiones con las que
  se compiló el netman que corre, y escribe un `AGENTS.md` en inglés, como los
  comentarios del código generado. Su `newman.yaml` trae activa solo la regla
  `*Controller`: las de `*Service`, `*Repository`, `*Guard` y `*Middleware` van
  comentadas hasta que la aplicación tenga un tipo de cada clase, porque una
  regla que no coincide con ningún tipo es un aviso de newman (NM603) y la
  aplicación nueva genera sin avisos.
- **Después de v0.1.0, fuera del plan:** v0.2.0 agregó los middlewares
  (`//netman:use` acepta además un módulo con `Wrap` o una función
  `func(http.Handler) http.Handler`, en una ruta o sobre el tipo del
  controller, y `netman init` suma la regla `*Middleware` a `newman.yaml`) y
  `NetmanConfig`, que configura el servidor con módulos de newman. v0.3.0
  agregó `//netman:prefix` sobre el tipo del controller: con él, la ruta de
  cada handler es relativa al prefijo.
