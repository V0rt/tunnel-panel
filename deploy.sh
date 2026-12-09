#!/bin/sh
# Сборка и выкатка панели на роутер.
#
#   ./deploy.sh            собрать (build.sh), обновить бинарь и init-скрипт, sync, restart
#   ./deploy.sh --migrate  то же + установить манифест example и убрать легаси-автозапуск
#
#   ROUTER=root@192.168.1.1 PORT=222 ./deploy.sh
set -e
cd "$(dirname "$0")"

ROUTER=${ROUTER:-root@192.168.1.1}
PORT=${PORT:-222}
SSH="ssh -p $PORT -o StrictHostKeyChecking=no $ROUTER"
PANEL=/opt/home/tunnel-panel
CONF=/opt/etc/tunnel-panel/tunnel-panel.conf

case "${1:-}" in
	"")        MIGRATE=0 ;;
	--migrate) MIGRATE=1 ;;
	*) echo "usage: $0 [--migrate]" >&2; exit 1 ;;
esac

./build.sh

echo "== бинарник панели"
$SSH "cat > /tmp/tunnel-panel.new" < opt/home/tunnel-panel
$SSH "chmod 755 /tmp/tunnel-panel.new && mv /tmp/tunnel-panel.new $PANEL"
$SSH "mkdir -p /opt/etc/tunnel-panel/tunnels /opt/var/run /opt/var/log"

echo "== init-скрипт панели"
$SSH "cat > /tmp/S50tunnel-panel.new" < opt/etc/init.d/S50tunnel-panel
$SSH "chmod 755 /tmp/S50tunnel-panel.new && mv /tmp/S50tunnel-panel.new /opt/etc/init.d/S50tunnel-panel"

if [ "$MIGRATE" = 1 ]; then
	echo "== миграция легаси example"
	$SSH "cat > /opt/etc/tunnel-panel/manifest.json" < deploy/manifest-example.json
	$SSH "rm -f /opt/etc/init.d/S99cloudflared"
fi

echo "== первый запуск / конфиг"
$SSH "$PANEL -config $CONF -init-config" || true

echo "== конфиги из манифеста"
$SSH "$PANEL -config $CONF -sync"

echo "== рестарт панели"
$SSH "/opt/etc/init.d/S50tunnel-panel restart"
sleep 2
$SSH "/opt/etc/init.d/S50tunnel-panel status"
echo "== готово: http://192.168.1.1:8080"
