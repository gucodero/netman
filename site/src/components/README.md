# Componentes de la guía

Componentes de Astro para las páginas MDX de `src/content/docs/`. No usan
React: lo interactivo es un `<script>` del lado del cliente. Todos se usan con
el teclado y funcionan en los modos oscuro y claro.

Se importan con una ruta relativa desde la página:

```mdx
import TutorialCode from '../../../components/TutorialCode.astro';
```

(desde `src/content/docs/tutorial/` o `guias/` o `referencia/`; desde
`src/content/docs/` es `../../components/…`).

Todos los ejemplos funcionan en la página interna `src/content/docs/muestra.mdx`
(un borrador: se ve con `npm run dev` en `/netman/muestra/` y no se publica).

Lo que se lee en el build (código de los pasos, grabaciones, diagnósticos) se
comprueba entonces: **un archivo, paso, grabación o id que falta hace fallar el
build** con un mensaje que dice qué falta.

## Código del tutorial

El código de cada paso vive en `site/tutorial/<paso>/` (un módulo de Go
completo). Los pasos se ordenan por el nombre del directorio (`01-…`, `02-…`):
«el paso anterior» es el directorio anterior.

### `<TutorialCode>`

Un archivo del paso, con el componente `Code` de Starlight.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step` | `string` | — | directorio del paso, p. ej. `"05-validacion"` |
| `file` | `string` | — | ruta dentro del paso, p. ej. `"internal/tasks/api/tasks_dto.go"` |
| `title` | `string` | `file` | título del marco |
| `ins`, `mark`, `del` | rangos o textos | — | líneas a marcar: `"{3-5,9}"`, `"3-5,9"`, `7`, o un arreglo de números, rangos (`"3-5"`) y textos (`"validate:"`) o `RegExp` |
| `lang` | `string` | según la extensión | lenguaje de resaltado |
| `lineNumbers` | `boolean` | `true` | números de línea |
| `collapse` | `string \| string[]` | — | rangos plegados, p. ej. `"1-12"` |
| `source` | `boolean` | `true` | enlace al archivo en GitHub debajo |

```mdx
<TutorialCode step="05-validacion" file="internal/tasks/api/tasks_dto.go" mark="{14-23}" ins={['validate:']} />
```

### `<TutorialDiff>`

El archivo del paso con lo que cambió respecto del mismo archivo en el paso
anterior (con el paquete `diff`): las líneas añadidas van como `ins` y las
quitadas como `del`. Si el archivo es nuevo en el paso, todo va como añadido.
Arriba dice «Archivo nuevo», «Sin cambios» o «Cambios respecto de … +N −M».

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step`, `file` | `string` | — | como en `TutorialCode` |
| `title` | `string` | `file` | título del marco |
| `context` | `number` | — | líneas sin cambios alrededor de cada cambio; el resto se pliega (se puede desplegar). Sin `context`, el archivo entero |
| `lang` | `string` | según la extensión | lenguaje |
| `from` | `string` | el paso anterior | paso con el que comparar |

```mdx
<TutorialDiff step="05-validacion" file="internal/tasks/api/tasks_dto.go" context={3} />
```

### `<StepFiles>`

