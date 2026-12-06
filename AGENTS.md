# Instrucciones para agentes

Este archivo es para **trabajar en el repositorio de netman**. Para **usar**
netman en una aplicación, lee el [README](README.md). El `AGENTS.md` que
`netman init` escribe en cada aplicación es otro: sale de
[internal/project/template/AGENTS.md.tmpl](internal/project/template/AGENTS.md.tmpl).

## Antes de terminar un cambio

```sh
gofmt -l .        # sin salida
go vet ./...
go test ./...
```

CI (`.github/workflows/ci.yml`) corre lo mismo en cada push a `main` y en cada
pull request.

`go test ./...` compila aplicaciones de prueba: `TestInit` (`internal/project`),
`TestRun` (`internal/dev`) y `TestGenerate` (`cmd/netman`) corren `netman init`
en un directorio temporal, con el netman de este repositorio y el newman y el
tagman de `go.mod` (`internal/testmod`), y bajan módulos si no están en la
caché. `go test -short ./...` salta esas tres; los fixtures de `gen` se
compilan igual.

## Cómo está organizado

`gen` corre en memoria tagman, newman y netman, en ese orden, cada uno con lo
que generaron los anteriores como overlay, y verifica una sola vez al final.
La parte de netman es `internal/analysis` (carga los paquetes, lee las
directivas y revisa handlers y tipos) → `internal/openapi` (`openapi.json`) e
`internal/codegen` (`netman_gen.go`, el cliente de `netman_gen_test.go` y el
stub).

- La raíz es el runtime que importan las aplicaciones: solo usa la librería
  estándar y el runtime de tagman (`TestDependencies`).
- `internal/diag`: los códigos NTxxx y la lista de diagnósticos.
- `internal/project`: `netman init` y los templates de la aplicación nueva.
- `internal/dev`: `netman dev`.
- `cmd/netman`: el CLI, una capa fina sobre `gen`, `internal/project` e
  `internal/dev`.
- `examples/basic`: el ejemplo del README, con sus archivos generados en el
  repo.
- `doc/diseno-generadores.md`: el plan original, como registro histórico, y
  lo que cambió al implementarlo. El plan no se actualiza; lo que se aparta
  de él se anota en «Cambios al implementar».

## Pruebas y goldens

La salida es un contrato: un cambio en ella tiene que ser intencional.

- `go test ./gen -update` reescribe los `diagnostics.golden` de
  `gen/testdata`, `gen/testdata/openapi/openapi.golden` y los archivos
  generados de `examples/basic`. Después lee el `git diff` entero: cada línea
  que cambió tiene que ser a propósito.
- `go test ./cmd/netman -update` reescribe `cmd/netman/testdata/json.golden`,
  la forma del JSON de `-json` e `-inspect` (`TestJSONShape`).
- **Fixture de diagnósticos:** un directorio `gen/testdata/<nombre>/` con una
  aplicación que tiene el problema. `TestDiagnostics` corre todos los
  directorios de `gen/testdata` que no tienen `main_test.go` ni
  `openapi.golden`: no hay lista que actualizar. Crea el directorio, corre
  `go test ./gen -update` y revisa el `diagnostics.golden` que escribe. Sin su
  golden, el fixture hace fallar la prueba.
- **Fixture que se ejecuta:** un directorio con `main_test.go`. No lo
  descubre nadie: necesita su prueba en el paquete `gen` (`gen/gen_test.go` o
  `gen/analysis_test.go`), `func TestX(t *testing.T) { runFixture(t, "x") }`,
  que genera el código en memoria y corre los tests del fixture con él.
- Los fixtures comparten `gen/testdata/newman.yaml`, salvo los que traen el
  suyo. Tocarlo cambia los golden de casi todos: sus advertencias NM603 están
  en ellos.
- `TestStub` compara `codegen.Stub` con el `netman_gen.go` generado: lo que
  el archivo real declare aparte de las rutas, el stub también lo declara.
- `TestAgentsExamples` (`internal/project`) genera los bloques de Go del
  `AGENTS.md.tmpl`: un ejemplo de ese archivo tiene que funcionar copiado tal
  cual, porque el archivo ya escrito en el repo de un usuario no se puede
  corregir.
