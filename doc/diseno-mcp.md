# Diseño del MCP de netman

## 1. Destinos y generación

El MCP embebido monta Streamable HTTP en el servidor de la API. El MCP
propio sirve el mismo protocolo desde un comando del módulo, normalmente
`cmd/mcp`, con un grafo de Newman independiente. Los dos despachan las
rutas seleccionadas por el router de la API en memoria. El MCP propio
puede ejecutarlas con el servidor de la API apagado.

`//netman:mcp /mcp` en la documentación del paquete de salida fija el
montaje. El selector exterior intercepta ese path para cualquier método
HTTP. El análisis comprueba que el montaje no se solape con rutas
literales, comodines, prefijos ni el endpoint de OpenAPI. En los métodos y
controllers, `//netman:mcp` selecciona rutas y `//netman:mcp -` excluye
un método. La selección de rutas también sirve para emitir el manifiesto
cuando la API carece de montaje MCP.

`netman mcp init ./cmd/mcp` crea una entrada que llama a `netman.RunMCP()`,
su directiva de generación y un hook `NetmanMCP`. Su `NetmanConfig`
controla dirección, ciclo de vida del servidor y opciones del handler
interno. Los prefijos de las rutas proceden de las declaraciones de la API.

### Grafo y propiedad de los archivos

La tubería carga tagman antes de Newman y usa overlays con los stubs del
router y de `NewmanScope(ctx context.Context, r *http.Request)`. El MCP
propio toma los patrones y tags de la directiva de generación de la API.
Selecciona como destino el paquete que llama a `RunMCP`. Las raíces de
Newman incluyen los controllers, guards, middlewares, receptores MCP y
dependencias singleton de `NetmanConfig` y `NetmanMCP`. Las
dependencias de ambos procesos se comparten mediante paquetes
importables. NT512 señala dependencias fuera del grafo del proceso o
ligadas a una petición HTTP en la rama de un struct MCP o un hook de
arranque. NT513 señala receptores sin regla de Newman.

El paquete de la API emite `mcp_gen.go` para su composición y
`mcp.json` v1 con las rutas seleccionadas. El MCP propio emite su
router completo y el registro en `netman_mcp_gen.go`, junto al scope y
grafo de su paquete. Sus rutas HTTP solo están disponibles para despacho
interno. Los generadores verifican sus salidas por overlay antes de
escribir. `go generate ./...` puede generar ambos destinos en cualquier
orden. Cada corrida protege los archivos privados del otro destino,
rechaza archivos ajenos y comprueba coincidencia en los generados
compartidos. Los Go propios del paquete de salida se conservan con su
cabecera y cláusula de paquete cuando quedan vacíos. Los JSON obsoletos
se limpian si llevan la marca raíz `"x-generator": "netman"`.

`netman -check` y `netman mcp generate -check` comprueban la generación
de su destino sin escribir ni arrancar la aplicación.

## 2. Contratos de las rutas

El análisis comparte el modelo de operación, los comentarios Go y los
esquemas con OpenAPI. El comentario del handler describe la herramienta y
los comentarios de los DTO del módulo describen sus campos. La selección
de campos sigue los tags JSON y las reglas del binder. Una ruta expuesta
sin comentario recibe el aviso NT505.

Cada descriptor incluye `routeId`, método, patrón, estado de éxito,
bindings y metadatos de herramienta. El ID permanece estable al renombrar
la herramienta. El nombre base se deriva del `operationId`, por ejemplo
`OrdersControllerCreate` produce `orders_create`. El esquema de entrada
organiza los argumentos en `path`, `query`, `headers` y `body` cuando
corresponde. Cada grupo conserva su obligatoriedad y las referencias
locales de esquema se incluyen en `$defs`. El adaptador conserva la
presencia explícita de cero, `false` y cadena vacía. Los bindings de
cookies y cabeceras de seguridad quedan fuera del contrato, con un
diagnóstico para las rutas seleccionadas que los declaran.

El JSON v1 `mcp.json` registra los descriptores de rutas con
`"x-generator": "netman"`, `"version": 1` y `routes`. Es una salida
determinista de la selección estática. Los structs y los ajustes del hook
se representan en el registro Go y en la configuración de ejecución,
respectivamente. `NetmanMCP` permite quitar, renombrar, describir y
cambiar anotaciones de las rutas. También permite añadir herramientas
con `AddTool`, prompts, recursos y plantillas. Una compuesta declara
esquemas de objeto y requiere ambos controles de autorización,
`Config.Authorize` y `Tool.Authorize`. También aplica las reglas de negocio
y scopes de sus operaciones.

