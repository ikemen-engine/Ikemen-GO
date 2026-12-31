#!/usr/bin/env bash
# ./build/build.sh Web [game directory]
set -euo pipefail

web="$(cd "$(dirname "$0")" && pwd -P)"
root="$(cd "$web/../.." && pwd -P)"
out="$root/bin/Ikemen_GO-Web"
content="${1:-${CONTENT_DIR:-}}"
screenpack="${SCREENPACK_DIR:-$root/build/screenpack}"
cd "$root"

if command -v python3 >/dev/null && python3 -c 'import zipfile' 2>/dev/null; then
	python=python3
elif command -v python >/dev/null && python -c 'import zipfile, pathlib' 2>/dev/null; then
	python=python
else
	echo "The Web content packager requires Python 3." >&2
	exit 1
fi

if [[ -n "$content" && ! -d "$content" ]]; then
	echo "Missing game directory: $content" >&2
	exit 1
fi

mkdir -p "$out"
echo "==> Building Ikemen GO for the browser"
CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath \
	-ldflags "-s -w -X 'main.Version=${APP_VERSION:-nightly}' -X 'main.BuildTime=${APP_BUILDTIME:-$(date '+%Y.%m.%d')}'" \
	-o "$out/ikemen.wasm" ./src
# A downloaded toolchain can mark its files read-only on Windows.
cat "$(go env GOROOT)/lib/wasm/wasm_exec.js" > "$out/wasm_exec.js"
for file in index.html main.js fs-shim.js loader.js touch.js serve.py pack.py; do
	cp "$web/$file" "$out/"
done

# Double-click launchers that serve this folder and open the browser.
echo "==> Building launchers"
for target in windows/amd64/Ikemen_GO_Web.exe darwin/arm64/Ikemen_GO_Web_MacOSARM linux/amd64/Ikemen_GO_Web_Linux; do
	IFS=/ read -r goos goarch name <<< "$target"
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "-s -w" \
		-o "$out/$name" ./build/wasm/launcher
done

cp LICENCE.txt "$out/LICENCE.txt"
printf '\n\nGo WebAssembly runtime\n\n' >> "$out/LICENCE.txt"
cat "$(go env GOROOT)/LICENSE" >> "$out/LICENCE.txt"
if [[ -z "$content" && "${SCREENPACK:-1}" != "0" ]]; then
	if [[ ! -d "$screenpack/data" ]]; then
		git clone --depth 1 --branch "${SCREENPACK_REF:-master}" \
			"${SCREENPACK_REPO:-https://github.com/ikemen-engine/Ikemen-GO-Screenpack.git}" "$screenpack"
	fi
	if [[ -f "$screenpack/LICENCE.txt" ]]; then
		printf '\n\n' >> "$out/LICENCE.txt"
		cat "$screenpack/LICENCE.txt" >> "$out/LICENCE.txt"
	fi
else
	screenpack=""
fi

"$python" "$web/pack.py" "$out/content.zip" "$content" "$screenpack"
printf '%s-%s\n' "$(git rev-parse --short HEAD 2>/dev/null || echo local)" "$(date -u +%Y%m%d%H%M%S)" > "$out/version.txt"
echo "==> Web build ready in $out"
