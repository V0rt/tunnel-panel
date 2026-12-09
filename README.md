# tunnel-panel

Веб-панель управления Cloudflare-туннелями на роутере Keenetic (Entware, MIPS).
Один статический Go-бинарник: UI встроен через `embed`, без внешних зависимостей и CDN.

Панель: `http://<router-ip>:8080`, только локальная сеть — сама в интернет не публикуется.
По HTTP пароль и cookie видны тому, кто слушает Wi-Fi/LAN; для полной защиты не выставляйте
панель через туннель, а при необходимости дайте ей HTTPS (тогда cookie станет `Secure`).

![Панель после входа: два туннеля, один запущен](docs/panel.png)

## Что умеет

- список туннелей: состояние, pid, uptime, число соединений с edge, ingress-правила;
- старт / стоп / рестарт каждого туннеля (через сгенерированный init-скрипт);
- редактор правил `hostname → service`: перегенерация `config.yml`, `cloudflared tunnel route dns`, рестарт;
- создание нового туннеля из UI: `cloudflared tunnel create` → credentials → DNS → запуск;
  маршруты можно не задавать — туннель будет отвечать 404, пока правила не добавлены;
- autostart: скрипт туннеля лежит (или не лежит) в `/opt/etc/init.d`; переключатель
  честно создаёт и удаляет его, включая режим `-sync`;
- хвост лога каждого туннеля, смена пароля панели;
- пароль: pbkdf2-sha256 (210k), cookie-сессия HttpOnly+SameSite=Strict, CSRF-токен на все
  POST (включая выход), лимит попыток входа; смена пароля требует текущий и завершает
  остальные сессии.

## Раскладка на роутере

