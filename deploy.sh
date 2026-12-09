#!/bin/sh
# Сборка и выкатка панели на роутер.
#
#   ./deploy.sh
#   ROUTER=root@192.168.1.1 PORT=222 ./deploy.sh
set -e
cd "$(dirname "$0")"

ROUTER=${ROUTER:-root@192.168.1.1}
PORT=${PORT:-222}
SSH="ssh -p $PORT -o StrictHostKeyChecking=accept-new $ROUTER"
PANEL=/opt/home/tunnel-panel
CONF=/opt/etc/tunnel-panel/tunnel-panel.conf

./build.sh

echo "== бинарник панели"
LOCAL_SHA=$(sha256sum opt/home/tunnel-panel | cut -d' ' -f1)
$SSH "cat > /tmp/tunnel-panel.new" < opt/home/tunnel-panel
$SSH "chmod 755 /tmp/tunnel-panel.new && mv /tmp/tunnel-panel.new $PANEL"
REMOTE_SHA=$($SSH "sha256sum $PANEL" | cut -d' ' -f1)
if [ "$LOCAL_SHA" != "$REMOTE_SHA" ]; then
	echo "ОШИБКА: сумма на роутере не совпала ($REMOTE_SHA, ожидалась $LOCAL_SHA)" >&2
	exit 1
fi
$SSH "mkdir -p /opt/etc/tunnel-panel/tunnels /opt/var/run /opt/var/log"

echo "== init-скрипт панели"
S50=/opt/etc/init.d/S50tunnel-panel
S50_SHA=$(sha256sum opt/etc/init.d/S50tunnel-panel | cut -d' ' -f1)
$SSH "cat > /tmp/S50tunnel-panel.new" < opt/etc/init.d/S50tunnel-panel
$SSH "chmod 755 /tmp/S50tunnel-panel.new && mv /tmp/S50tunnel-panel.new $S50"
S50_REMOTE=$($SSH "sha256sum $S50" | cut -d' ' -f1)
if [ "$S50_SHA" != "$S50_REMOTE" ]; then
	echo "ОШИБКА: init-скрипт повреждён при передаче ($S50_REMOTE, ожидалась $S50_SHA)" >&2
	exit 1
fi

echo "== конфиг (создаётся, если его нет)"
$SSH "$PANEL -config $CONF -init-config" || true

echo "== конфиги из манифеста"
$SSH "$PANEL -config $CONF -sync"

echo "== NOTICE и лицензия cloudflared"
$SSH "mkdir -p /opt/etc/tunnel-panel/LICENSES"
$SSH "cat > /opt/etc/tunnel-panel/LICENSES/Apache-2.0.txt" < LICENSES/Apache-2.0.txt
$SSH "cat > /opt/etc/tunnel-panel/NOTICE.md" < NOTICE.md

echo "== рестарт панели"
$SSH "/opt/etc/init.d/S50tunnel-panel restart"
sleep 2
$SSH "/opt/etc/init.d/S50tunnel-panel status"
echo "== готово: http://192.168.1.1:8080"
