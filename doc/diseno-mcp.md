# Diseño del MCP de netman

> **Decisiones del 2026-12-07.** El primer MCP de la API es embebido,
> con autenticación de la aplicación, autorización por actor y tenant
> y ejecución por el router HTTP. OAuth precede a B y C en el tramo 3.
> Las herramientas declaran sus efectos con anotaciones sobrescribibles.
> Cada servicio implementa la confirmación que requieran sus escrituras.
> La referencia del código es `main` en netman v0.6.0. Las versiones
> posteriores de este documento son una propuesta de publicación.

## 1. Resumen y decisiones aprobadas

- Los comentarios normales de Go describen la API y el catálogo. Las
  directivas controlan qué rutas pasan al MCP. Una ruta expuesta produce
  una herramienta con nombre, descripción, esquemas y anotaciones.
- Las formas A (embebido), B (`cmd/mcp`) y C (gateway en su propio
  módulo) comparten el contrato generado. A despacha en memoria, B y C
  usan HTTP. `mcp.json` es el contrato versionado de las rutas
  exportables.
- En A, la aplicación autentica `/mcp`, resuelve actor y tenant,
  filtra `tools/list` y reautoriza cada llamada. El despacho reenvía
  el valor verificado de `Authorization` que devuelve el autenticador,
  si lo hay, a los guards de la ruta. El tenant se deriva de
  la identidad o se verifica contra ella en cada operación.
- El equipo puede ajustar herramientas, agregar operaciones compuestas
  y escribir instrucciones, prompts y recursos en `NetmanMCP`.
  Netman genera las anotaciones de efectos y permite sobrescribirlas.
  La aplicación puede ofrecer herramientas de validación y confirmación
  con sus propias reglas y persistencia.
- El catálogo vectorizable documenta el código. El MCP de desarrollo
  lo consulta por stdio y reutiliza los comandos de netman.

## 2. Comentarios y modelo compartido

Hoy `analysis.Route` lleva los datos de la operación. OpenAPI usa el
comentario del handler para el resumen y la descripción, aplica las
reglas de tagman a parámetros y cuerpos y elige el esquema de salida
según el estado declarado (`internal/analysis/analysis.go:107`,
`internal/openapi/openapi.go:131`, `internal/openapi/openapi.go:137`,
`internal/openapi/openapi.go:164`, `internal/openapi/openapi.go:171`).
Los componentes se deduplican al recorrer los tipos
(`internal/openapi/openapi.go:249`, `internal/openapi/openapi.go:352`).

| Comentario Go | Destino |
|---|---|
| Handler | Primera frase en `summary`, texto completo en la descripción de la operación y de la herramienta |
| Campo de `In`, `Body` u `Out` | Descripción del parámetro o de la propiedad JSON |
| Tipo de cuerpo o respuesta | Descripción del componente |
| Tipo del controller | Descripción del tag en OpenAPI |
| Paquete, caso de uso, repositorio, fuente o modelo | Descripción de la feature o pieza en el catálogo |

Recoger documentación del AST y asociarla al objeto de tipos que declara
cada símbolo. Usar las mismas reglas de selección de campos que el
esquema y el binder, incluidos tags JSON y campos embebidos. Recoger
comentarios solo en el módulo de la aplicación, también para los DTO
importados de otros paquetes de ese módulo. Los DTO de otros módulos
aportan su esquema sin sus descripciones. En un bloque `type (...)`, usar
el comentario propio de cada tipo. Omitir descripciones cuando falte
comentario. Resolver conflictos de descripción de un tag por diagnóstico.
Emitir un aviso
NT nuevo por ruta expuesta sin comentario y registrar su fixture,
tabla y documentación. Mantener el texto de OpenAPI y MCP a partir del
mismo modelo interno, con referencias serializadas para cada formato.

## 3. Exposición, generación y contrato

`//netman:mcp /mcp` en la documentación del paquete de salida monta
Streamable HTTP en A. `//netman:mcp` en el método o su controller
selecciona rutas. `//netman:mcp -` en el método excluye ese método,
aun cuando el controller esté marcado. La selección de rutas también
puede alimentar el manifiesto con A desactivado. Diagnosticar directivas
fuera de lugar, duplicadas o incompatibles y colisiones del montaje con
otras rutas, incluido OpenAPI. El selector exterior intercepta el path
del montaje antes de entrar al mux, para cualquier método HTTP. Validar
con las reglas del mux si una ruta literal, un comodín o un prefijo
alcanza ese path.

En `internal/orders/api`, el campo `SKU` describe cómo identificar el
artículo. El mismo comentario llega a OpenAPI y al esquema de la
herramienta, aunque sus representaciones ubiquen la propiedad en sitios
distintos. El comentario del handler explica la precondición de negocio.

```go
type CreateOrderIn struct {
	DryRun bool `query:"dryRun"`
	Body   CreateOrderBody
}

type CreateOrderBody struct {
	// SKU identifies the item whose stock is checked.
	SKU string `json:"sku"`
}

type OrderOut struct {
	ID string `json:"id"`
}

// Create records an order after checking stock for the item.
//
//netman:post /orders
//netman:status 201
//netman:mcp
func (c *OrdersController) Create(ctx context.Context, in CreateOrderIn) (OrderOut, error) {
	return c.create.Execute(ctx, in)
}
```

El contrato tiene tres filtros sucesivos sobre las rutas derivadas.

1. **Ruta.** Opt-in en el método o controller, con exclusión local en
   el método.
2. **Servicio.** `NetmanMCP` puede quitar nombres o patrones, renombrar
   y describir las rutas registradas y reducir la exposición por entorno.
   Las compuestas son declaraciones nuevas con handler y autorización
   propios. Un nombre retirado queda indisponible también por llamada
   directa. La autorización por actor se aplica a la selección resultante.
3. **Gateway.** Cada servicio tiene prefijo y patrones `include` y
   `exclude`, con precedencia de la exclusión. El gateway restringe
   el conjunto exportado y vuelve a autorizar por actor al listar y llamar.
   Las compuestas definidas en el propio gateway siguen su política local
   y las políticas de cada llamada descendente.

| Campo | Contrato |
|---|---|
| `name` | Derivado del `operationId` en snake case, con la convención `OrdersControllerCreate` → `orders_create`. Diagnosticar nombres inválidos o colisiones después de cualquier prefijo o renombre |
| `inputSchema` | Objeto a partir de path, query, encabezados funcionales y cuerpo. Usar grupos `path`, `query`, `headers` y `body` si están presentes. Mantener nombres JSON, tipos, obligatoriedad y reglas representables. Resolver referencias locales con `$defs` |
| `outputSchema` | Esquema de la representación JSON que devuelve HTTP, dentro de un objeto de resultado MCP. Validar la representación efectiva antes de entregarla |
| `annotations` | Valores explícitos y sobrescribibles en la extensión. Las autorizaciones y la validación se aplican con independencia de estos indicios |

Los grupos por fuente mantienen separados dos campos con el mismo nombre
y conservan la obligatoriedad de cada origen. MCP comparte el escape,
la conversión a texto y la repetición de valores con el cliente generado
(`internal/codegen/client.go:126–149`,
`internal/codegen/client.go:159–225`). El adaptador conserva la
presencia de cada argumento para que un `false`, cero o cadena vacía
explícitos se envíen incluso cuando el cliente generado omite esos
valores. Los
argumentos solo pueden llenar campos declarados. La autenticación,
las cookies de sesión y la identidad quedan bajo control del adaptador.
Una ruta seleccionada con cualquier binding `cookie`, incluidas las
cookies funcionales, recibe un diagnóstico en el campo y bloquea la
generación. Así la herramienta conserva el contrato HTTP completo sin
abrir un canal de credenciales en los argumentos. Otras fuentes sin
traducción soportada siguen la misma regla.

En `tools/list`, un actor autorizado ve la herramienta de este ejemplo
tras aplicar la extensión de abajo. `query` es opcional y
`{"query":{"dryRun":false},"body":{"sku":"A42"}}` envía
`POST /orders?dryRun=false`. La envoltura `data` deja un objeto de
resultado uniforme al margen del tipo JSON de la respuesta HTTP.

```json
{
  "tools": [{
    "name": "orders_create",
    "description": "Create records an order after checking stock for the item.",
    "inputSchema": {
      "type": "object",
      "properties": {
        "query": {"type": "object", "properties": {"dryRun": {"type": "boolean"}}, "additionalProperties": false},
        "body": {"type": "object", "properties": {"sku": {"type": "string", "description": "SKU identifies the item whose stock is checked."}}, "required": ["sku"], "additionalProperties": false}
      },
      "required": ["body"],
      "additionalProperties": false
    },
    "outputSchema": {"type": "object", "properties": {"data": {"type": "object", "properties": {"id": {"type": "string"}}, "required": ["id"]}}, "required": ["data"]},
    "annotations": {"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false}
  }]
}
```

Esta es la entrada de la misma operación en `mcp.json`. Por brevedad se
muestran el binding y los metadatos base. El objeto `tool` incluye también
los dos esquemas del listado. El manifiesto conserva la anotación
generada para POST porque el hook se ejecuta al arrancar.

```json
{
  "x-generator": "netman",
  "version": 1,
  "routes": [{
    "routeId": "OrdersControllerCreate",
    "method": "POST",
    "path": "/orders",
    "status": 201,
    "bindings": {"query": {"dryRun": "dryRun"}, "body": "json"},
    "tool": {
      "name": "orders_create",
      "description": "Create records an order after checking stock for the item.",
      "annotations": {"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false}
    }
  }]
}
```

