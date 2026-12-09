#!/bin/sh
# Сборка дистрибутива:
#   бинарник панели → opt/home/tunnel-panel, opt/SHA256SUMS, архив в dist/.
#
#   ./build.sh                 # архив dist/tunnel-panel-opt-<дата>.tar.gz
#   VERSION=1.0.1 ./build.sh   # своя метка версии
set -e
cd "$(dirname "$0")"

VERSION=${VERSION:-$(date +%Y%m%d)}
BIN=opt/home/tunnel-panel
TARBALL=dist/tunnel-panel-opt-$VERSION.tar.gz

echo "== go build (mipsle softfloat, go1.27.4)"
GOTOOLCHAIN=go1.27.4 CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat \
	go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$BIN" .
ls -l "$BIN"

echo "== проверка бинарника"
if command -v file >/dev/null 2>&1; then
	file "$BIN" | grep -q MIPS || { echo "ОШИБКА: $BIN не MIPS-бинарник" >&2; exit 1; }
fi
if [ ! -x opt/home/cloudflared ]; then
	echo "ОШИБКА: нет opt/home/cloudflared (mipsle-сборка cloudflared)" >&2
	exit 1
fi

echo "== контрольные суммы"
(
	cd opt
	find . -type f ! -name SHA256SUMS | sort | sed 's|^\./||' | xargs sha256sum > SHA256SUMS
)

echo "== архив"
mkdir -p dist
tar -czf "$TARBALL" --owner=0 --group=0 --numeric-owner opt NOTICE.md LICENSES
ls -lh "$TARBALL"
