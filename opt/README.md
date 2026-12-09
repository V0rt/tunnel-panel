# tunnel-panel — дистрибутив для `/opt`

Готовая к переносу раскладка рабочей установки на Keenetic (Entware, MIPS little-endian):
бинарники, init-скрипты, шаблоны конфигов. Всё, что специфично для аккаунта Cloudflare,
намеренно вырезано.

## Что внутри

| Путь | Что |
|---|---|
| `opt/home/cloudflared` | cloudflared 2026.12.0 (mipsle) |
| `opt/home/tunnel-panel` | панель (статистический Go-бинарник, UI внутри) |
| `opt/home/README.md` | документация панели |
| `opt/home/S99cloudflared` | легаси-скрипт старой схемы (для справки) |
| `opt/etc/init.d/S50tunnel-panel` | запуск панели через `rc.unslung` |
| `opt/etc/init.d/S99cloudflared-<name>` | пример сгенерированного скрипта туннеля |
| `opt/etc/tunnel-panel/tunnel-panel.conf.example` | конфиг панели, без `password_hash` |
| `opt/etc/tunnel-panel/manifest.json.example` | реестр туннелей, плейсхолдеры |
| `opt/etc/tunnel-panel/tunnels/example/config.yml.example` | пример cloudflared-конфига |
| `opt/etc/cloudflared/config.yml.example` | легаси-конфиг одиночного туннеля |
| `opt/install.sh` | установка по ssh |

Рабочие `tunnel-panel.conf`, `manifest.json`, `tunnels/*/config.yml` и
`S99cloudflared-<name>` панель создаёт сама — в комплект они не входят.

## Чего здесь нет (и почему)

- `cert.pem` — даёт управление **всеми** туннелями аккаунта Cloudflare;
- `.cloudflared/<uuid>.json` — credentials конкретного туннеля;
- `password_hash` панели — у каждой установки свой пароль;
- реальный `manifest.json` — приватные UUID/hostname’ы.

Секреты получаются на месте: `cloudflared tunnel login`, затем создание туннеля в UI.

## Установка

На роутере уже должен быть Entware на `/opt` (USB-накопитель), ~40 МБ свободного места
и не занятый порт 8080.

```sh
cd opt
./install.sh root@192.168.1.1 222
```

Скрипт кладёт файлы, генерирует `tunnel-panel.conf` (пароль печатает один раз) и
запускает панель. Затем:

1. сертификат зоны:
   ```sh
   ssh -p 222 root@192.168.1.1 'HOME=/opt/etc/cloudflared /opt/home/cloudflared tunnel login'
   # открыть URL, выбрать зону, затем:
   ssh -p 222 root@192.168.1.1 'cp /opt/etc/cloudflared/.cloudflared/cert.pem /opt/etc/cloudflared/cert.pem && chmod 600 /opt/etc/cloudflared/cert.pem'
   ```
2. `http://192.168.1.1:8080` → вход паролем → «создать туннель» (имя, hostname, `http://LAN-IP:порт`);
3. открыть `https://<hostname>` и убедиться, что сервис отвечает.

Панель при старте поднимает туннели с `autostart: true` из манифеста.

## Проверка целостности

```sh
cd opt && sha256sum -c SHA256SUMS
```

## Эксплуатация

- логи: `/opt/var/log/tunnel-panel.log`, `/opt/var/log/cloudflared-<name>.log` (ротации нет);
- pid-файлы: `/opt/var/run/*.pid`;
- панель: `/opt/etc/init.d/S50tunnel-panel {start|stop|restart|status}`;
- туннель: `/opt/etc/init.d/S99cloudflared-<name> {start|stop|restart|status}`;
- обновить бинарники — `deploy.sh` из корня репозитория (собирает и выкатывает).

## Безопасность

Панель слушает LAN и управляет туннелями; если публиковать её через туннель, она
оказывается в интернете — пароль должен быть сильным, TLS даёт Cloudflare.
`cert.pem` и credentials — `chmod 600`, из резервных копий и репозиториев исключать.
