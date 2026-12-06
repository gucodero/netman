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
caché.

`go test -short ./...` tarda segundos, porque salta todo lo que corre los
generadores (cada corrida carga los paquetes de una aplicación varias veces
con el comando `go`) o compila una aplicación: en `gen`, las pruebas que
empiezan con `slow(t)`, que son las que llaman a `Run` o a `verify`, casi
todas; `TestCheckJSON`, `TestInspect`, `TestDiagnosticsText` y `TestGenerate`
(`cmd/netman`); `TestAgentsExamples`, `TestInit` y `TestREADMEExample`
(`internal/project`); y `TestRun` y `TestGenerated` (`internal/dev`). Quedan
el runtime, las pruebas unitarias de `internal/...` y las que atan el README
al código sin generar: es el ciclo rápido para el runtime y para las
funciones puras, y una prueba nueva que corra los generadores se salta igual
con `-short`. Un cambio del análisis o de las
plantillas se prueba mientras tanto con un fixture,
`go test ./gen -run 'TestDiagnostics/requests$'` o `-run TestParams`, que
tarda un par de segundos, y con la suite entera antes de terminar.

## Cómo está organizado

`gen` corre en memoria tagman, newman y netman, en ese orden, cada uno con lo
que generaron los anteriores como overlay, y verifica una sola vez al final.
Antes, sin compilar, elige el paquete de salida (`findOut`: el paquete `main`
que llama a `netman.Run`) y le pone en el overlay el stub de `netman_gen.go`
y `netman_scope_gen.go`, donde newman encuentra `NewmanScope`.
tagman corre sin los archivos de newman: lo que el código usa de ellos lo
deja pasar por el nombre (`newman.Declares`, que `gen` le pasa como
`Pending`), y un nombre que newman al final no declara es un NT001 del
análisis de netman, que carga los paquetes con esos archivos.
La parte de netman es `internal/analysis` (carga los paquetes, lee las
directivas y revisa handlers y tipos) → `internal/openapi` (`openapi.json`) e
`internal/codegen` (`netman_gen.go`, el cliente de `netman_gen_test.go`,
`netman_scope_gen.go` y el stub).

- La raíz es el runtime que importan las aplicaciones: solo usa la librería
  estándar y el runtime de tagman (`TestDependencies`).
- `internal/diag`: los códigos NTxxx y la lista de diagnósticos.
- `internal/project`: `netman init` y los templates de la aplicación nueva.
- `internal/dev`: `netman dev`.
- `cmd/netman`: el CLI, una capa fina sobre `gen`, `internal/project` e
  `internal/dev`.
- `examples/basic`: el ejemplo del README, con sus archivos generados en el
  repo.
- `site/`: la guía interactiva (Astro + Starlight), publicada en
  https://gucodero.github.io/netman/ por `.github/workflows/pages.yml`. Cada
  paso del tutorial es un módulo de Go en `site/tutorial/<paso>/` con
  `replace` a este repo: un cambio del runtime o del generador puede pedir
  regenerarlos (`go generate ./...` en cada paso y `npm run record` en
  `site/`); `bash site/scripts/verify-tutorial.sh` los comprueba. Ver
  `site/README.md`.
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
  aplicación que tiene el problema: un `main` con `netman.Run()` y sin
  `NewmanScope`, que declara netman, salvo que el problema sea ese.
  `TestDiagnostics` corre todos los directorios de `gen/testdata` que no
  tienen `main_test.go` ni `openapi.golden`: no hay lista que actualizar. Crea
  el directorio, corre `go test ./gen -update` y revisa el
  `diagnostics.golden` que escribe. Sin su golden, el fixture hace fallar la
  prueba. Un archivo que no parsea no va en disco, porque `gofmt -l .` lo
  informa: va como overlay en una prueba, como en `TestHalfWrittenMain`.
- **Fixture que se ejecuta:** un directorio con `main_test.go`. No lo
  descubre nadie: necesita su prueba en el paquete `gen` (`gen/gen_test.go` o
  `gen/analysis_test.go`), `func TestX(t *testing.T) { runFixture(t, "x") }`,
  que genera el código en memoria y corre los tests del fixture con él.
- Los fixtures comparten `gen/testdata/newman.yaml`, que solo tiene la regla
  `*Controller`; el que declara otros módulos (guards, middlewares) trae su
  `newman.yaml`. Una regla que no encuentra tipos es un aviso NM603 de newman
  en el golden: hoy lo tienen los tres fixtures sin controllers (`hasapp`,
  `noroutes` y `scopeparams`), y ahí prueba que netman deja pasar los avisos
  de newman. Una regla más en el archivo compartido lo metería en casi todos.
- `TestStub` compara `codegen.Stub` con el `netman_gen.go` generado: lo que
  el archivo real declare aparte de las rutas, el stub también lo declara.
- `TestAgentsExamples` (`internal/project`) genera los bloques de Go del
  `AGENTS.md.tmpl`: un ejemplo de ese archivo tiene que funcionar copiado tal
  cual, porque el archivo ya escrito en el repo de un usuario no se puede
  corregir.
- `TestREADMERules` y `TestREADMEExample` (`internal/project`) atan el
  README a lo que escribe `netman init`: el `newman.yaml` de la sección
  «newman.yaml» es el del template con las reglas que trae comentadas ya
  activas, y el primer ejemplo («Cómo se ve») genera con él. Los tipos que el
  ejemplo nombra y no declara están en `internal/project/testdata/readme`,
  con una copia de ese `newman.yaml`.

