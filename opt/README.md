# tunnel-panel — дистрибутив для `/opt`

Раскладка рабочей установки на Keenetic (Entware, MIPS little-endian): бинарники,
init-скрипты, шаблоны конфигов и установщик. Это канон: всё, что создаётся при работе,
помечено ниже как «генерируется» и в комплект не входит.

## Содержимое

| Путь | Что |
|---|---|
| `home/cloudflared` | cloudflared 2026.12.0 (mipsle) |
| `home/tunnel-panel` | панель (статический Go-бинарник, UI внутри) |
| `home/README.md` | эксплуатационная инструкция |
| `etc/init.d/S50tunnel-panel` | запуск панели через `rc.unslung` |
| `etc/tunnel-panel/tunnel-panel.conf.example` | конфиг панели, без `password_hash` |
| `etc/tunnel-panel/manifest.json.example` | реестр туннелей, плейсхолдеры |
| `etc/cloudflared/.cloudflared/README` | как получить `cert.pem` |
| `var/run/`, `var/log/` | пустые каталоги под pid-файлы и логи |
| `install.sh` | установка по ssh |
| `SHA256SUMS` | контрольные суммы |

## Куда это ложится на роутере

| Путь | Кто создаёт |
|---|---|
| `/opt/home/{cloudflared,tunnel-panel}` | `install.sh` |
| `/opt/etc/init.d/S50tunnel-panel` | `install.sh` |
| `/opt/etc/tunnel-panel/tunnel-panel.conf` | `install.sh` (`-init-config`, chmod 600) |
| `/opt/etc/cloudflared/cert.pem` | вручную: `cloudflared tunnel login` → `cp`, chmod 600 |
| `/opt/etc/cloudflared/.cloudflared/<uuid>.json` | панель при создании туннеля |
| `/opt/etc/tunnel-panel/manifest.json` | панель (реестр туннелей) |
| `/opt/etc/tunnel-panel/tunnels/<name>/config.yml` | панель (генерируется из манифеста) |
| `/opt/etc/init.d/S99cloudflared-<name>` | панель (автозапуск конкретного туннеля) |
| `/opt/var/run/*.pid`, `/opt/var/log/*.log` | панель и cloudflared |

## cert.pem: получается на роутере через консоль

Сертификат привязан к аккаунту Cloudflare, поэтому в сборке его нет и переносить его
между роутерами не нужно: он выдаётся интерактивной командой на месте.

```sh
ssh -p 222 root@192.168.1.1
export HOME=/opt/etc/cloudflared
/opt/home/cloudflared tunnel login
```

Команда печатает URL вида `https://dash.cloudflare.com/argotunnel?...`. Откройте его
в браузере и выберите зону — `cert.pem` появится в `$HOME/.cloudflared/`. Панель ждёт
его по пути `/opt/etc/cloudflared/cert.pem` (ключ `origin_cert` в конфиге), поэтому:

```sh
cp /opt/etc/cloudflared/.cloudflared/cert.pem /opt/etc/cloudflared/cert.pem
chmod 600 /opt/etc/cloudflared/cert.pem
```

Нужен он только для management-команд (`tunnel create`, `route dns`), которые панель
выполняет от вашего имени; для запуска туннеля достаточно credentials в
`.cloudflared/<uuid>.json`. Срок — 10 лет, отзывается удалением API-токена
Cloudflare Tunnel в дашборде.

## Чего здесь нет (и почему)

- `cert.pem` — выдаётся на роутере через `cloudflared tunnel login` (см. выше): даёт
  управление **всеми** туннелями аккаунта, поэтому не хранится в сборке;
- `.cloudflared/<uuid>.json` — credentials конкретного туннеля;
- `password_hash` панели — у каждой установки свой пароль;
- `manifest.json`, `tunnels/*/config.yml`, `S99cloudflared-*` — генерируются панелью;
- легаси-схема одиночного туннеля (`S99cloudflared`, `etc/cloudflared/config.yml`) —
  осталась на рабочих роутерах только для отката, в канон не входит.

## Установка

Нужен Entware на `/opt` (USB), ~40 МБ свободного места и незанятый порт 8080.

```sh
cd opt
./install.sh root@192.168.1.1 222
```

Скрипт кладёт файлы, генерирует `tunnel-panel.conf` (пароль печатает один раз) и
запускает панель. Затем:

1. получить `cert.pem` через консоль — раздел выше;
2. `http://192.168.1.1:8080` → вход паролем → «создать туннель» (имя, hostname, `http://LAN-IP:порт`);
3. открыть `https://<hostname>` и убедиться, что сервис отвечает.

Панель при старте поднимает туннели с `autostart: true` из манифеста.

## Сборка и проверка

```sh
./build.sh                    # пересобрать панель, обновить SHA256SUMS, dist/*.tar.gz
cd opt && sha256sum -c SHA256SUMS
```

`cloudflared` не собирается, а поставляется готовым (mipsle, версия зафиксирована в
`home/cloudflared`); `build.sh` проверяет его наличие.

## Эксплуатация

- логи: `/opt/var/log/tunnel-panel.log`, `/opt/var/log/cloudflared-<name>.log` (ротации нет);
- pid-файлы: `/opt/var/run/*.pid`;
- панель: `/opt/etc/init.d/S50tunnel-panel {start|stop|restart|status}`;
- туннель: `/opt/etc/init.d/S99cloudflared-<name> {start|stop|restart|status}`;
- обновление — `./deploy.sh` из корня репозитория.

## Безопасность

Панель слушает LAN и управляет туннелями; если публиковать её через туннель, она
оказывается в интернете — пароль должен быть сильным, TLS даёт Cloudflare.
`cert.pem` и credentials — `chmod 600`, из резервных копий и репозиториев исключать.
