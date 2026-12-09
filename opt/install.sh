#!/bin/sh
# Установка tunnel-panel + cloudflared в /opt на Keenetic с Entware.
#
#   ./install.sh [user@host] [port]
#   ./install.sh root@192.168.1.1 222
#
# Копирует бинарники и init-скрипт панели, создаёт каталоги, генерирует
# конфиг панели (пароль печатается один раз) и запускает её.
# Сертификат и туннель не создаются — это шаги после установки (см. README.md).
set -e
cd "$(dirname "$0")"

ROUTER=${1:-root@192.168.1.1}
PORT=${2:-222}
SSH="ssh -p $PORT -o StrictHostKeyChecking=no $ROUTER"
PANEL=/opt/home/tunnel-panel
CONF=/opt/etc/tunnel-panel/tunnel-panel.conf

push() {
	_src=$1; _dst=$2; _mode=${3:-644}
	$SSH "cat > '$_dst.new'" < "$_src"
	$SSH "chmod $_mode '$_dst.new' && mv '$_dst.new' '$_dst'"
}

echo "== каталоги"
$SSH "mkdir -p /opt/home /opt/etc/init.d /opt/etc/tunnel-panel/tunnels \
	/opt/etc/cloudflared/.cloudflared /opt/var/run /opt/var/log"

echo "== бинарники"
push opt/home/cloudflared  /opt/home/cloudflared  755
push opt/home/tunnel-panel /opt/home/tunnel-panel 755
if $SSH "[ -f /opt/home/README.md ]"; then
	echo "   /opt/home/README.md уже есть — не перезаписываю"
else
	push opt/home/README.md /opt/home/README.md 644
fi

echo "== init-скрипт панели"
push opt/etc/init.d/S50tunnel-panel /opt/etc/init.d/S50tunnel-panel 755

echo "== примеры конфигов (рабочие генерируются на месте)"
push opt/etc/tunnel-panel/tunnel-panel.conf.example /opt/etc/tunnel-panel/tunnel-panel.conf.example 644
push opt/etc/tunnel-panel/manifest.json.example /opt/etc/tunnel-panel/manifest.json.example 644
push opt/etc/cloudflared/config.yml.example /opt/etc/cloudflared/config.yml.example 644

echo "== конфиг панели (пароль печатается один раз, сохраните его)"
$SSH "$PANEL -config $CONF -init-config" || echo "   (конфиг уже существует — пропущено)"

echo "== запуск"
$SSH "/opt/etc/init.d/S50tunnel-panel restart"
sleep 2
$SSH "/opt/etc/init.d/S50tunnel-panel status" || true

cat <<EOF

Готово. Дальше:
  1) cert.pem (управление зоной Cloudflare):
       ssh -p $PORT $ROUTER 'HOME=/opt/etc/cloudflared /opt/home/cloudflared tunnel login'
       откройте URL из вывода в браузере, затем:
       ssh -p $PORT $ROUTER 'cp /opt/etc/cloudflared/.cloudflared/cert.pem /opt/etc/cloudflared/cert.pem && chmod 600 /opt/etc/cloudflared/cert.pem'
  2) панель: http://192.168.1.1:8080 — войдите паролем из вывода выше,
     создайте туннель (имя, hostname, http://LAN-IP:порт).
  3) проверка: http(s)://<hostname> должен открыть целевой сервис.
EOF
