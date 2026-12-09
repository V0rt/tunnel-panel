# tunnel-panel

Веб-панель управления Cloudflare-туннелями на роутере Keenetic (Entware, MIPS).
Один статический Go-бинарник: UI встроен через `embed`, без внешних зависимостей и CDN.

Панель: `http://<router-ip>:8080`, только локальная сеть — сама в интернет не публикуется.

## Что умеет

- список туннелей: состояние, pid, uptime, число соединений с edge, ingress-правила;
- старт / стоп / рестарт каждого туннеля (через сгенерированный init-скрипт);
- редактор правил `hostname → service`: перегенерация `config.yml`, `cloudflared tunnel route dns`, рестарт;
- создание нового туннеля из UI: `cloudflared tunnel create` → credentials → DNS → запуск;
- autostart: скрипт туннеля лежит (или не лежит) в `/opt/etc/init.d`;
- хвост лога каждого туннеля, смена пароля панели;
- пароль: pbkdf2-sha256 (210k), cookie-сессия HttpOnly+SameSite=Strict, CSRF-токен на все POST, лимит попыток входа.

## Раскладка на роутере

| Путь | Что |
|---|---|
| `/opt/home/tunnel-panel` | бинарник панели (UI внутри) |
| `/opt/home/cloudflared` | бинарник cloudflared (mipsle) |
| `/opt/etc/init.d/S50tunnel-panel` | запуск панели (rc.unslung) |
| `/opt/etc/tunnel-panel/tunnel-panel.conf` | конфиг панели, chmod 600 |
| `/opt/etc/tunnel-panel/manifest.json` | реестр туннелей (источник истины) |
| `/opt/etc/tunnel-panel/tunnels/<name>/config.yml` | cloudflared-конфиг туннеля (генерируется из манифеста) |
| `/opt/etc/init.d/S99cloudflared-<name>` | init-скрипт туннеля (генерируется) |
| `/opt/etc/cloudflared/cert.pem` | origin-сертификат для management-команд |
| `/opt/etc/cloudflared/.cloudflared/<uuid>.json` | credentials туннеля (генерируются при создании) |
| `/opt/var/run/*.pid`, `/opt/var/log/*.log` | pid-файлы и логи |

`config.yml`, init-скрипты и credentials руками не редактируются — панель пересобирает их из
манифеста. Манифест править руками можно, после правки — `/opt/home/tunnel-panel -sync`.

## Конфиг панели

`/opt/etc/tunnel-panel/tunnel-panel.conf`, формат `ключ=значение`, chmod 600.
Создаётся командой `-init-config`, пароль печатается один раз:

```sh
/opt/home/tunnel-panel -config /opt/etc/tunnel-panel/tunnel-panel.conf -init-config
```

| Ключ | Смысл |
|---|---|
| `addr` | адрес панели, по умолчанию `192.168.1.1:8080` |
| `password_hash` | pbkdf2-sha256 хеш пароля |
| `cloudflared` | путь к cloudflared, `/opt/home/cloudflared` |
| `home` | `HOME` для cloudflared, `/opt/etc/cloudflared` |
| `origin_cert` | путь к `cert.pem` |
| `state_dir` | каталог манифеста и конфигов туннелей |
| `pid_dir`, `log_dir` | pid-файлы и логи |
| `init_dir` | каталог init-скриптов (`/opt/etc/init.d`) |
| `session_ttl_hours` | время жизни сессии, по умолчанию 12 |

## Манифест

`/opt/etc/tunnel-panel/manifest.json` — источник истины; `config.yml` туннелей и
init-скрипты генерируются из него при каждом изменении.

```json
{"version":1,"tunnels":[{"name":"example","uuid":"00000000-0000-0000-0000-000000000000","credentials":"/opt/etc/cloudflared/.cloudflared/00000000-0000-0000-0000-000000000000.json","ingress":[{"hostname":"app.example.com","service":"http://192.168.1.50:8080"}],"autostart":true,"created_at":"2026-01-01T00:00:00Z"}]}
```

- `name` — `[a-z0-9][a-z0-9-]{0,30}`, имя туннеля и init-скрипта;
- `uuid` и `credentials` — выдаёт `cloudflared tunnel create`;
- `ingress` — правила `hostname → service`; `service` — `http(s)://`, `tcp://`, `ssh://` или `rdp://`;
- `autostart` — поднимать при старте панели (скрипт `S99cloudflared-<name>`).

Полный шаблон — `opt/etc/tunnel-panel/manifest.json.example`.

## Сборка, дистрибутив, выкатка

| Путь | Что |
|---|---|
| `*.go`, `web/`, `go.mod` | исходники панели |
| `opt/` | дистрибутив: раскладка `/opt` для установки |
| `build.sh` | сборка mipsle, `opt/SHA256SUMS`, архив `dist/*.tar.gz` |
| `deploy.sh` | `build.sh` + выкатка на роутер, sync, restart |
| `opt/install.sh` | установка на чистый роутер |

```sh
./build.sh                              # панель → opt/home, суммы, архив
./deploy.sh                             # сборка + push + sync + restart
ROUTER=root@192.168.1.1 PORT=222 ./deploy.sh
./opt/install.sh root@<router-ip> 222   # установка с нуля
```

Тулчейн: `GOTOOLCHAIN=go1.27.4` — Go 1.26 собирает mipsle-бинарник, который падает на этом ядре
(`futexwakeup … returned -89`, ENOSYS у рантайма). Версия зафиксирована в `build.sh`;
`-trimpath -buildvcs=false` делает сборку воспроизводимой.

`scp` на роутере не работает (нет sftp-server) — файлы передаются `ssh 'cat > …'`.

`cert.pem` в дистрибутив не входит: он привязан к аккаунту Cloudflare и получается
на роутере через консоль — `cloudflared tunnel login` (порядок в `opt/README.md`).

## API

`GET /api/state` → `{cloudflared:{version}, csrf, tunnels:[{name,uuid,running,pid,uptime_sec,conns,autostart,ingress,last_log}]}`
`GET /api/log?name=&lines=`, `POST /api/tunnel/start|stop|restart {name}`, `POST /api/tunnel/autostart {name,autostart}`,
`POST /api/tunnel/ingress {name,ingress:[{hostname,service}]}`, `POST /api/tunnel/create {name,hostname,service}`,
`POST /api/password {password}`.
Все POST требуют `X-CSRF-Token` (значение `csrf` из state) и cookie-сессию; ошибки — `{"error":…}`.
Команды cloudflared идут с `HOME=/opt/etc/cloudflared` и `TUNNEL_ORIGIN_CERT=/opt/etc/cloudflared/cert.pem`.

## Проверка

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://<router-ip>:8080/           # 303 → /login
curl -s -o /dev/null -w '%{http_code}\n' http://<router-ip>:8080/api/state  # 401 без cookie
curl -sI https://<hostname>/ | head -1                                      # 200 через туннель
ssh -p 222 root@<router-ip> '/opt/etc/init.d/S50tunnel-panel status; /opt/etc/init.d/S99cloudflared-<name> status'
```

## Особенности работы

- pid-файл пишется с задержкой ~5 с; панель дополнительно сверяет процесс по `/proc`;
- лог cloudflared не ротируется — обрезать вручную;
- в busybox нет `nohup`/`setsid`: запуск через субшелл с `trap HUP`;
- management-команды cloudflared требуют `TUNNEL_ORIGIN_CERT` и `HOME=/opt/etc/cloudflared`;
- режим `tunnel run --token` не используется: он игнорирует `config.yml` (remote-managed).