`mcp_gen.go` y `mcp.json` entran en `gen.Result.Files` con orden y
codificación deterministas. Al desactivar la exposición se conserva
`mcp_gen.go` en el paquete de salida, con cabecera de propiedad y
cláusula de paquete, sin declaraciones MCP. Se retira el Go obsoleto
de otros paquetes según el mecanismo existente (`gen/gen.go:203–211`).
Se retira el `mcp.json` generado donde quede obsoleto, incluido el
paquete de salida, porque `go generate` recorre archivos Go. Solo se
reemplaza o retira JSON con la marca raíz `"x-generator": "netman"`.
Si se necesita escribir en un destino ajeno, se diagnostica la
colisión (`gen/gen.go:291–323`, patrón de OpenAPI).

Incluir el Go generado en la verificación final con overlays y
comprobar la deriva de ambas salidas con `-check`
(`gen/gen.go:229`, `gen/gen.go:838`). Reservar símbolos y destinos
y aportar stubs si la carga inicial requiere las declaraciones del
Go generado (`gen/gen.go:451–474`). Construir la extensión de `-inspect`
en `describe` para mostrar opt-in, ID y nombre base, identificados
como selección estática (`gen/describe.go:83`). Estos campos son
aditivos bajo la regla de compatibilidad del JSON
(`cmd/netman/main.go:101`, [La salida JSON del README](../README.md#la-salida-json)).

`cmd/server/mcp.go` se crea una vez y queda a cargo de la aplicación.
La firma propuesta es `func NetmanMCP(m *netmanmcp.Config, deps...) error`,
donde `netmanmcp` importa `github.com/gucodero/netman/mcp`. El
registro permite renombrar, describir, quitar, anotar y agregar. Las
dependencias de arranque son singletons, validadas como en
`NetmanConfig` (`internal/analysis/analysis.go:538`,
`internal/codegen/codegen.go:297`). Un handler compuesto que requiere
dependencias por llamada las resuelve con un scope explícito y lo cierra
al terminar. Un error de registro impide el arranque. Las instrucciones
de `initialize`, prompts y recursos se escriben en la misma extensión.
Las instrucciones son generales para el servidor. La política decide
qué prompts y recursos se listan y vuelve a decidir al obtenerlos,
leerlos o resolver plantillas.

La API de registro propuesta se ilustra en el `mcp.go` del ejemplo.
El ID identifica la ruta aunque cambie su nombre público.
`DestructiveHint: false` describe una creación que no modifica pedidos
existentes. El hook de autorización decide por actor y tenant, y se
aplica tanto a rutas como a compuestas. La autenticación HTTP, instalada
en el montaje exterior, devuelve el principal verificado para la política
y el valor verificado de `Authorization` para el despacho. Un valor vacío
omite la cabecera. La compuesta aplica además su propia política.

```go
func NetmanMCP(m *netmanmcp.Config, orders *OrdersMCP) error {
	if err := m.SetDestructiveHint("OrdersControllerCreate", false); err != nil {
		return err
	}
	m.Authenticate = orders.Authenticate
	m.Authorize = orders.Authorize
	return m.AddTool(netmanmcp.Tool{
		Name:         "orders_review",
		Description:  "Check stock and preview a proposed order.",
		InputSchema:  orders.ReviewInputSchema(),
		OutputSchema: orders.ReviewOutputSchema(),
		Annotations:  netmanmcp.Annotations{ReadOnlyHint: true},
		Authorize:    orders.AuthorizeReview,
		Handler:      orders.Review,
	})
}
```

`orders.Authorize` recibe el principal y la operación, y en la llamada
puede evaluar sus argumentos. `orders.AuthorizeReview` autoriza la
operación compuesta. `orders.Review` combina consulta de stock
y cálculo de la vista previa con las comprobaciones de negocio de ambas
operaciones. Los esquemas forman parte de su registro local.

## 4. Forma A y frontera de autorización

Construir el mux de la API una vez y envolverlo una vez con
`netman.Handler(cfg, netmanRouter)`. Compartir ese handler entre la API
HTTP y el adaptador. La composición se hace después de ese wrapper.
Hoy `run` pasa el router a `Main` y el servidor aplica el wrapper al
handler recibido. Para A, extraer el arranque con un handler ya
compuesto y mantener el wrapper actual en las entradas existentes
(`run.go:91–109`, `server.go:175`, `middleware.go:40`).

```text
Petición exterior → selector HTTP → /mcp
    → middleware MCP (origen, autenticación, telemetría)
    → transporte SDK (límite de cuerpo MCP) → tools/call → autorización
                                                       ↓
Petición sintética → netman.Handler (globales, límite API, estado)
    → netmanRouter → middlewares de ruta → handler de ruta
    → scope → guards → binding y validación → controller
```

Las demás peticiones HTTP siguen la rama `netman.Handler → netmanRouter`.
Cada despacho sintético atraviesa los middlewares globales una vez,
como en el cliente generado. `/mcp` usa su propia política y queda
fuera del mux interior, así que el despacho no puede volver al
transporte. El handler de ruta cierra el scope antes de responder
(`internal/codegen/client.go:50–74`,
`internal/codegen/codegen.go:321–365`,
`internal/codegen/codegen.go:411–455`).

1. Antes del SDK, el hook autentica la petición HTTP y devuelve un
   principal con actor y tenant verificados. Una activación remota
   sin política explícita falla al arrancar. Se admite el bearer que ya
   acepta la aplicación. El transporte sin sesión
   verifica la identidad en cada petición.
2. En `tools/list`, aplicar la política al registro antes de paginar.
   Ligar los cursores al conjunto autorizado y excluir respuestas
   compartidas de caché. La misma regla se aplica a prompts y recursos.
3. En `tools/call`, resolver el nombre contra la selección del
   servicio y reautorizar con la identidad actual y, cuando proceda,
   el objetivo de la operación. Para actor sin permiso, devolver un
   resultado indistinguible de un nombre desconocido. En una compuesta,
   el handler declara su autorización y conserva las comprobaciones de
   negocio de sus operaciones.
4. Formar la petición desde método y ruta del registro, con el contexto
   y plazo de la llamada. Reenviar el valor de `Authorization` que
   devuelve el autenticador, si lo hay. Reservar las cabeceras de seguridad
   de la aplicación en el registro. Declarar todos los campos de path,
   query y cuerpo que puedan seleccionar un tenant y rechazar cualquier
   discrepancia con el principal antes del despacho. Los guards del servicio
   vuelven a comprobar el acceso
   efectivo. Transportar identidad en contexto o por un mecanismo
   autenticado del servicio, con precedencia sobre datos del usuario.

Prever integración HTTP antes del SDK para publicar
`/.well-known/oauth-protected-resource` y generar 401 con
`WWW-Authenticate`, y una interfaz de verificación de credenciales
que reciba el recurso esperado para validar audiencia. La fase OAuth
añade descubrimiento y validación del token según el proveedor de la
aplicación, con pruebas de audiencia incorrecta. Los clientes de la
primera versión deben poder aportar sus credenciales existentes.

### SDK verificado

El diseño fija `github.com/modelcontextprotocol/go-sdk` **v1.9.0**.
Las referencias de este apartado son relativas al módulo del SDK.

- Configurar `mcp.NewServer` con `ServerOptions.Instructions` y
  `NewStreamableHTTPHandler` con `Stateless: true`. El protocolo HTTP
  `2026-07-28` requiere ese modo para las llamadas de operación y
  exige que `MCP-Protocol-Version` coincida con
  `_meta.protocolVersion` en las llamadas. `server/discover` queda
  exento del rechazo por modo con sesión
  (`mcp/server.go:95`, `mcp/server.go:231`, `mcp/streamable.go:288`,
  `mcp/streamable.go:1660–1748`).
- Configurar `MaxRequestBodyBytes: 1 << 20` para aplicar el límite
  de netman. El valor por defecto del SDK es 4 MiB. Activar
  `PropagateRequestCancellation: true` para vincular el contexto de
  la llamada al de la petición HTTP desde `2026-07-28`. En versiones
  anteriores se mantiene el plazo de netman. Instalar protección de
  origen mediante `http.CrossOriginProtection` como middleware y
  conservar la protección automática de `Host` para conexiones a
  loopback (`mcp/streamable.go:190–235`,
  `mcp/streamable.go:275–301`, `mcp/streamable.go:361–384`,
  `mcp/streamable.go:458`).
- `Server.AddTool` admite esquemas explícitos y argumentos JSON crudos.
  El adaptador valida y construye `CallToolResult` con `Content`,
  `StructuredContent` e `IsError`. Netman rechaza duplicados antes
  de registrar, ya que el SDK reemplaza nombres repetidos
  (`mcp/server.go:315–338`, `mcp/protocol.go:336`).
- `Server.AddReceivingMiddleware` y `RequestExtra.Header` dan puntos de
  integración por mensaje. Interceptar el listado antes de que el SDK
  pagine el registro completo. Construir una página de la vista
  autorizada sin mutar el registro compartido. Verificar la propagación
  del contexto HTTP en llamadas concurrentes (`mcp/server.go:2113`,
  `mcp/shared.go:729`, `mcp/server.go:1040`).
- Registrar extensiones con `Server.AddPrompt`, `AddResource` y
  `AddResourceTemplate`. Usar `StdioTransport` en desarrollo,
  `NewInMemoryTransports` para probar el protocolo sin puertos y
  `StreamableClientTransport` para verificar HTTP
  (`mcp/server.go:301`, `mcp/server.go:644`, `mcp/server.go:663`,
  `mcp/transport.go:128`, `mcp/transport.go:183`,
  `mcp/streamable.go:2158`).

Encapsular el SDK en `netman/mcp`. El runtime raíz conserva su grafo
de imports y una aplicación sin MCP no enlaza el SDK. El tramo de
implementación comprobará el efecto en el grafo de módulos y en
`netman init`.

## 5. Resultados, escrituras y operación

### Éxito y errores

Para un éxito con cuerpo, devolver `structuredContent: {"data": …}`,
con el esquema de `Out` aplicado a `data`. Netman usa la envoltura
para dar una forma de objeto uniforme. El
SDK v1.9.0 también admite arrays y escalares directamente en
`StructuredContent` (`mcp/protocol.go:336`). Para 204, devolver
`{"status":204}` con esquema de acuse, sin intentar deserializar un
cuerpo inexistente. Cada ruta declara un solo estado de éxito y
el handler emite ese estado (`internal/analysis/analysis.go:129`,
`internal/codegen/codegen.go:426–429`).
Validar el JSON capturado, incluido el efecto de `MarshalJSON` y de
los middlewares, con el mismo esquema publicado. Un estado, tipo de
contenido o cuerpo inesperado devuelve un error de contrato. Los
resultados de error quedan fuera del esquema de éxito.

`Problem` ya expone estado, tipo, título, detalle y campos inválidos.
Su causa queda en el servidor (`problem.go:13`, `problem.go:40`,
`problem.go:80`, `bind.go:250`). Traducir un Problem a
`isError: true` con un único bloque de texto en `content` que
contiene un objeto JSON con `code`, `message` y, cuando haya una
acción útil, `recovery`. `recovery` puede incluir una sugerencia,
campos inválidos públicos y `retryAfter`. Omitir `structuredContent`
en errores para que los clientes con el `outputSchema` de éxito
reciban un error de herramienta con el detalle de recuperación
(`mcp/protocol.go:336–373`, `mcp/server.go:469` del SDK). Usar el
URI `Type` como código estable si identifica un problema de dominio
publicado. Para `about:blank`, usar códigos estables por estado,
como `http_409` y `http_429`. El hook puede mapear códigos de dominio,
redactar detalles y sugerir corregir datos, revalidar o esperar.
Incluir `Retry-After` si la API lo devuelve y se puede interpretar
como fecha HTTP o segundos. Para fallos opacos, usar un código genérico
y el identificador de solicitud. Reservar los errores JSON-RPC para
problemas del protocolo, incluido el despacho a un nombre no disponible.

### Escrituras

| Método | `readOnlyHint` | `destructiveHint` | `idempotentHint` |
|---|---|---|---|
| GET, HEAD, OPTIONS | true | false | false |
| PUT | false | true | true |
| DELETE | false | true | true |
| POST, PATCH y otros | false | true | false |

Son valores conservadores. Un POST que únicamente crea un pedido puede
sobrescribir `destructiveHint` a `false`. Una compuesta declara los
efectos de su operación completa. La semántica de reintento debe
respaldar el indicio de idempotencia.

Para una escritura sensible, el servicio puede declarar dos compuestas
en `NetmanMCP`. `orders_validate_change` verifica permisos y estado,
prepara una vista previa y registra una referencia a la operación
canónica, ligada a actor, tenant y revisión, con expiración.
`orders_confirm_change` exige la aprobación definida por el servicio,
comprueba la referencia y su vigencia, reautoriza y revalida contra el
estado actual antes de aplicar. Si cambió la revisión, pide una nueva
vista previa. Consumir la confirmación y aplicar el cambio de forma
atómica cuando sea posible. Cuando se admitan reintentos, guardar una
clave y el resultado de idempotencia de forma persistente para devolver
el mismo resultado sin duplicar efectos. Netman ofrece el registro de
herramientas para que el servicio implemente el flujo sin incorporar almacenamiento
ni confirmaciones al runtime.

### Límites y telemetría

Configuración inicial propuesta, aplicada por transporte y adaptador.

| Límite | Valor inicial y comportamiento |
|---|---|
| Cuerpo HTTP MCP | 1 MiB antes de decodificar, incluso sin `Content-Length`. Exceso devuelve 413. Cada llamada a la API conserva su límite de cuerpo |
| Lote JSON-RPC | 0, rechazar el lote entero antes de despachar |
| Tiempo de llamada | 30 s por operación, propagados por contexto al router y a clientes salientes. Cancelar al desconectarse el cliente en HTTP desde `2026-07-28` con la opción del SDK activada |
| Salida | 1 MiB por resultado serializado, incluido contenido duplicado. Acotar el buffer antes de decodificar la respuesta y devolver `output_too_large` sin contenido parcial. Mantener acotadas las páginas de listado |
| Concurrencia | 16 operaciones en vuelo por proceso por defecto, configurable. Ante saturación devolver un error temporal con indicación de espera |

El SDK rechaza los lotes en las versiones modernas
(`mcp/streamable.go:1616`). Netman aplica el límite cero también si
habilita una versión que los admite. Usar `OnRequestSummary` para
observar metadatos redactados de mensajes individuales decodificados,
incluidos rechazos entre decodificación y despacho. El callback es
síncrono y puede ejecutarse concurrentemente. Omite lotes y rechazos
anteriores a ese punto, que se observan en el middleware HTTP
(`mcp/streamable.go:237–252`). Medir las operaciones despachadas
en el middleware receptor y el adaptador. Etiquetar por método MCP,
herramienta registrada y clase de resultado, con una etiqueta fija
para nombres desconocidos. Correlacionar el despacho HTTP con el ID
de solicitud (`middleware.go:122`). Excluir credenciales, actor,
tenant y cargas de negocio.

## 6. Formas B y C

| Forma | Montaje | Ejecución |
|---|---|---|
| A | Directiva de paquete en `cmd/server` | Router en memoria, mismo proceso |
| B | `netman mcp init -remote ./cmd/mcp`, segundo binario en el módulo | Cliente HTTP generado a partir del contrato, API en `cmd/server` |
| C | `netman mcp gateway init mcp-gateway`, módulo propio con `gateway.yaml` | Clientes HTTP hacia los servicios configurados y registro local de compuestas |

B fija una copia local del manifiesto v1. Desde la raíz del módulo,
`netman mcp init -remote ./cmd/mcp` copia `cmd/server/mcp.json` al nuevo
paquete y genera el cliente HTTP. `-manifest` selecciona otro archivo
local. `netman mcp generate -remote [-check] ./cmd/mcp` opera sobre esa copia.
El generado incluye su SHA-256. El arranque usa el contrato compilado y
`-check` verifica las salidas contra las entradas fijadas sin consultar al
servicio. Comparar la copia con el manifiesto publicado puede ser un
control adicional de CI. Las URLs base, el transporte y las credenciales
se configuran por servicio, fuera de los argumentos. En B, la URL base
de la API y la del montaje MCP comparten origen (esquema, host y puerto).
Ambas usan HTTPS salvo en loopback (`localhost`, `127.0.0.0/8` y `::1`).

En C, `netman mcp gateway init <dir>` crea un módulo independiente.
Cada entrada en `gateway.yaml` fija una copia local del manifiesto.
`netman mcp gateway generate [-check]` compila los descriptores y guarda
los SHA-256 de la configuración y de cada manifiesto en la salida.
El comando funciona sin red. `url` fija la base de la API y admite una
referencia completa a una variable de entorno que se resuelve al arrancar.
La política se consulta en `/mcp` bajo esa base por defecto y su path
se puede ajustar en el hook de configuración.

```yaml
services:
  - name: orders
    url: ${ORDERS_URL}
    manifest: ./contracts/orders/mcp.json
    prefix: orders
    include: ["OrdersControllerGet", "OrdersControllerCreate"]
```

El generador de C importa únicamente descriptores de rutas HTTP
exportables, con sus esquemas, anotaciones y bindings. Las funciones
Go, scopes, compuestas, prompts y recursos locales se implementan
en el proceso que los sirve. Si se quiere compartir una compuesta
del servicio, puede ofrecerse como ruta HTTP marcada y protegida.
El gateway puede declarar en `tools.go` su propia compuesta mediante
`AddTool`. El handler usa `mcp.CallGatewayRoute` con el nombre del servicio,
el ID y un plazo por salto. Cada salto usa el mismo despacho con política
vigente, autorización del gateway y delegación. Un fallo de disponibilidad
previo al envío se informa como `route_unavailable` en una compuesta. En
una llamada directa de B o C recibe la misma respuesta que una ruta
denegada. Cuando el transporte pudo haber enviado la petición, se
conserva el tratamiento de los errores de despacho.

La unidad de identidad que cruza el manifiesto, la política vigente y
el gateway es `routeId`, con alcance de servicio. Es inmutable para
una misma operación publicada y no se reasigna tras una baja. El ejemplo
usa el `operationId` inicial por defecto. Al refactorizar Go, se fija
el ID anterior con `//netman:mcp id=OrdersControllerCreate` en el
handler. Un ID explícito admite de 1 a 128 caracteres ASCII entre letras,
dígitos, punto, guion y guion bajo. El generador rechaza IDs repetidos
entre rutas exportadas. En C, los patrones `include` y `exclude`
operan sobre ese ID dentro del servicio, con precedencia de `exclude`.
En C, cada servicio requiere un prefijo único con la gramática
`[a-z0-9_-]+`. El nombre público usa `<prefix>.<nombre vigente>` y
el nombre vigente debe cumplir la gramática de A sin puntos.

Para servicios netman, todo cambio del contrato de una operación exige
volver a fijar el manifiesto. La confirmación compara el hash de método, patrón, bindings,
esquemas de entrada y salida y estado HTTP de éxito. Una diferencia
deja la operación fuera del listado y bloquea el despacho. Por
`routeId`, el servicio aporta el nombre, descripción y anotaciones
efectivos de su registro, incluidas las sobrescrituras aplicadas por
`NetmanMCP`. B y C usan esos metadatos para listar y resolver la llamada.
Un renombre retira el nombre anterior. El prefijo se aplica al nombre
vigente de cada servicio.

En cada listado y cada llamada, la vista efectiva es la intersección
de operaciones del contrato fijado, exposición vigente del servicio y,
en C, filtros del gateway. Cada decisión incluye al actor y tenant y
puede restringir más esa vista. B y C exigen una confirmación vigente
del servicio por ID antes de listar o despachar. Una baja en
`NetmanMCP` retira el ID de esa confirmación. El manifiesto antiguo,
un cursor o una vista en caché no pueden reponerlo. Una política
ausente o inaccesible deja la operación fuera. Entre la confirmación y
el despacho pueden cambiar la exposición o los permisos. B y C envían el
ID confirmado en la cabecera reservada `Netman-Route` al llamar a servicios
netman. El montaje MCP
receptor comprueba que sigue expuesto y el middleware de la API exige
que el router seleccione su patrón. Una baja que ya esté aplicada en
el receptor bloquea el despacho. Los guards son la barrera final para
la autorización al ejecutar.

C también admite servicios sin netman. El operador fija un archivo local
OpenAPI 3.0 o 3.1 y declara el conjunto máximo de operaciones en
`gateway.yaml`, cada una con un `operationId` y un ID estable explícito.
El generador conserva el hash del archivo y rechaza operaciones cuyos
bindings o esquemas no se puedan representar como una ruta de netman.
Lee únicamente archivos regulares dentro del módulo del gateway, con un
límite de 1 MiB. La importación comparte un presupuesto de trabajo entre
todas las operaciones y sus referencias. Cada uso de un nombre de
cabecera de seguridad consume presupuesto según su longitud. Resuelve
componentes locales y rechaza referencias externas, así como alias, anclas
y merges YAML.
Rechaza TRACE y CONNECT. GET y HEAD tienen anotaciones de solo lectura
por defecto. Los demás métodos admitidos tienen anotaciones destructivas
por defecto. El destino se obtiene de `url` y del path, sin usar `servers`.

Para estos servicios, `NetmanMCP` del gateway aporta un hook Go por
servicio. El hook confirma exposición, acceso por actor y tenant y
metadatos públicos vigentes opcionales. En las llamadas recibe una copia
de los argumentos. Si no confirma, la ruta queda fuera del catálogo y el salto devuelve `route_unavailable`. La API usa HTTPS
salvo en loopback y recibe la credencial delegada para ese destino.
El servicio externo no recibe `Netman-Route` ni confirma el contrato
al despachar. Sus guards son la barrera final de autorización. El gateway
traduce los 4xx a `http_<status>` y usa el detalle o título de un Problem
válido tras quitar caracteres de control y recortarlo a 512 bytes sin
partir caracteres UTF-8. Usa el texto HTTP estándar si queda vacío,
falta un Problem válido o el resultado serializado supera el límite de
salida.

### Consulta de política v1

A sirve un POST en el path de su montaje MCP con
`Content-Type: application/vnd.netman.mcp-policy+json`. Pasa por la
misma autenticación HTTP que Streamable HTTP, incluida la verificación
OAuth del recurso, y está sujeto a los límites de entrada, salida,
concurrencia y plazo. El actor y tenant se obtienen de la credencial
verificada.

El JSON de entrada contiene `version: 1`, `routeIds` (IDs del contrato
fijado) y `action` (`list` o `call`). Para `call` incluye `name` y
puede incluir `arguments` con los argumentos MCP. Consultar varios IDs
en el mismo POST permite comprobar colisiones en una sola consulta. La
respuesta 200 usa el mismo tipo de contenido e incluye `version: 1`,
`principal` (con las propiedades `Actor` y `Tenant`) y `routes`, un
objeto por ID con `exposed`, `allowed`, `name`, `description`,
`annotations` y `contractHash`. Este último es el SHA-256 hexadecimal
del JSON compacto según `encoding/json` de Go, con las claves `Method`,
`Pattern`, `Bindings`, `Input`, `Output` y `Status` en ese orden. Los
mapas de bindings y los objetos de los esquemas se ordenan por clave.
El nombre y la descripción se omiten cuando están vacíos.
`allowed` depende de `Authorize`. Para `call` exige además el nombre
actual y que coincidan los selectores de tenant configurados en A.

B y C comprueban el principal devuelto, la versión, el estado HTTP y cada
confirmación. Un ID ausente, una respuesta inválida, un fallo o un plazo
vencido dejan las rutas afectadas fuera. La respuesta usa
`Cache-Control: private, no-store`. B vuelve a consultar para cada
listado, página y llamada. El plazo de política se limita a la mitad del
tiempo restante de la operación. Solo conserva durante 250 ms fallos de
transporte o respuestas 503 por credencial de política. Ninguna
confirmación positiva sobrevive a la petición en curso. C consulta en paralelo
a los servicios para listar. Para una llamada, separa el nombre por el
primer punto, resuelve solo en el servicio dueño del prefijo y le envía
los argumentos con el nombre vigente para confirmar el despacho. Cada servicio tiene su propio plazo y
registro de fallos. Las rutas de los demás siguen disponibles.

### Delegación

B resuelve por separado las credenciales del montaje de política y de
la API. La aplicación configura `RemoteConfig.AcceptAudience` para
verificar que la credencial entrante corresponde al destino y al
principal, o `RemoteConfig.Delegate` para obtener un valor de
`Authorization` destinado a ese receptor. El adaptador recibe el
actor, el tenant, el destino y el valor entrante, y puede aplicar
intercambio de tokens con su proveedor. Si no obtiene una credencial,
la consulta o el despacho se deniegan. Un bearer OAuth recibido en B
exige una credencial distinta para la API aunque el verificador de
audiencia acepte varios recursos. El cliente HTTP no sigue redirecciones
ni usa un almacén de cookies. En C, cada servicio configura sus propios
adaptadores y el destino incluye `Service`, además de `Kind` y `URL`.
El bearer OAuth del gateway requiere una credencial delegada distinta
tanto para la política como para la API.

El servicio de política verifica la identidad de su propio receptor y B
comprueba que coincida con el actor y tenant entrantes. La API verifica
audiencia, actor y tenant con sus guards y aplica el alcance efectivo al
recurso. El manifiesto transporta el contrato. Las decisiones de
identidad y autorización pertenecen al entorno de ejecución.

## 7. Catálogo y MCP de desarrollo

### Catálogo

`netman catalog ./...` analiza la aplicación con los overlays de
tagman y Newman. Escribe `catalog.jsonl` en la raíz del módulo con
una pieza por línea. `-md` escribe las mismas piezas en `catalog.md`.
`-out file` sobrescribe ese destino y resuelve una ruta relativa desde
el directorio actual. `-check` compara el contenido exacto, sin escribir,
y falla si falta el archivo o tiene deriva. El patrón por defecto es
`./...`. `-tags` sigue las reglas de `generate`.

Cada pieza lleva su clase, su comentario de Go en `doc` y la ubicación
`archivo:línea` relativa a la raíz real del módulo, con separadores `/`.
Los IDs de símbolos tienen la forma
`<paquete relativo al módulo>.<Símbolo>`, por ejemplo
`internal/hello/usecase.GreetUseCase`. En el paquete raíz, el punto
se escribe una sola vez, como en `.Símbolo`. Renombrar el módulo
conserva los IDs. Los IDs de ruta son `route:<routeId>`. El valor proviene
de `//netman:mcp id=` cuando se declara y del `operationId` de OpenAPI en
los demás casos. Cualquier ID duplicado hace fallar el comando con ambas ubicaciones.
La ruta tiene `method` y `pattern` y conserva `mcpName` cuando la selección
es estática. El nombre publicado tras un renombre en ejecución se consulta
en el listado autorizado.

El catálogo incluye declaraciones de los paquetes del módulo
seleccionados por los patrones, con `feature` según la clasificación de
[`layers.go`](../internal/analysis/layers.go). Las rutas y sus controllers se
identifican con el análisis de netman. Las convenciones de las capas
identifican casos de uso (`usecase`), interfaces de repositorio
(`repository`), implementaciones (`repositoryImplementation`) y fuentes
(`datasource`). En `domain`, los structs se catalogan como `entity`,
incluidos los objetos de valor con esa forma. Los tipos concretos y los
valores de paquete que implementan `error` son `domainError`.
También se indexan tipos, funciones, variables y constantes con sus
clases de Go. Un módulo sin capas conserva sus rutas y símbolos con
ubicaciones y omite `feature`. Se excluyen los archivos cuyo destino
real queda fuera del módulo y las piezas de otros módulos de `go.work`.
La raíz real y un enlace a ella producen el mismo catálogo. La CLI
acepta destinos explícitos externos y directorios de destino enlazados
con `-out`.

Los errores de carga o tipado de los paquetes seleccionados o sus
dependencias abortan antes de escribir. La carga omite los archivos
`_test.go` y la verificación final de los archivos que generaría netman.
Los generados se usan durante el análisis. Un archivo marcado según Go
solo aporta al catálogo las rutas y sus controllers. El sufijo
`_gen.go` por sí solo conserva las piezas del archivo. Una relación exige
que ambas piezas estén en el catálogo.

`uses` guarda una relación por par `(id, evidence)`. Cuando hay varias
ubicaciones, `at` conserva la primera por archivo y número de línea.
`usedBy` invierte cada relación con la misma evidencia y posición.

| Evidencia | Origen |
|---|---|
| `handler`, `guard`, `middleware` | Registro estático de la ruta |
| `call`, `interfaceCall` | Llamada reconocida por Go en el cuerpo. Una llamada por interfaz apunta al puerto o interfaz declarada |
| `reference` | Referencia a un símbolo de paquete reconocida por Go |
| `injection`, `injectionProvider`, `binding`, `collection` | Aristas del grafo de Newman, incluidas las de los puertos a sus implementaciones y las fuentes que estas reciben |
| `provider`, `controllerInjection` | Enlaces a la declaración o variante de inyección cuando Newman distingue proveedores de un tipo |

Las dependencias inyectadas pertenecen al controller completo. Los usos
de una ruta proceden de su handler y configuración. Las llamadas se
registran en el lugar donde aparecen en el código. El análisis deja fuera
las llamadas indirectas por valores de función y el contenido de
literales de función, y no propaga llamadas transitivamente a la ruta.
Un proveedor de un tipo local usa el ID del tipo, incluso cuando el tipo
se representa mediante una pieza sintética. Las variantes con nombre
añaden `#<nombre>`. Cuando el valor y el puntero comparten nombre
o ambos carecen de él, se distinguen con `#type:<tipo>`. Las colecciones y otros
tipos compuestos sin símbolo propio usan `module:<tipo>`, con los
calificadores locales relativos al módulo y los externos con el prefijo
`ext:`, como `ext:example.org/lib.T`. El carácter `:` no se admite en
rutas de importación Go. La ubicación de una colección
es la primera de sus consumidores.

La salida y las relaciones se ordenan y prescinden de fechas y rutas
absolutas en sus metadatos. Los mismos archivos y la misma selección
de paquetes producen el mismo contenido en otro checkout. Un equipo que
versiona el catálogo puede usar `netman catalog -check ./...` en CI.
Quien lo consume para un índice puede regenerarlo en CI. El consumidor
elige el modelo de embeddings, el índice y la retención.

La construcción y la lectura JSONL del catálogo quedan en paquetes
internos para la CLI y el futuro MCP de desarrollo.

### MCP de desarrollo

`netman mcp dev [-C dir]` sirve estas herramientas por stdio con el SDK
MCP. Resuelve el directorio hasta la raíz de su módulo. La salida estándar
transporta el protocolo y stderr recibe los diagnósticos de arranque y
los mensajes del generador. La carga usa las dependencias disponibles
localmente, con `go.work` desactivado.

| Herramienta | Operación |
|---|---|
| `find` | Buscar texto en el catálogo con orden determinista y máximo de resultados |
| `feature` | Listar rutas y piezas relacionadas de una feature |
| `route` | Consultar una ruta con datos de `-inspect` y relaciones |
| `new` | Mostrar la planificación de `netman new -dry-run`; aplicar solo mediante una solicitud explícita de escritura |
| `check` | Ejecutar la comprobación del generador y entregar diagnósticos y deriva |
| `explain` | Consultar un código NT y la forma de corregirlo |

El servidor carga el catálogo interno al arrancar y lo recalcula cuando
cambian los archivos Go del módulo o la configuración que afecta al análisis.
Compara los metadatos y comprueba el contenido de los archivos recientes
para cubrir la resolución de las marcas de tiempo. Después de un fallo
conserva el diagnóstico hasta detectar otro cambio. Las relaciones
`uses` y `usedBy` conservan la evidencia y ubicación del catálogo.
`route` combina esa pieza con los datos de `-inspect`. `check` conserva el
resultado de `-check` con diagnósticos y archivos en deriva. `explain`
comparte el registro NT con la CLI y funciona aunque el análisis falle.

`new` reutiliza el plan de la CLI. Aplicar exige una `revision` ligada
a los argumentos y los archivos del módulo, autenticada con una clave
aleatoria del proceso del servidor. El servidor revalida la
revisión antes de escribir y comprueba los cambios concurrentes antes de
aplicar los generados. Las escrituras usan una raíz de archivos abierta
sobre el módulo. En caso de fallo, el servidor revierte sus cambios
intactos y devuelve el estado de las rutas pendientes. Go puede leer
dependencias externas al módulo sin incluirlas en la revisión.

La búsqueda devuelve hasta 100 piezas por llamada. `find` y `feature`
paginan las piezas y sus relaciones con `cursor`. Cada cursor identifica
la versión del catálogo y la pieza por su ID. Si cambia el catálogo,
el cliente empieza de nuevo. El presupuesto de 128 KiB incluye el
resultado estructurado y su representación en texto.

## 8. Plan de implementación y publicaciones

Cada tramo tiene su revisión independiente. Actualizar README,
plantilla de agentes, guía y changelog al publicar los contratos que
usen las aplicaciones. El retiro de `serve()` y el cambio de
severidad acordado siguen en v0.7.0 según
[Diseño de estructura](diseno-estructura.md#7-plan-de-implementación-y-publicaciones).

| Tramo | Versión propuesta | Hecho cuando y pruebas exigidas |
|---|---|---|
| 1. Comentarios y esquemas | v0.7.0 | OpenAPI mejora por sí solo. Goldens de handler, controller, campos, tipos importados del mismo módulo y ausencia de descripción en tipos de otros módulos o sin comentario. Probar campos embebidos y nombres JSON. Mantener el retiro de `serve()` como cambio independiente dentro de la versión |
| 2. MCP embebido | v0.8.0 | Opt-in, manifiesto, extensión, ejemplos y guía. Con cliente del SDK, dos actores ven conjuntos distintos y paginación coherente. Probar llamada directa a herramienta oculta, revocación entre listado y llamada, acceso a otro tenant y denegación de recursos, prompts y compuestas. Las denegaciones no llegan al caso de uso. Verificar reenvío de `Authorization`, guards, middlewares, Problem y `Retry-After`, límites y esquemas con 204, arrays y JSON incompatible. Probar un error con datos de recuperación usando un cliente que conozca el esquema de éxito. Comprobar límite HTTP, origen, versión, cancelación y separación de los dos recorridos. Probar argumentos ausentes y ceros explícitos, diagnóstico de cookies, regeneración, retirada de generados, rechazo de JSON ajeno, `-check`, aplicación sin MCP y preservación de la extensión |
| 3. OAuth, B y C | v0.9.0 | Primero puntos OAuth operativos en HTTP y rechazo de audiencia incorrecta. Luego cliente de red, binario y gateway con contratos fijados. Probar 401 y metadata, delegación y dos tenants, revocación y renombre con manifiesto antiguo, prefijos, filtros y una prueba de integración en loopback. La importación OpenAPI con opt-in y política vigente se incorpora en v0.10.0 |
| 4. Catálogo | v0.10.0 | JSONL y Markdown deterministas, capas y relaciones comprobadas, `-check` de deriva. Fixtures con varias features, bindings hasta la fuente y proyectos sin capas. Verificar inversas, deriva, renombre del módulo, enlaces simbólicos, `go.work`, colisiones de IDs, filtrado de tests y generados, `examples/orders` y una app de `init` + `new` |
| 5. MCP de desarrollo | v0.11.0 | Cliente del SDK contra el binario por stdio. Comprueba las seis herramientas, el orden y límite de `find`, los tres selectores de `route`, la deriva, el módulo con errores, el plan sin escrituras, la aplicación explícita, las colisiones, los cambios concurrentes y el confinamiento |
| 6. Structs MCP | v0.12.0 | Operaciones declaradas sin ruta HTTP en A y B (implementadas), scaffolding y catálogo. Cumplir las pruebas de §11, incluida la exclusión en C |
| 7. MCP propio | v0.13.0 | Dos binarios del mismo módulo desde `netman init`. MCP propio por defecto, B con `-remote`, despacho en memoria y `netman mcp inspect` como catálogo v1. Cumplir las pruebas de §12 |


## 9. Cambios respecto de la propuesta

Se conservan los comentarios de Go, las tres formas, los tres filtros,
el catálogo JSONL y Markdown con los vínculos MCP y `usedBy`, las seis
herramientas de desarrollo y los cinco tramos.

- Agrupar argumentos por fuente evita colisiones y conserva el binding.
  Envolver el éxito da una forma estable al resultado de la herramienta,
  incluidos arrays, escalares y el acuse de 204.
- Fijar los manifiestos permite comprobar la deriva local con `-check`
  de forma reproducible. La comprobación de actualidad publicada es
  opcional en CI.
- Mover la comprobación del catálogo a `netman catalog -check` permite
  versionarlo con independencia de los generados de la API.
- Completar OAuth antes de B y C permite probar audiencia y delegación
  de identidad antes de publicar los saltos HTTP entre servicios.

## 10. Por decidir

1. **Gramática de nombres.** Fijar la transformación exacta de
   `operationId` y probarla antes de publicar el manifiesto v1.
   Recomiendo la convención `OrdersControllerCreate` → `orders_create`
   y un diagnóstico para cualquier colisión.
2. **Proyección y consulta de política en B y C.** Resuelto en §6
   con IDs estables, manifiesto v1 fijado y POST autenticado que
   confirma exposición, metadatos y decisión por actor y tenant. C
   reutilizará el protocolo e integrará la política equivalente para
   importaciones OpenAPI.
3. **OAuth y delegación.** Resuelto para A y B en §4 y §6. Los tokens
   OAuth se verifican para el recurso MCP y la aplicación suministra la
   delegación por destino. La API recibe una credencial propia y vuelve
   a verificar los permisos.
4. **Límites iniciales.** Recomiendo medir los valores propuestos con
   resultados grandes y llamadas concurrentes antes de declararlos
   valores públicos por defecto.
5. **Relaciones y escritura desde desarrollo.** Resuelto en §7. El MCP
   conserva las relaciones comprobables y su evidencia. `new` comienza
   en simulación y exige `apply: true` para escribir. La búsqueda textual
   usa el catálogo en memoria.
6. **Structs MCP en C.** Queda pendiente diseñar su exposición al
   gateway y una política remota para operaciones sin ruta HTTP.
7. **Retiro de B y C.** Evaluar su retiro cuando exista la herramienta
   externa que componga los MCP propios y se conozca la migración para
   sus usuarios. B conserva su contrato HTTP y pasa a requerir `-remote`. C conserva su interfaz.

## 11. Structs MCP

### Declaraciones

Un struct exportado con sufijo `MCP` en `internal/<feature>/api`
agrupa operaciones exclusivas de MCP. Newman lo construye e inyecta sus
campos como en un controller, en la pasada de overlays de
[`internal/pipeline/load.go`](../internal/pipeline/load.go). El análisis descubre métodos
exportados con receptor puntero en los paquetes de producción,
con los patrones, tags y overlays de las rutas. Cada método lleva
una sola directiva de operación. El modelo conserva las operaciones
aparte de `analysis.Route`. El router, el cliente de pruebas y OpenAPI
se generan a partir de las rutas.

```go
type OrdersMCP struct {
	review *usecase.ReviewOrderUseCase
}

// Review checks stock and previews an order.
//
//netman:tool readonly=true destructive=false
func (m *OrdersMCP) Review(ctx context.Context, in ReviewIn) (ReviewOut, error) {
	return m.review.Execute(ctx, in)
}
```

| Directiva | Firma | Nombre y contrato |
|---|---|---|
| `//netman:tool [name] [opciones]` | `func(ctx context.Context, in In) (Out, error)` | `OrdersMCP.Review` → `orders_review`, con la conversión de §3 tras quitar el sufijo `MCP`. El primer argumento sin `=` que no es una opción fija el nombre. |
| `//netman:resource <uri> [mime=tipo/subtipo]` | `func(ctx context.Context) (Out, error)` para URI literal. `func(ctx context.Context, in In) (Out, error)` para plantilla | La URI o plantilla identifica la operación. El nombre del descriptor se deriva como en tool. |
| `//netman:prompt [name]` | `func(ctx context.Context, in In) (string, error)` | El nombre sigue la regla de tool. El resultado es un mensaje de rol `user` con contenido de texto en `GetPromptResult.Messages`. |

Los nombres explícitos usan la gramática de herramientas de A. Las
opciones de tool son `readonly`, `destructive`, `idempotent` y
`openworld`, con valores `true` o `false`. Una opción sin valor equivale a
`=true`, como en `//netman:tool readonly`. Los valores iniciales son
`false`, `true`, `false` y `true`, respectivamente. La autorización
se decide con independencia de las anotaciones.

El comentario del método describe la operación. Para tool, `In` es
un struct nombrado accesible desde el código generado. Los argumentos
forman un objeto JSON plano. Se reutilizan la selección de propiedades,
los esquemas, comentarios y referencias locales de §§2–3, y la
validación de tagman tras decodificar. `Out` debe tener un esquema
JSON representable por el generador. Se rechazan claves desconocidas
y se distingue ausencia de cero explícito. El esquema de salida aplica
a `{"data": Out}` y se comprueba sobre el JSON serializado. Se pueden
reutilizar los DTO de cuerpo JSON de rutas. Un tag de binding HTTP en
un campo de entrada produce un diagnóstico.

Cada recurso tiene una URI absoluta con esquema y autoridad fijos,
sin credenciales ni fragmento. Las plantillas admiten una variable
`{nombre}` por segmento completo del path, sin repetirla. `In` declara
exactamente un campo exportado de tipo `string` por variable, con el
mismo nombre JSON, sin campos embebidos ni variables en la query. Separar los segmentos antes de decodificar y
decodificar una sola vez. Rechazar escapes inválidos, segmentos vacíos,
puntos de navegación y barras decodificadas. Resolver la URI antes de
autorizar y volver a codificar sus segmentos para obtener la URI canónica.
El esquema y el host se comparan en minúsculas y se devuelven así en la
URI canónica. Las grafías equivalentes de un segmento dan el mismo
`Operation.Target`.
El receptor recibe los valores decodificados de esa resolución y tagman
valida el DTO. La URI identifica el recurso y jamás se usa como destino
de red o ruta de archivo. La lectura devuelve un contenido con la URI
canónica y su MIME.
Por defecto serializa `Out` como JSON y entrega `text` con
`application/json`. Con `mime=text/…` exige `string` UTF-8 y entrega
`text`. Con otro MIME explícito exige `[]byte` y entrega `blob`
base64. Fijar `mime=application/json` conserva la serialización JSON.

Para prompt, `In` es un struct nombrado de campos exportados
`string` (obligatorio) o `*string` (opcional). Usar sus nombres JSON
y comentarios en `PromptArgument`. Rechazar campos embebidos, nombres
repetidos, claves desconocidas y obligatorios ausentes. El puntero
distingue ausencia de cadena vacía. Validar con tagman. En tool y prompt
un struct vacío representa cero argumentos. El hook admite prompts con
varios mensajes y otros casos avanzados.

### Registro, política y scope

En A, los métodos declarados requieren `//netman:mcp <path>` en el
paquete de salida. Sus directivas ya los seleccionan para el registro.
Instalar el registro generado antes de ejecutar `NetmanMCP`, que
configura autenticación, política e instrucciones y conserva
`AddTool`, `AddResource`, `AddResourceTemplate` y `AddPrompt`.
Los editores de rutas siguen actuando sobre rutas. El hook puede
restringir las operaciones declaradas por entorno vía `Authorize`.
El ejemplo de §3 usa registro manual. Al migrar esa herramienta a
una directiva se retira su llamada a `AddTool`.

| Operación | `Operation.Kind` | `Operation.ID` | `Operation.Name` | `Operation.Target` |
|---|---|---|---|---|
| Tool | `tool` | Nombre declarado o derivado | Nombre público | Vacío |
| Recurso literal | `resource` | URI literal | Nombre del descriptor | URI canónica |
| Plantilla | `resource_template` | Plantilla | Nombre del descriptor | URI canónica al leer, vacío al listar |
| Prompt | `prompt` | Nombre declarado o derivado | Nombre público | Vacío |

`Service` queda vacío. `Action` vale `list` o `call`.
`Arguments` lleva el objeto recibido al ejecutar un tool o prompt.
Para lecturas, la política usa `Target`. Exigir autenticación y
`Config.Authorize` al arrancar. Filtrar los cuatro listados antes
de paginar y reautorizar cada llamada con la identidad actual. Una
denegación se presenta como operación desconocida. La política
comprueba el acceso al objeto y su tenant según los argumentos o URI.
El método obtiene el actor y tenant verificados con
`mcp.PrincipalFromContext(ctx)` y mantiene sus controles de negocio.

Tras autorizar y validar, abrir un scope de Newman por llamada. A
usa su grafo de aplicación con `newmanBeginScope(ctx, nil)`. El
análisis rechaza dependencias directas y transitivas de la petición
HTTP de `NewmanScope`, incluidas colecciones y providers diferidos.
Los lifetimes de Newman se conservan, con singletons por proceso y
módulos scoped por llamada. El adaptador resuelve el receptor e invoca
el método directamente, fuera del router, guards y middlewares HTTP.
Los listados y rechazos prescinden del scope. Llamar a `End` una
vez con el resultado de resolución, ejecución y codificación, también
al cancelar. Copiar los bytes de un blob validado antes de llamar a `End`.
Entregar el éxito validado solo si el cierre termina bien.

Aplicar límites de §5 de plazo, cancelación, concurrencia y tamaño
serializado, incluido base64 y contenido duplicado. En tool,
`*netman.Problem` usa la traducción y redacción de §5 con `isError`
y sin `structuredContent`. Los errores de ejecución de recursos y
prompts devuelven JSON-RPC `-32000` con código y mensaje públicos
redactados. Los argumentos inválidos se traducen según §5. Los tools
devuelven `isError: true` y los recursos y prompts devuelven `-32602`
con el mismo objeto público en `error.data`. El objeto incluye `code`,
`message` y `recovery.fields` cuando hay campos que corregir. Las
reglas de tagman producen `http_422` con el puntero, la regla y sus
parámetros. El JSON inválido, las claves desconocidas y los tipos
incorrectos producen `http_400` con el puntero correspondiente, incluido
`#` para el objeto completo. Un mensaje JSON-RPC que no se puede
leer se rechaza en el transporte. Los fallos
opacos se registran en servidor y devuelven un error genérico.
Los errores de tamaño descartan el resultado entero.

El tool y la respuesta HTTP 422 usan el mismo `netman.Invalid` para
el mismo campo. El texto de un validador propio es público tanto en
HTTP como en MCP. Escribe mensajes sin el valor recibido ni datos
internos. En MCP, `MapProblem` puede redactar el texto antes de enviarlo.

Comprobar colisiones entre tools, incluidas rutas MCP, entre prompts,
y entre URIs, incluidos solapamientos de plantillas y literales.
Repetir la comprobación sobre el registro final al arrancar, incluidos
renombres y altas del hook. En B, los nombres base de las rutas fijadas también se reservan.
Una colisión impide registrar en el SDK.
Si el solapamiento con una plantilla avanzada del hook no se puede
decidir al arrancar, rechazar lecturas con varias coincidencias
cuando intervenga una declaración de struct. En B, un renombre
confirmado por la política vigente que colisione con un tool local
retira ambos candidatos de listado y despacho para ese actor y tenant.
B guarda en memoria las colisiones de la última consulta exitosa de
política para un listado o una llamada a una ruta. El cliente remoto
no tiene un plazo de expiración para respuestas de política. Las
colisiones confirmadas duran hasta la siguiente respuesta exitosa o
hasta reiniciar B. Una llamada local aplica primero `Authorize` y
revisa esa información en memoria, sin adquirir credenciales ni
consultar la política de A.

### Binario aparte y manifiesto

`mcp.json` y `mcp.pinned.json` conservan el contrato v1 de rutas HTTP.
El código Go aporta los structs por separado. Sus operaciones quedan
fuera del manifiesto y de la consulta por `routeId`. Un servidor con
solo structs y montaje puede producir un manifiesto con `routes: []`.
C importa las rutas HTTP de §6 y excluye los structs sin diagnóstico.

`netman mcp init -remote -local [-manifest file] ./cmd/mcp` habilita el
registro local en el mismo módulo y fija las rutas como en §6.
Persiste el modo en la directiva `netman mcp generate -remote -local .`.
Para activar un B existente se añade la opción a su directiva y se
regenera. Sin la opción se conserva el flujo de §6. La generación
local descubre las operaciones en `internal/*/api` del módulo con
los tags efectivos. Conserva `mcp_client_gen.go` para las rutas y
emite `mcp_local_gen.go` para el registro y los adaptadores locales.

B corre tagman y Newman con las reglas de constructores y bindings
del módulo. Usa overlays con entrada Newman propia y
`NewmanScope(ctx context.Context)` en el paquete de B. Las raíces
son los receptores MCP y los módulos de arranque del `NetmanMCP`
local, que puede recibir dependencias singleton. Resolver su cierre
transitivo en paquetes importables del módulo. Seleccionar entrada,
scope y archivos de grafo por destino. En B, emitir
`mcp_scope_gen.go` y `newman_gen.go` en su paquete de salida. Ambos
generadores reconocen el destino propietario de cada grafo antes de
limpiar archivos obsoletos. Compartir constructores de structs y
validadores reproducibles para las mismas fuentes y tags. Si Newman
requiere una API de selección de entrada o raíces, publicarla antes
de integrar el cambio en netman.

Los repositorios usan constructores en la capa `data` y configuración
del proceso B, suministrada por providers importables, por ejemplo en
`internal/platform`. Una dependencia exclusiva de `cmd/server`,
sin binding en B o ligada a una petición HTTP bloquea la generación
con la cadena que lleva a ella. Un fallo de configuración impide
arrancar y los singletons de B se cierran al apagar. Cada llamada
local abre el scope de B. Para `routes: []` se admite arrancar sin
`RemoteConfig`.

El hook de B exige autenticación y `Authorize` local. El template
falla al arrancar hasta configurarlas y la política inicial deniega
por defecto. B decide cada operación del struct localmente, sin delegar credenciales a la API. Las
rutas fijadas conservan además la consulta de política vigente, la
delegación y el cliente HTTP de §6. Una API inaccesible retira sus
rutas de la vista de B y permite ejecutar las operaciones locales
autorizadas dentro de su plazo.

### Generación y desarrollo

`-inspect` añade `mcpOperations` con clase, ID, nombre base, paquete,
receptor, método, ubicación, comentario y contrato por clase
(esquemas, anotaciones, argumentos o URI y MIME). Muestra la
selección estática. `-check` de A detecta deriva del registro y
valida directivas y grafo. `netman mcp generate -remote -local -check` compara
adaptadores y grafo de B contra fuentes, tags, configuración de
Newman y copia fijada. Verificar con overlays antes de escribir.
B genera con dependencias disponibles localmente, sin consultar al
servicio ni actualizar la copia fijada. Rechazar destinos ajenos y
conservar los Go propios del paquete de salida con su cabecera y
cláusula de paquete cuando queden vacíos.

`netman new mcp <feature> <Name>` acepta PascalCase sin sufijo.
Con `orders Orders` crea `internal/orders/api/orders_mcp.go` con
`OrdersMCP` vacío. `netman init` incluye en el `newman.yaml` raíz la regla
`structs: "*MCP"`, con `packages: "<módulo>/internal/*/api"` y
`lifetime: auto`. `new mcp` añade esa regla si el receptor aún no está
cubierto y conserva las reglas existentes. NT513 señala receptores sin
una regla de Newman.
Reutiliza la previsualización, las colisiones y la aplicación
transaccional de `new`. El MCP de desarrollo admite `kind: "mcp"`
en `new` con la misma revisión y solicitud explícita de §7.

El catálogo agrega `mcpStruct`, `mcpTool`, `mcpResource`,
`mcpResourceTemplate` y `mcpPrompt`. El struct conserva el ID de
símbolo. El método usa `<paquete relativo>.<Struct>.<Método>`. Cada
operación enlaza al receptor con evidencia `receiver` y registra las
llamadas y referencias de su cuerpo. El receptor enlaza al grafo de
Newman con las evidencias de inyección de §7. Invertir las aristas en
`usedBy`. `find` busca también por nombre base, URI, comentario e ID.
`feature` incluye las piezas y mantiene la paginación. `route`
consulta rutas HTTP.

### Diagnósticos y pruebas del tramo 6

| Código | Texto del diagnóstico | Posición |
|---|---|---|
| NT508 | `declare this mcp operation on an exported pointer method of an exported MCP struct in internal/<feature>/api` | Directiva |
| NT509 | `invalid mcp operation signature or dto for this directive` | Firma, tipo o campo |
| NT510 | `invalid or overlapping mcp resource uri or template` | URI, con la otra ubicación si colisiona |
| NT511 | `mcp struct operations require //netman:mcp <path> in the server output package` | Primera operación sin montaje |
| NT512 | `mcp operation dependency is unavailable in this process or requires an http request` | Campo o parámetro, con cadena de dependencias |
| NT513 | `mcp receiver needs a struct module rule in newman.yaml` | Receptor |

Son errores. NT501 cubre sintaxis, opciones desconocidas o repetidas
e incompatibilidad con directivas HTTP. NT503 cubre nombres inválidos
o repetidos de tool o prompt. NT507 cubre destinos ajenos. Cada código
nuevo lleva fixture, registro y fila del README. Los conflictos que
dependen del hook se informan como errores de configuración al arrancar.

- Goldens de esquemas, comentarios, anotaciones, URI y argumentos.
  Fixtures de diagnósticos y comprobación de que añadir structs deja
  iguales el router, cliente HTTP y OpenAPI.
- Con cliente SDK en A, comprobar los cuatro listados y clases de
  operación con dos actores y tenants. Probar paginación, acceso
  directo, revocación, identidad en contexto, argumentos ausentes y
  ceros, validación de tagman con detalles por campo, claves desconocidas,
  errores de tool y `error.data` en recursos y prompts, escape de URI, JSON, texto, blob y
  resultado de prompt. Cubrir Problem, errores opacos, límites,
  cancelación, scopes concurrentes y cierre ante fallo. Verificar
  que una denegación o un listado prescinden de construir el receptor.
- Compilar A y B en ambos órdenes de generación. Probar B con
  repositorio y configuración propios, dependencias inaccesibles,
  autorización local obligatoria y ejecución sin API. Probar B
  mixto en loopback con política vigente y delegación de rutas,
  pérdida de la API y conflictos por renombre. Comprobar colisiones
  de registros del hook, compatibilidad del manifiesto v1 y
  exclusión de structs en C.
- Verificar determinismo, `-inspect`, deriva y ausencia de escrituras
  con ambos `-check`, retiro de registros, destinos ajenos y
  regresión de apps sin MCP. Probar catálogo con aristas inversas y
  `find`, `feature` y `new` por stdio. Cubrir plan y aplicación
  de `new mcp`, colisiones, revisión vencida y reversión ante fallo.

## 12. MCP propio por API

Las referencias al código de este tramo corresponden a v0.12.0.
Un módulo produce `cmd/server` para la API y `cmd/mcp` para su MCP.
Cada proceso arranca y cierra su propio grafo. El MCP compila la app
y despacha por el router en memoria como en §4, incluso con la API
apagada.

### Declaración

`netman mcp init ./cmd/mcp`, desde la raíz del módulo,
crea `main.go` con `func main() { netman.RunMCP() }`, la directiva
`//go:generate go run github.com/gucodero/netman/cmd/netman mcp generate .`
y `mcp.go` con el montaje de paquete `//netman:mcp /mcp` y el hook
`func NetmanMCP(c *mcp.Config) error`. El hook admite parámetros
singleton como en A. El template instala una autorización que
deniega todo y devuelve un error de configuración hasta que se
configure la autenticación. Antes de abrir el listener se exigen
`Authenticate` y `Authorize`, incluso si se configura OAuth. Con
OAuth se conserva la comprobación de identidad de A.

`netman init` genera ambos comandos y marca `HelloController` con
`//netman:mcp`. `netman dev` sigue sirviendo la API.

El montaje y los hooks pertenecen a cada destino. `cmd/server`
puede conservar su MCP embebido o servir solo la API. La presencia
del destino propio válido habilita las declaraciones de structs
sin obligar a montar A. Ajustar la comprobación de NT511
(`internal/analysis/mcp_struct.go:394`) para exigir un destino
MCP válido en ese caso. El router y OpenAPI del servidor siguen
describiendo la API.

`-local` y `-manifest` requieren `-remote`. Un B existente sin
`-remote` en la directiva recibe un error que indica cómo migrar,
antes de escribir cualquier archivo. Rechazar un directorio ocupado sin
sobrescribirlo. B conserva sus rutas fijadas por HTTP y `-local`
sigue añadiendo structs locales. Así regenerar un B existente
conserva su frontera de ejecución, configuración y permisos
(`cmd/netman/mcp.go:60`, `internal/mcpbin/local.go.tmpl:16`,
`internal/codegen/mcp.go:102`). C conserva §6.

### Generación y archivos

El selector actual busca una única entrada `netman.Run()`
(`internal/entry/entry.go:44`, `internal/entry/entry.go:83`);
NT004 rechaza `NewmanApplication` (`internal/analysis/analysis.go:402`).
Conservar esa selección para la API. `mcp generate`
selecciona explícitamente el paquete indicado, verifica la llamada
a `RunMCP` e identifica el único servidor del módulo por `Run`.
Resolver los patrones desde la raíz del módulo. Las directivas
del scaffold cubren el módulo completo y ambos comandos usan los
mismos tags efectivos de Go. La selección estática de rutas,
directivas y prefijos la hace el análisis común de la API. Reanalizar las
fuentes para el destino MCP con su propio grafo y hooks. Ningún
destino declara `NewmanApplication` ni `NewmanScope` a mano.

1. Cargar fuentes y stubs antes de compilar. En el destino MCP,
   poner un stub de router/registro y el scope de A con
   `NewmanScope(ctx context.Context, r *http.Request)`
   (`internal/codegen/scope.go:19`). Correr tagman con el mismo
   input compartido, ocultando los grafos anteriores y dejando
   pendientes los nombres declarados por Newman. Reutilizar el
   orden y overlays de `internal/pipeline/load.go:103`.
2. Pasar a Newman v0.10.0 `TargetPackage` con el import path de
   `cmd/mcp` y `Roots` explícito, incluso si queda vacío. Las raíces
   son los módulos del router completo (controllers, guards y
   middlewares globales y de ruta), receptores `*MCP` y dependencias
   de arranque de `NetmanConfig` y `NetmanMCP`. Obtener las claves
   tipadas y posiciones en la pasada de declaraciones y resolver
   el cierre con las reglas y bindings de `newman.yaml`. B local
   ya selecciona paquete y raíces para un subconjunto del mismo
   problema (`internal/pipeline/mcp_local.go:60`,
   `internal/pipeline/mcp_local.go:90`). Validar que los receptores
   MCP y sus dependencias, por su rama del grafo, funcionen con el
   scope sin petición HTTP. Las rutas sí reciben la petición sintética.
3. Emitir en `cmd/mcp` `netman_gen.go` con registro, configuración,
   router y handlers, `netman_scope_gen.go`, `newman_gen.go` y
   `netman_mcp_gen.go` con registro de rutas y adaptadores de structs.
   Reusar las plantillas de router y composición en
   `internal/codegen/codegen.go:246` y
   `internal/codegen/mcp.go:25`. Emitir el router completo, sin
   endpoint OpenAPI en este destino ni cliente HTTP fijado.
   Verificar el destino con los overlays completos antes de escribir.

`go generate ./...` ejecuta la directiva actual de
`cmd/server` (`internal/project/template/cmd/server/main.go.tmpl:3`)
y la del MCP, en cualquier orden, incluso en un checkout sin
generados. Cada corrida reconoce el otro main como destino hermano:
lo excluye de selección, análisis de hooks y limpieza, y deja que
su propia directiva lo verifique. Los constructores y validadores
compartidos se generan a partir del mismo conjunto de fuentes y
tags, independientemente de las raíces del grafo destino. Rechazar
salidas compartidas con contenido divergente.

Identificar los generados privados por paquete propietario, clase
de destino y cabecera, además del nombre reservado. Un grafo ajeno
al destino se puede ocultar en un overlay pero nunca se retira del
disco durante esa corrida. La detección de grafos de salidas
anteriores debe respetar esa propiedad
(`internal/pipeline/load.go:388`). Rechazar archivos ajenos antes de
escribir. Al retirar operaciones, regenerar las tablas y conservar
los Go propios ya enumerados por `go generate`, con cabecera y
cláusula de paquete si quedan vacíos. Los obsoletos fuera del
paquete activo se limpian solo si consta que pertenecían a ese
destino. `netman mcp generate -check ./cmd/mcp` verifica
y compara router, scope, grafo, adaptadores y los generados
compartidos que le corresponden, incluidos faltantes y obsoletos,
sin escribir ni arrancar la aplicación. El `-check` de la API sigue
comprobando su destino.

### Ejecución y política

`RunMCP` reutiliza la secuencia de `run`: arranque, configuración,
router, composición, servicio y cierre, también ante un fallo
(`run.go:94`, `server.go:75`). Exige el registro de destino MCP y
un compositor. Generar el router una vez y envolverlo con
`netman.Handler` para el despacho sintético. Dar a la composición
de A una entrada de uso interno que reciba ese handler para el
despacho y monte solo el transporte MCP y los metadatos OAuth si
se configura OAuth. Hoy `ComposeWithRoutes` comparte el handler
para despacho y tráfico exterior
(`mcp/server.go:107`, `mcp/server.go:408`, `mcp/http.go:99`).
El modo propio debe responder 404 en cualquier otro path. Tampoco
acepta la consulta de política, que hoy se selecciona dentro del
montaje MCP (`mcp/http.go:69`). Rechazar `RemoteConfig` y servicios
de gateway durante la composición.

`cmd/mcp` puede declarar su propio `NetmanConfig` con singletons
(`internal/analysis/analysis.go:571`). Por defecto escucha en
`127.0.0.1:8081`. Configurar ahí la dirección, el ciclo de vida
HTTP y las opciones del handler interior, incluidos middlewares
globales y el límite de cuerpo de la API. Los prefijos de ruta
salen del análisis del servidor y de los controllers. El path
del transporte sale de la directiva del MCP. `NetmanMCP` aplica
los hooks de A de autenticación, OAuth, autorización, selección
y ajustes del registro, operaciones adicionales, límites y
telemetría. El límite HTTP del transporte y los límites de llamada
son los de MCP. La petición sintética pasa una vez por los
middlewares globales de API y conserva identidad, plazo, guards,
binding y validación. Cada operación de struct abre su scope con
contexto y petición nula, y lo cierra al terminar. El hook
`Authorize` filtra los listados y se vuelve a ejecutar en cada
llamada según §4, antes de construir el receptor o despachar.

### Operaciones y dependencias

Las rutas elegibles son las del servidor marcadas `//netman:mcp`,
con los mismos IDs, bindings y esquemas. Los demás handlers quedan
en el router interior. Registrar también las cuatro clases de
operación de `*MCP` de §11. Reutilizar el modelo de
`internal/openapi/mcp.go:32` y `internal/openapi/mcp_struct.go:26`
para generar el registro Go directamente. El modo propio prescinde
de `mcp.json`, `mcp.pinned.json` y de la consulta de política de B.
Las decisiones las toma el hook del proceso que ejecuta la llamada.

Un provider declarado en `cmd/server` queda fuera de los candidatos
de Newman por `TargetPackage`. Informar NT512 en el campo o
parámetro que requiere el binding, con la cadena desde controller,
guard, middleware, receptor o hook hasta la dependencia ausente
o incompatible. Reusar la conversión de errores de grafo de
`internal/pipeline/mcp_local.go:134`, emitiendo NT512 aparte y conservando cada diagnóstico de
Newman intacto. Un `*http.Request` alcanzado por una ruta es
válido. Si la rama de un struct o un hook de arranque lo requiere,
informar la incompatibilidad al generar, incluso si el mismo
módulo funciona por la rama de una ruta. NT513 conserva su uso
para un receptor sin regla. Mover providers compartidos a paquetes
importables, por ejemplo `internal/platform`, y suministrar la
configuración propia de cada proceso. Los valores de entorno y
fallos de conexión se comprueban al arrancar, antes del listener.

### Catálogo de operaciones

`netman mcp inspect ./cmd/mcp` escribe en stdout un JSON
determinista con `version: 1`, módulo, paquete destino, montaje y
operaciones ordenadas por clase e ID. Cada entrada lleva ID
estable, clase, nombre base o URI, descripción y contrato de su
clase (esquemas, argumentos, MIME y anotaciones según corresponda).
Usar `routeId` para rutas y el ID de método de §11 para structs.
Usa el mismo análisis y contratos que la generación, sin escribir
archivos, levantar listeners ni ejecutar hooks. El catálogo
representa las declaraciones estáticas. Los ajustes y operaciones
añadidas por el hook y la visibilidad por actor se resuelven en el
MCP en ejecución. El comando es el punto de extracción para la
futura herramienta externa.

### Pruebas exigidas

- Inicializar desde cero, compilar y regenerar ambos destinos en
  ambos órdenes y comprobar `-check` sin escrituras. Probar deriva
  por cambios de fuentes, tags y bindings, retirada de operaciones,
  archivos ajenos y preservación del grafo del otro destino.
- Con el SDK y la API apagada, probar una ruta con prefijo y un
  struct que usan dependencias del módulo. Verificar guards,
  middlewares una sola vez, identidad y tenant, binding,
  validación, cancelación, límites y cierre de scopes. Probar
  listados filtrados, llamada directa denegada, revocación y
  arranque fallido si falta cualquiera de los dos hooks.
- En loopback, verificar 404 para las rutas de API, incluidas
  las marcadas para MCP y OpenAPI. Rechazar la consulta de
  política en el montaje. Comprobar montaje, metadatos OAuth y
  audiencia. Verificar cierre de singletons al apagar y ante
  fallo de arranque.
- Fixtures NT512 con cadena para un provider exclusivo del
  servidor y una dependencia HTTP transitiva del struct.
  Comprobar el mismo input HTTP válido en una ruta y conservar
  NT004 y NT513. Cubrir la app sin A y la convivencia con A.
- Golden del catálogo y paridad con el registro generado,
  incluso sin generados previos. Regresiones de B con y sin
  `-local`, manifiestos v1 y gateway C.

Actualizar README (CLI, runtime y diagnósticos), plantilla de
agentes y changelog. Añadir una página en `site/src/content/docs/mcp/`
y enlazarla desde el índice, binario aparte y autenticación.
Añadir un paso del tutorial si se incorpora el recorrido de
dos binarios, con generación y llamada al MCP sin arrancar la API.