Árbol de archivos del paso. Marca los generados (`*_gen.go`, `*_gen_test.go`,
`openapi.json`, `go.sum`), los nuevos y los que cambian respecto del paso
anterior, y tacha los que se quitaron. Solo ve los archivos de texto que lee el
build: `.go`, `.yaml`, `.yml`, `.mod`, `.sum`, `.json`, `.md`, `.txt` y `.sh`.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step` | `string` | — | directorio del paso |
| `title` | `string` | `"Archivos del proyecto"` | título |
| `hideGenerated` | `boolean` | `false` | oculta los generados |

```mdx
<StepFiles step="05-validacion" />
```

### `<RequestPlayground>`

Peticiones a la app del paso con sus respuestas **reales**, grabadas con
`npm run record` en `src/data/recordings/<paso>.json`. El lector elige una,
pulsa «Enviar» y ve la petición (método con color, path, cabeceras, cuerpo) y
la respuesta grabada (status con color por familia, cabeceras, cuerpo JSON
formateado y resaltado). Incluye el `curl` equivalente contra
`http://localhost:8080`, con botón de copiar. No hay servidor en vivo, y el
componente lo dice.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step` | `string` | — | paso cuya grabación se muestra |
| `ids` | `string[]` | todas | solo estas peticiones, en este orden |
| `title` | `string` | `"Pruébalo"` | título |

```mdx
<RequestPlayground step="05-validacion" ids={['crear', 'crear-invalida']} />
```

El formato de la grabación está en `src/lib/tutorial.ts` (`Recording`): `step`
y `requests`, cada una con `id`, `label`, `description?`, `method`, `path`,
`headers`, `body?` y `response` (`status`, `statusText`, `headers`, `body`).

## Progreso y navegación

### `<StepProgress>`

Los 13 pasos con su estado, una barra de progreso y, en la página de un paso,
el botón «Marcar como completado» y el enlace al siguiente. El paso actual sale
de la URL (`/tutorial/05-validacion/`). El progreso se guarda en `localStorage`
con la clave `netman-tutorial` (`{"completed": ["01-instalacion", …]}`), y el
sidebar marca con un check los pasos completados.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step` | `string` | el de la URL | paso actual |
| `variant` | `'full' \| 'compact'` | `compact` en un paso, `full` fuera | lista completa o tira de números |

```mdx
<StepProgress />
```

Va al final de cada paso y en `tutorial/index`. Fuera de un paso, el botón
lleva al primer paso sin completar.

### `<NextStep>`

Tarjeta con el enlace al siguiente paso (o a las guías, en el último) y su
resumen.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `step` | `string` | el de la URL | paso actual |
| `text` | `string` | el resumen del siguiente | texto propio |

```mdx
<NextStep />
```

### `<Checkpoint>`

Lo que el lector debería tener al terminar una parte: una tarjeta con el
contenido (Markdown) y, si se da, el comando con el que comprobarlo.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `title` | `string` | `"Punto de control"` | título |
| `command` | `string` | — | comando para comprobarlo, con botón de copiar |

```mdx
<Checkpoint command="go test ./...">
- `go generate ./...` termina sin errores.
- `curl localhost:8080/tasks` devuelve las tareas pendientes.
</Checkpoint>
```

## Explicar

### `<Quiz>`

Una pregunta de opción única: el lector elige, pulsa «Comprobar» y ve si
acertó. Al acertar, o al pedir la respuesta tras fallar, ve la explicación.
Los textos admiten `` `código` `` y `**negrita**`.

| Prop | Tipo | Qué hace |
|---|---|---|
| `question` | `string` | la pregunta |
| `options` | `string[]` | las opciones (al menos dos) |
| `answer` | `number` | índice de la correcta, desde 0 |
| `explanation` | `string?` | por qué es la correcta |

```mdx
<Quiz
  question="¿Qué responde netman si el cuerpo trae un campo que `Body` no tiene?"
  options={['Lo ignora', 'Un 400 que nombra el campo', 'Un 422', 'Un 500']}
  answer={1}
  explanation="El JSON del cuerpo es estricto: un campo desconocido es un **400**."
/>
```

### `<Terminal>`

Un bloque de terminal con prompt, botón para copiar los comandos (sin el
prompt) y la salida opcional. Se ve oscuro en los dos modos.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `commands` | `string \| string[]` | — | uno o varios comandos, uno por línea |
| `output` | `string` | — | lo que imprime, tal cual |
| `title` | `string` | `"Terminal"` | título de la ventana |
| `prompt` | `string` | `"$"` | el prompt |

```mdx
<Terminal commands={['go generate ./...', 'go test ./...']} output="ok  example.com/app  0.4s" />
```

