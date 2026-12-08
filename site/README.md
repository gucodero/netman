# Guía interactiva de netman

El sitio de <https://gucodero.github.io/netman/>: un tutorial paso a paso
(una API de tareas que crece en 13 pasos), guías y referencia de netman, en
español. Está hecho con [Astro](https://astro.build) y
[Starlight](https://starlight.astro.build), y se publica en GitHub Pages.

La referencia de netman sigue siendo el [README](../README.md) del
repositorio: la guía lo explica con más calma, y no lo reemplaza.

## Correrlo

Con Node 22 o superior (CI usa Node 24):

```sh
cd site
npm install
npm run dev        # http://localhost:4321/netman/
```

| Comando | Qué hace |
|---|---|
| `npm run dev` | servidor de desarrollo con recarga |
| `npm run build` | construye el sitio en `dist/`; falla con un enlace interno roto |
| `npm run preview` | sirve `dist/` como en producción |
| `npm run record` | graba las respuestas de las apps del tutorial (necesita Go) |
| `npm run verify` | verifica las apps del tutorial y sus grabaciones (necesita Go) |
| `npm run diagnostics` | regenera `src/data/diagnostics.json` desde `netman -explain` (necesita Go) |

## Cómo está organizado

```
site/
├── astro.config.mjs        sitio, base /netman, Starlight y el sidebar
├── ec.config.mjs           bloques de código (expressive-code)
├── src/
│   ├── content/docs/       las páginas (.mdx)
│   │   ├── index.mdx       portada
│   │   ├── tutorial/       index.mdx y un .mdx por paso
│   │   ├── guias/
│   │   ├── mcp/            introducción y guías de MCP
│   │   └── referencia/
│   ├── components/         componentes de las páginas: ver su README.md
│   ├── data/
│   │   ├── tutorial-steps.mjs   la lista de pasos (slug, título, resumen)
│   │   ├── recordings/          respuestas grabadas de cada paso
│   │   └── diagnostics.json     códigos NTxxx (generado)
│   ├── lib/ y scripts/     código de los componentes (build y navegador)
│   └── styles/theme.css    tema: paleta del gopher, modos oscuro y claro
├── tutorial/<paso>/        el código completo de la app en cada paso
├── scripts/                record.mjs y verify-tutorial.sh
└── tools/diagnostics.mjs
```

## Agregar una página

1. Crea el `.mdx` en `src/content/docs/` con su frontmatter:

   ```mdx
   ---
   title: 'Título'
   description: 'Una frase: sale como entradilla bajo el título y en los buscadores.'
   ---
   ```

2. Agrégala al `sidebar` de `astro.config.mjs` (las guías y la referencia
   van listadas una por una).
3. Los enlaces internos llevan la base y la barra final:
   `[texto](/netman/guias/conceptos/)`. No se usan enlaces relativos: el
   build los rechaza, igual que un enlace roto o un ancla que no existe.

Los componentes (código de los pasos, peticiones grabadas, quiz, terminal…)
están documentados en [src/components/README.md](src/components/README.md).
`src/content/docs/muestra.mdx` los usa todos: es un borrador (`draft: true`),
así que se ve con `npm run dev` en `/netman/muestra/` y no se publica.

## Agregar o cambiar un paso del tutorial

Cada paso tiene tres partes, con el mismo nombre (`05-validacion`):

- `tutorial/05-validacion/`: la app completa en ese paso, un módulo de Go que
  compila y pasa sus pruebas, con los archivos generados al día y un
  `requests.json` con las peticiones que se graban.
- `src/data/recordings/05-validacion.json`: lo que respondió la app a esas
  peticiones (lo escribe `npm run record`).
- `src/content/docs/tutorial/05-validacion.mdx`: la página.

Los pasos se listan en `src/data/tutorial-steps.mjs`, que usan el sidebar y los
componentes. Para uno nuevo: copia el directorio del paso anterior, cámbialo,
genera (`go generate ./...` dentro del paso), escribe su `requests.json`,
graba y verifica:

```sh
npm run record -- 05-validacion
npm run verify -- 05-validacion
```

`npm run verify` revisa en cada paso `gofmt`, `netman -check`, `go vet` y
`go test`, y que las grabaciones sean las que dan las apps. Cada paso usa el
netman de este repositorio (un `replace` en su `go.mod`).

## Diagnósticos

`src/data/diagnostics.json` se genera con `npm run diagnostics`, que compila
`cmd/netman`, lee `netman -explain all` y la severidad de cada código, y
comprueba que coinciden con la tabla y la lista de avisos del README. Después
de agregar un código a netman, se vuelve a generar.

## Despliegue

[`.github/workflows/pages.yml`](../.github/workflows/pages.yml):

- En cada pull request: verifica el tutorial (`site/scripts/verify-tutorial.sh`)
  y construye el sitio.
- En cada push a `main`, o a mano (*Run workflow*): además lo despliega en
  GitHub Pages.

En el repositorio, *Settings → Pages → Build and deployment* tiene que tener
como fuente **GitHub Actions**.