## 3. Identidad, autorización y despacho

El transporte usa el SDK de MCP en modo sin estado. Protege el origen,
rechaza lotes JSON-RPC y aplica los límites a petición y respuesta.
Ambos destinos exigen `Authorize` antes de servir. OAuth puede cubrir la
autenticación del embebido. El MCP propio exige además `Authenticate`,
incluso con OAuth.
`Authenticate` resuelve el actor y el tenant. Cuando hay OAuth, el
servidor publica los metadatos de recurso protegido, valida el bearer
para la audiencia configurada y emite el desafío HTTP correspondiente.
Si también hay un hook de autenticación, se exige que su principal
coincida con el principal de OAuth. El token para la API debe ser una
credencial distinta del bearer OAuth recibido por el MCP.

`Authorize` filtra los listados antes de paginar y comprueba de nuevo la
llamada con sus argumentos o la URI del recurso. Los cursores quedan
ligados a la identidad y a la vista autorizada. Los resultados de MCP
son privados. Un nombre de herramienta denegado se trata como
indisponible, igual que un nombre desconocido.

```text
Petición Streamable HTTP → autenticación y límites → SDK → autorización
                                                             ↓
Petición sintética → netman.Handler → ServeMux → middleware de ruta
    → scope → guards → binding y validación → controller
```

La petición sintética conserva el contexto, el plazo y el principal
verificado. Si el autenticador devuelve una credencial para la API, el
adaptador la envía en `Authorization`. Las cabeceras de seguridad las
controla la aplicación. La configuración declara los campos de path,
query o cuerpo que seleccionan tenant y el adaptador exige que
coincidan con el principal. Los guards comprueban el acceso efectivo a
cada destino. `dispatch.ForRoute` marca el patrón completo esperado y
`netman.Handler` comprueba que el mux selecciona exactamente ese patrón
antes de ejecutar el handler. La petición atraviesa una vez los
middlewares globales y conserva los límites del handler de la API.

## 4. Structs MCP y resultados

En `internal/<feature>/api`, los métodos exportados de un receptor
puntero `*NameMCP` declaran herramientas, prompts, recursos y plantillas
con `//netman:tool`, `//netman:prompt` y `//netman:resource`. Un recurso
usa una URI absoluta o una plantilla por segmentos. La autorización
recibe la URI canónica en lecturas de operaciones declaradas. El análisis
valida las firmas, DTO y colisiones de nombres o URI. `netman new mcp`
crea el receptor y asegura la regla de Newman que lo cubre. NT511 exige
un montaje y hook válidos en al menos un destino MCP.

El adaptador autoriza antes de construir el receptor. Cada operación abre
un scope de Newman con el contexto y una petición nula, valida el DTO
y cierra el scope al terminar, también ante error. La identidad se
consulta con `mcp.PrincipalFromContext`.

Una ruta con salida JSON devuelve `structuredContent: {"data": …}`
validado contra el esquema publicado. Un 204 se representa con
`{"status":204}`. Los errores de la API se convierten a errores MCP,
con un código público y datos de recuperación cuando corresponde. Los
fallos internos se registran con un ID de correlación y devuelven al
cliente un mensaje genérico. Los límites cubren tamaño, plazo y
concurrencia. Las operaciones de escritura definen sus confirmaciones
en la aplicación. Las anotaciones de herramienta describen sus efectos
y la política aplica las comprobaciones de acceso.

## 5. Inspección y MCP de desarrollo

`netman -inspect` describe la selección estática de la API y sus
operaciones MCP. `netman mcp inspect ./cmd/mcp` usa el mismo análisis que
la generación y emite JSON v1 con módulo, paquete, montaje y
operaciones ordenadas por clase e ID. Una operación de struct usa como
ID el paquete relativo, receptor y método. La salida se obtiene sin
ejecutar hooks ni arrancar el servidor. Los ajustes del hook y la
visibilidad por actor se resuelven durante la ejecución.

El catálogo del código relaciona controllers, rutas, structs MCP y
operaciones con sus receptores y dependencias. Incluye referencias
inversas para consultar quién usa un símbolo. `netman mcp dev` sirve
ese catálogo por stdio y reutiliza las comprobaciones de generación.
Las operaciones de creación permiten previsualizar cambios y requieren
una revisión vigente y una solicitud explícita para aplicarlos.

[Guía de MCP](../site/src/content/docs/mcp/index.mdx) ·
[Referencia del runtime y CLI](../README.md#mcp-embebido)