- `TestREADMERules` y `TestREADMEExample` (`internal/project`) atan el
  README a lo que escribe `netman init`: el `newman.yaml` de la sección
  «newman.yaml» es el del template sin sus comentarios, y el primer ejemplo
  («Cómo se ve») genera con él. Los tipos que el ejemplo nombra y no declara
  están en `internal/project/testdata/readme`, con una copia de ese
  `newman.yaml`.

## Diagnósticos

- Un problema nuevo lleva un código nuevo en `internal/diag/codes.go`: la
  constante y su entrada en `registry`, con el título en español. Un código
  nunca cambia de significado ni se reutiliza.
- **La tabla del README está atada a los códigos:** `TestREADME`
  (`internal/diag`) compara lo que hay entre `<!-- diagnostics:begin -->` y
  `<!-- diagnostics:end -->` con `diag.Table()`. No tiene `-update`: cuando
  falla imprime la tabla, y se pega en el README. La tabla no lleva la
  severidad: el párrafo que le sigue nombra los avisos, y la prueba lo
  compara con los códigos. También exige el título «Diagnósticos», al que
  apunta `diag.DocURL`, el campo `doc` de cada diagnóstico.
- Un código nuevo lleva un fixture de diagnósticos que lo produzca:
  `TestEveryCodeHasFixture` (`internal/diag`) falla si ningún
  `diagnostics.golden` de `gen/testdata` lo trae. El que no puede tener
  fixture se anota con su motivo en `noFixture`
  (`internal/diag/codes_test.go`); hoy son NT001, NT002, NT008 y NT901.
- `internal/diag/diag.go` es el mismo archivo que el de tagman, con `netman`
  y `NT` en lugar de `tagman` y `TM`: un cambio ahí va en los dos.
- Los diagnósticos de tagman (TMxxx) y newman (NMxxx) pasan con su código y
  su forma: netman no los traduce.

## Reglas

- **Idioma:** documentación (README, `doc/`, este archivo y los títulos de
  los códigos) en español; código, comentarios, mensajes de los diagnósticos
  y tests en inglés. El `AGENTS.md.tmpl` también va en inglés, como el código
  que acompaña.
- **Mensajes:** en minúscula, con la forma correcta en el mensaje o en las
  líneas de detalle. La posición apunta a lo que hay que cambiar.
- **Una sola forma de hacer cada cosa:** ante una construcción ambigua,
  netman la rechaza con un diagnóstico; no elige por el usuario.
- **El README describe la versión actual.** Un cambio de directivas, de CLI o
  de lo que se genera actualiza en el mismo cambio el README, el
  `AGENTS.md.tmpl` y, si se aparta del diseño, «Cambios al implementar» de
  `doc/diseno-generadores.md`.
- **Una directiva nueva** se declara en `vocabulary`
  (`internal/analysis/directive.go`) y en la pasada que la lee.
  `TestVocabulary` (`internal/analysis`) exige que el README la documente:
  escrita como `//netman:nombre` o, si es de ruta, con su nombre en la fila
  de `//netman:get` de la tabla de directivas. `TestREADMEPlaces` exige su
  fila en esa tabla, con la columna «Va sobre» de acuerdo con el lugar que le
  da `vocabulary`.
- **API pública:** el runtime (la raíz) y `gen`. También son contrato las
  directivas, la salida de `-json` e `-inspect`, los códigos de los
  diagnósticos y los nombres del código generado que usan las aplicaciones
  (`serve`, `netmanHandler`, `newNetmanClient`). El README lo dice en
  «Versiones».
- **`CHANGELOG.md`:** un cambio que nota quien usa netman (un mensaje, un
  flag, un comportamiento, la API, lo que se genera) se anota en «Sin
  publicar» en el mismo cambio, bajo «Agregado», «Cambiado» o «Arreglado», y
  con **Incompatible** si rompe algo de lo anterior. Al publicar, esa sección
  pasa a llevar la versión y la fecha del tag.
- **Go:** el mínimo es el de `go.mod`. El README lo nombra en «Requisitos»,
  y `TestGoVersion` (la raíz) compara los dos.
