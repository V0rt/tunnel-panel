#!/bin/sh
# Build + deploy tunnel-panel to the Keenetic router.
#
#   ./deploy.sh            build, push binary + init script, sync tunnels, restart panel
#   ./deploy.sh --migrate  additionally install the legacy example manifest entry
#
# Assumes: ssh on port 222 (Entware dropbear), router 192.168.1.1.
set -e
cd "$(dirname "$0")"

ROUTER=${ROUTER:-root@192.168.1.1}
PORT=${PORT:-222}
SSH="ssh -p $PORT -o StrictHostKeyChecking=no $ROUTER"
PANEL=/opt/home/tunnel-panel
CONF=/opt/etc/tunnel-panel/tunnel-panel.conf

echo "== build (mipsle softfloat, toolchain go1.27.4)"
GOTOOLCHAIN=go1.27.4 CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat \
	go build -trimpath -ldflags "-s -w" -o dist/tunnel-panel.mipsle .
ls -l dist/tunnel-panel.mipsle

echo "== push binary"
$SSH "cat > /tmp/tunnel-panel.new" < dist/tunnel-panel.mipsle
$SSH "chmod +x /tmp/tunnel-panel.new && mv /tmp/tunnel-panel.new $PANEL && mkdir -p /opt/etc/tunnel-panel/tunnels /opt/var/run /opt/var/log"

echo "== init script"
cat deploy/S50tunnel-panel | $SSH "cat > /tmp/S50tunnel-panel.new"
$SSH "chmod +x /tmp/S50tunnel-panel.new && mv /tmp/S50tunnel-panel.new /opt/etc/init.d/S50tunnel-panel"

if [ "$1" = "--migrate" ]; then
	echo "== migrate legacy example manifest"
	cat deploy/manifest-example.json | $SSH "cat > /opt/etc/tunnel-panel/manifest.json"
	# the old boot script would start the same tunnel twice
	$SSH "rm -f /opt/etc/init.d/S99cloudflared"
fi

echo "== first start / password"
$SSH "$PANEL -config $CONF -init-config" || true

echo "== sync configs from manifest"
$SSH "$PANEL -config $CONF -sync"

echo "== restart panel"
$SSH "/opt/etc/init.d/S50tunnel-panel restart"
sleep 2
$SSH "/opt/etc/init.d/S50tunnel-panel status"
echo "== done: http://192.168.1.1:8080"