Usa salida real: la que imprime el comando en la app del paso.

### `<Pipeline>`

Diagrama animado de `go generate`: tus fuentes → tagman (`tagman_gen.go`,
`Validate`) → newman (`newman_gen.go`, `newman_structs_gen.go`) → netman
(`netman_gen.go`, `netman_gen_test.go`, `openapi.json`) → compila una vez →
escribe. Cada etapa es una pestaña (flechas, Inicio y Fin); avanza sola
mientras se ve, con botón de pausa, y no se mueve con
`prefers-reduced-motion`. El `figcaption` es el texto alternativo.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `autoplay` | `boolean` | `true` | recorrer las etapas solo |

```mdx
<Pipeline />
```

### `<RequestAnatomy>`

Una petición HTTP y el struct `In` que la recibe, lado a lado. Las partes que
se corresponden llevan la misma clave: al pasar el mouse o enfocar (Tab) una,
se resaltan las del otro lado y abajo se lee su nota. En `request` y `code`, una
parte enlazada se escribe `[[texto|clave]]`.

| Prop | Tipo | Por defecto | Qué hace |
|---|---|---|---|
| `request` | `string` | — | la petición: línea de petición, cabeceras, línea vacía y cuerpo |
| `code` | `string` | — | el struct (o structs) de Go |
| `notes` | `Record<string, string>` | `{}` | una explicación por clave (admite `` `código` ``); una clave sin parte es un error |
| `requestTitle` | `string` | `"Petición HTTP"` | título de la izquierda |
| `codeTitle` | `string` | `"struct In"` | título de la derecha |

```mdx
<RequestAnatomy
  request={`GET /tasks/[[2|id]]?done=[[true|done]] HTTP/1.1
[[X-Limit|limit]]: 10`}
  code={`type GetTaskIn struct {
	[[ID|id]]    int64 \`path:"id"\`
	[[Done|done]]  bool  \`query:"done"\`
	[[Limit|limit]] int   \`header:"X-Limit"\`
}`}
  notes={{ id: 'El segmento `{id}` llega a `ID` por `path:"id"`.' }}
/>
```

Dentro de una plantilla de JavaScript, los backticks de los tags de Go van
escapados (`` \` ``).

### `<DiagnosticsExplorer>`

Los códigos de diagnóstico de netman (NTxxx) con buscador (código o texto) y
filtros por severidad y etapa. Cada código tiene su ancla en minúsculas:
`/netman/referencia/diagnosticos/#nt201`. El validador de enlaces no ve esas
anclas, así que `astro.config.mjs` las comprueba contra `diagnostics.json`: un
enlace a un código que no existe hace fallar el build. Sin props.

Los datos son `src/data/diagnostics.json`, que genera `npm run diagnostics`
desde `netman -explain all` y `netman -explain NTxxx` (la severidad), y que
comprueba contra la tabla y la lista de avisos del README.

```mdx
<DiagnosticsExplorer />
```

## Portada y reemplazos de Starlight

- `home/`: las piezas de la portada (`Section`, `QuickStart`, `Features`,
  `Ecosystem`, `Cta`). Solo las usa `index.mdx`.
- `overrides/`: reemplazos de componentes de Starlight, declarados en
  `astro.config.mjs`:
  - `ThemeProvider`: oscuro por defecto (la primera visita guarda `dark`).
  - `Hero`: el hero de la portada, con los campos `hero` del frontmatter.
  - `PageTitle`: antetítulo («Tutorial · Paso 5 de 13», «Guía»,
    «Referencia») y la `description` como entradilla.
  - `Sidebar`: marca los pasos completados.

## Estilos

`src/styles/theme.css` tiene la paleta (variables `--nm-*`) y los colores de
Starlight para los dos modos. Los componentes interactivos llevan las clases
`not-content nm-ui`, para no heredar los márgenes del contenido, y usan
`nm-card` (tarjeta con borde de gradiente), `nm-btn` y `nm-btn-primary`.
