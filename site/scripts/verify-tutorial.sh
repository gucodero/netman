#!/usr/bin/env bash
# Verifica las apps del tutorial (site/tutorial/<paso>), para CI en Ubuntu y
# macOS: en cada paso, que el código esté formateado, que los archivos
# generados estén al día, go vet y go test. Al final, que las grabaciones de
# site/src/data/recordings sean las que dan las apps.
#
#   bash site/scripts/verify-tutorial.sh                  # todos los pasos
#   bash site/scripts/verify-tutorial.sh 05-validacion    # solo esos pasos
#
# Cada paso es un módulo con replace de netman a la raíz del repositorio:
# verifica el netman de este commit.
set -euo pipefail

export GOWORK=off GOFLAGS=

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
site="$(dirname "$here")"
tutorial="$site/tutorial"

steps=()
if [ "$#" -gt 0 ]; then
	for s in "$@"; do
		if [ ! -f "$tutorial/$s/go.mod" ]; then
			echo "verify-tutorial: no hay un paso $s en $tutorial" >&2
			exit 2
		fi
		steps+=("$s")
	done
else
	for d in "$tutorial"/[0-9][0-9]-*/; do
		d="${d%/}"
		[ -f "$d/go.mod" ] && steps+=("$(basename "$d")")
	done
fi
if [ "${#steps[@]}" -eq 0 ]; then
	echo "verify-tutorial: no hay pasos en $tutorial" >&2
	exit 2
fi

# fail muestra en qué paso y qué comprobación falló, con su salida.
fail() {
	echo >&2
	echo "verify-tutorial: FALLÓ el paso $1: $2" >&2
	if [ -n "${3:-}" ]; then
		echo "$3" | sed 's/^/    /' >&2
	fi
	exit 1
}

for step in "${steps[@]}"; do
	echo "==> $step"
	cd "$tutorial/$step"

	echo "    gofmt -l ."
	out="$(gofmt -l .)"
	[ -z "$out" ] || fail "$step" "gofmt -l . lista archivos sin formatear (corre gofmt -w .)" "$out"

	echo "    netman -check ./..."
	out="$(go run github.com/gucodero/netman/cmd/netman -check ./... 2>&1)" ||
		fail "$step" "hay archivos generados desactualizados o errores del generador (corre go generate ./... en el paso)" "$out"
	[[ "$out" != *": warning:"* ]] || fail "$step" "netman -check emitió avisos" "$out"

	if [ -f cmd/mcp/main.go ]; then
		echo "    netman mcp generate -check ./cmd/mcp"
		out="$(go run github.com/gucodero/netman/cmd/netman mcp generate -check ./cmd/mcp 2>&1)" ||
			fail "$step" "el MCP propio está desactualizado (corre go generate ./... en el paso)" "$out"
	fi

	echo "    go vet ./..."
	out="$(go vet ./... 2>&1)" || fail "$step" "go vet ./..." "$out"

	echo "    go test ./..."
	out="$(go test -count=1 ./... 2>&1)" || fail "$step" "go test ./..." "$out"
done

if [ "$#" -gt 0 ]; then
	check=(node "$here/record.mjs" --check)
	for step in "${steps[@]}"; do
		if [ -f "$tutorial/$step/requests.json" ]; then
			check+=("$step")
		fi
	done
	if [ "${#check[@]}" -eq 3 ]; then
		echo "verify-tutorial: todo al día (${#steps[@]} pasos)"
		exit 0
	fi
else
	check=(node "$here/record.mjs" --check)
fi
if command -v node >/dev/null 2>&1; then
	echo "==> grabaciones"
	out="$("${check[@]}" 2>&1)" ||
		fail "grabaciones" "falló la comprobación de grabaciones" "$out"
else
	echo "verify-tutorial: AVISO: no hay node; no reviso las grabaciones" >&2
fi

echo
echo "verify-tutorial: todo al día (${#steps[@]} pasos)"