## Cambios que cruzan repositorios

netman usa los `gen` públicos de tagman y de newman, en las versiones de su
`go.mod`. Un cambio que necesita algo nuevo de uno de ellos se publica en
orden: primero el tag de tagman o de newman, que no dependen uno del otro, y
después netman, que sube esa versión en su `go.mod`.

Para probarlo antes de publicar, pon un `replace` temporal en `go.mod` hacia
el checkout local (`go mod edit -replace github.com/gucodero/newman=../newman`).
Lo siguen las pruebas de `gen` y también las aplicaciones de prueba de
`TestInit`, `TestRun` y `TestGenerate`: `internal/testmod` copia a su `go.mod`
lo que el de netman reemplaza de newman y de tagman. Un `go.work` no sirve:
esas pruebas corren con `GOWORK=off`. El `replace` no se sube a `main`.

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
  (`internal/diag/codes_test.go`); hoy son NT002, NT008 y NT901.
- `internal/diag/diag.go` salió del de tagman y newman, y tiene solo lo que
  netman usa (`Diagnostic`, `List`, `Report` y `HasErrors`): no se mantiene
  igual al de ellos. La forma pública, el orden y el formato de un
  diagnóstico están en `gen/diagnostics.go` y en `sorted` (`gen/gen.go`).
- Los diagnósticos de tagman (TMxxx) y newman (NMxxx) pasan con su código y
  su forma: netman no los traduce.

## Una feature del generador, de punta a punta

Una directiva o un dato nuevo de las rutas pasa por los mismos sitios. Cada
uno con la prueba que avisa si se olvida:

1. La directiva en `vocabulary` y en la pasada que la lee
   (`internal/analysis`): `TestVocabulary` exige que el README la documente.
   Un problema nuevo es un código nuevo, con su fixture y su fila en la tabla
   del README (ver «Diagnósticos»).
2. El dato en `analysis.Route` o `analysis.Program`, y lo que hacen con él las
   plantillas de `internal/codegen` (`netman_gen.go` y el cliente). La rama
   nueva necesita un fixture que se ejecute. Si el archivo declara algo más
   aparte de las rutas, `TestStub` pide lo mismo en el stub; si una función
   generada declara una variable nueva, `checkLocals` pide su nombre en
   `locals`; un `Kind` o una fuente de parámetro que una plantilla no conoce
   falla la generación con NT901.
3. `internal/openapi`, si cambia la descripción de la API: el diff de
   `gen/testdata/openapi/openapi.golden`.
4. `gen/describe.go`, para que `-inspect` lo muestre: `describe` copia campo
   por campo. `TestDescribe` falla si un campo de `gen.Program` queda vacío en
   el ejemplo, y `TestJSONShape` (`cmd/netman`) si cambia la forma del JSON;
   el README dice cuándo eso pide subir `version`. Un dato que está en el
   análisis y nadie agregó a `gen.Route` no lo avisa ninguna prueba.
5. `examples/basic` usa la feature, y `go test ./gen -update` regenera sus
   archivos (`TestExamplesUpToDate`).
6. El README, el `AGENTS.md.tmpl` (`TestAgentsExamples` genera sus bloques de
   Go) y, si se aparta del diseño, `doc/diseno-generadores.md`. Fuera de las
   tablas atadas a una prueba, el texto no tiene red: se revisa a mano.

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
  `doc/diseno-generadores.md`. `TestHelp` (`cmd/netman`) exige en el README
  cada flag que lista la ayuda: los de `generate`, con su línea en el bloque
  de «CLI», y los de `init` y `dev`, en la línea de uso del comando.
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
  (`netmanHandler`, `newNetmanClient` y `serve`, obsoleto). El README lo dice en
  «Versiones».
- **netman no borra sus propios archivos en el paquete de salida.**
  `go generate` lista los archivos de cada paquete antes de correr netman en
  el de `main`, y lee después los que siguen: uno que netman borró lo para
  con `generate: open …: no such file or directory`. Un archivo de netman
  que ya no tiene nada que declarar ahí se escribe sin declaraciones, como
  `netman_scope_gen.go` cuando la aplicación declara `NewmanScope`
  (`codegen.AppScope`). `TestAppScopeOnDisk` (`gen`) y `TestInit`
  (`internal/project`, con `go generate ./...` de verdad) lo comprueban. No
  es una regla de todo el paquete: el `tagman_gen.go` y el
  `newman_structs_gen.go` de tagman y newman sí se borran ahí cuando dejan
  de generarse, y lo que se borra en otros paquetes cuando el paquete de
  salida se mueve también puede pararlo; lo explica
  [«Límites» del README](README.md#límites).
- **`CHANGELOG.md`:** un cambio que nota quien usa netman (un mensaje, un
  flag, un comportamiento, la API, lo que se genera) se anota en «Sin
  publicar» en el mismo cambio, bajo «Agregado», «Cambiado» o «Arreglado», y
  con **Incompatible** si rompe algo de lo anterior. Al publicar, esa sección
  pasa a llevar la versión y la fecha del tag.
- **Go:** el mínimo es el de `go.mod`. El README lo nombra en «Requisitos»,
  y `TestGoVersion` (la raíz) compara los dos.