| Путь | Что |
|---|---|
| `/opt/home/tunnel-panel` | бинарник панели (UI внутри) |
| `/opt/home/cloudflared` | бинарник cloudflared (mipsle, сборка [Le-Maxime/cloudflared](https://github.com/Le-Maxime/cloudflared), Apache-2.0) |
| `/opt/etc/init.d/S50tunnel-panel` | запуск панели (rc.unslung) |
| `/opt/etc/tunnel-panel/tunnel-panel.conf` | конфиг панели, chmod 600 |
| `/opt/etc/tunnel-panel/manifest.json` | реестр туннелей (источник истины) |
| `/opt/etc/tunnel-panel/tunnels/<name>/config.yml` | cloudflared-конфиг туннеля (генерируется из манифеста) |
| `/opt/etc/tunnel-panel/tunnels/<name>/run.sh` | скрипт start/stop/restart туннеля (генерируется всегда) |
| `/opt/etc/init.d/S99cloudflared-<name>` | загрузочная обёртка, только при `autostart: true` |
| `/opt/etc/cloudflared/cert.pem` | origin-сертификат для management-команд |
| `/opt/etc/cloudflared/.cloudflared/<uuid>.json` | credentials туннеля (генерируются при создании) |
| `/opt/var/run/*.pid`, `/opt/var/log/*.log` | pid-файлы и логи |

`config.yml`, init-скрипты и credentials руками не редактируются — панель пересобирает их из
манифеста. Манифест править руками можно, после правки — `/opt/home/tunnel-panel -sync`.

## Сторонние компоненты

`opt/home/cloudflared` — не наш код: это сборка [cloudflare/cloudflared](https://github.com/cloudflare/cloudflared)
(Apache-2.0) для `linux/mipsle`, взятая из [Le-Maxime/cloudflared](https://github.com/Le-Maxime/cloudflared),
версия `2026.12.0`, sha256 сверена с релизом. Подробности и лицензия — [`NOTICE.md`](NOTICE.md)
и [`LICENSES/Apache-2.0.txt`](LICENSES/Apache-2.0.txt).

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
| `session_ttl_hours` | время жизни сессии, по умолчанию 12; `0` игнорируется |
| `cookie_secure` | Secure-флаг cookie; по умолчанию `false`, включается сам при доступе по HTTPS |

## Манифест

`/opt/etc/tunnel-panel/manifest.json` — источник истины; `config.yml` туннелей и
init-скрипты генерируются из него при каждом изменении.

```json
{"version":1,"tunnels":[{"name":"example","uuid":"00000000-0000-0000-0000-000000000000","credentials":"/opt/etc/cloudflared/.cloudflared/00000000-0000-0000-0000-000000000000.json","ingress":[{"hostname":"app.example.com","service":"http://192.168.1.50:8080"}],"autostart":true,"created_at":"2026-01-01T00:00:00Z"}]}
```

- `name` — `[a-z0-9][a-z0-9-]{0,30}`, имя туннеля и init-скрипта;
- `uuid` и `credentials` — выдаёт `cloudflared tunnel create`;
- `ingress` — правила `hostname → service`; `service` — `http(s)://`, `tcp://`, `ssh://` или `rdp://`;
- `autostart` — поднимать при загрузке роутера: `rc.unslung` запускает `S99cloudflared-<name>`.

Полный шаблон — `opt/etc/tunnel-panel/manifest.json.example`.

## Сборка, дистрибутив, выкатка

| Путь | Что |
|---|---|
| `*.go`, `web/`, `go.mod` | исходники панели |
| `opt/` | дистрибутив: раскладка `/opt` для установки |
| `build.sh` | сборка mipsle, `opt/SHA256SUMS`, архив `dist/*.tar.gz` |
| `deploy.sh` | `build.sh` + выкатка на роутер (бинарник и init-скрипт сверяются по sha256), sync, restart |
| `opt/install.sh` | установка на чистый роутер |

```sh
./build.sh                              # панель → opt/home, суммы, архив
./deploy.sh                             # сборка + push + sync + restart
ROUTER=root@192.168.1.1 PORT=222 ./deploy.sh
./opt/install.sh root@<router-ip> 222   # установка с нуля
```

Тесты (на рабочей машине, без роутера):

```sh
GOTOOLCHAIN=go1.27.4 go test ./...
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
`POST /api/tunnel/ingress {name,ingress:[{hostname,service}]}` (пустой список допустим),
`POST /api/tunnel/create {name,hostname,service}` (hostname и service — вместе или оба пусты),
`POST /api/password {current_password,password}`, `POST /logout`.
Все POST требуют `X-CSRF-Token` (значение `csrf` из state) и cookie-сессию; ошибки — `{"error":…}`.
`/api/tunnel/ingress` маршрутизирует только новые hostname и перезапускает туннель; неудачи DNS
и рестарта возвращаются в `warnings`, а не откатывают уже сохранённые правила.
Команды cloudflared идут с `HOME=/opt/etc/cloudflared` и `TUNNEL_ORIGIN_CERT=/opt/etc/cloudflared/cert.pem`.

## Проверка

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://<router-ip>:8080/           # 303 → /login
curl -s -o /dev/null -w '%{http_code}\n' http://<router-ip>:8080/api/state  # 401 без cookie
curl -sI https://<hostname>/ | head -1                                      # 200 через туннель
ssh -p 222 root@<router-ip> '/opt/etc/init.d/S50tunnel-panel status; /opt/etc/tunnel-panel/tunnels/<name>/run.sh status'
```

## Особенности работы

- pid-файл пишется с задержкой ~5 с, поэтому start/stop/status в `run.sh`, как и панель,
  ищут процесс по `/proc/*/cmdline` (совпадение пути к `config.yml`) и не зависят от pid-файла:
  повторный старт в это окно не даёт второго cloudflared;
- лог cloudflared обрезается в `.log.1` при старте, если вырос больше 4 МБ (во время работы
  cloudflared не умеет ротировать свой лог); панель читает только прирост файла (не более 1 МБ
  за опрос) и кэширует счётчик соединений по размеру;
- создание туннеля сериализовано, а если туннель создан в Cloudflare, но не записан в манифест,
  панель пытается удалить его там же (`cloudflared tunnel delete -f <uuid>`), чтобы не оставлять сироту;
- start/stop/restart, сохранение маршрутов и переключатель autostart одного туннеля выполняются
  по одному (per-name мьютекс), поэтому двойной клик или две вкладки не дают двух процессов;
- в busybox нет `nohup`/`setsid`: запуск через субшелл с `trap HUP`;
- management-команды cloudflared требуют `TUNNEL_ORIGIN_CERT` и `HOME=/opt/etc/cloudflared`;
- режим `tunnel run --token` не используется: он игнорирует `config.yml` (remote-managed).
