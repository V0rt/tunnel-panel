# tunnel-panel

Веб-панель управления Cloudflare-туннелями на роутере Keenetic (Entware, MIPS).
Один статический Go-бинарник, UI встроен через `embed`, без внешних зависимостей и CDN.

Роутер: `http://192.168.1.1:8080` (только LAN, публично не публикуется).

## Что умеет

- список туннелей: состояние, pid, uptime, число соединений с edge (по логу), ingress-правила;
- старт / стоп / рестарт каждого туннеля (через сгенерированный init-скрипт);
- редактор правил `hostname → service`: перегенерация `config.yml`, `cloudflared tunnel route dns`, рестарт;
- создание нового туннеля из UI: `cloudflared tunnel create` → credentials → DNS → запуск;
- autostart: скрипт туннеля лежит (или не лежит) в `/opt/etc/init.d`;
- хвост лога каждого туннеля, смена пароля панели;
- пароль: pbkdf2-sha256 (210k), cookie-сессия HttpOnly+SameSite=Strict, CSRF-токен на все POST, лимит попыток входа.

## Раскладка на роутере

| Путь | Что |
|---|---|
| `/opt/home/tunnel-panel` | бинарник |
| `/opt/etc/init.d/S50tunnel-panel` | запуск панели (rc.unslung) |
| `/opt/etc/tunnel-panel/tunnel-panel.conf` | конфиг панели (пароль, пути), chmod 600 |
| `/opt/etc/tunnel-panel/manifest.json` | реестр туннелей (источник истины) |
| `/opt/etc/tunnel-panel/tunnels/<name>/config.yml` | cloudflared-конфиг туннеля (генерируется, руками не править) |
| `/opt/etc/init.d/S99cloudflared-<name>` | init-скрипт туннеля (генерируется) |
| `/opt/var/run/cloudflared-<name>.pid`, `tunnel-panel.pid` | pid-файлы |
| `/opt/var/log/cloudflared-<name>.log`, `tunnel-panel.log` | логи, `tunnel-panel-boot.log` — stderr при старте |
| `/opt/etc/cloudflared/{cert.pem,.cloudflared/<uuid>.json}` | origin cert и credentials (общие) |

`manifest.json`:

```json
{"version":1,"tunnels":[{"name":"example","uuid":"00000000-…","credentials":"/opt/etc/cloudflared/.cloudflared/00000000-….json","ingress":[{"hostname":"app.example.com","service":"http://192.168.1.50:8080"}],"autostart":true}]}
```

## Сборка и выкатка

```sh
./deploy.sh            # сборка mipsle, push, sync, restart
./deploy.sh --migrate  # + установить манифест example (однократно, из старой схемы)
```

Тулчейн: `GOTOOLCHAIN=go1.27.4` — Go 1.26 собирает mipsle-бинарник, который падает на этом ядре
(`futexwakeup … returned -89`, ENOSYS у рантайма). Сборка в `deploy.sh` уже фиксирует версию.

`scp` на роутере не работает (нет sftp-server) — файлы передаются `ssh 'cat > …'`.

## Дистрибутив для `/opt`

`opt/` — готовая к переносу раскладка: бинарники `cloudflared`/`tunnel-panel`, init-скрипты,
шаблоны конфигов и установщик. Секреты аккаунта (`cert.pem`, credentials `*.json`),
хеш пароля панели и рабочий манифест в комплект не входят — они создаются на месте.

```sh
cd opt
./install.sh root@192.168.1.1 222   # кладёт файлы, генерирует конфиг, запускает панель
sha256sum -c SHA256SUMS             # проверка целостности
```

Дальше: `cloudflared tunnel login` (получить `cert.pem`), затем туннель создаётся в панели.
Подробности — `opt/README.md`. Архив для передачи: `dist/tunnel-panel-opt-<дата>.tar.gz`.

## API

`GET /api/state` → `{cloudflared:{version}, csrf, tunnels:[{name,uuid,running,pid,uptime_sec,conns,autostart,ingress,last_log}]}`
`POST /api/tunnel/start|stop|restart {name}`, `POST /api/tunnel/autostart {name,autostart}`,
`POST /api/tunnel/ingress {name,ingress:[{hostname,service}]}`, `POST /api/tunnel/create {name,hostname,service}`,
`POST /api/password {password}`, `GET /api/log?name=&lines=`.
Все POST требуют заголовок `X-CSRF-Token` (значение `csrf` из state), cookie-сессию и отвечают `{"error":…}` при ошибке.
Управляющие команды cloudflared идут с `HOME=/opt/etc/cloudflared` и `TUNNEL_ORIGIN_CERT=/opt/etc/cloudflared/cert.pem`.

## Проверка

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://192.168.1.1:8080/          # 303 → /login
curl -s -o /dev/null -w '%{http_code}\n' http://192.168.1.1:8080/api/state # 401 без cookie
curl -sI https://app.example.com/ | head -1                              # 200 через туннель
ssh -p 222 root@192.168.1.1 '/opt/etc/init.d/S50tunnel-panel status; /opt/etc/init.d/S99cloudflared-<name> status'
```

## Откат

Старая схема жива: `/opt/home/S99cloudflared` и `/opt/etc/cloudflared/config.yml` не удалены.
Откат: `/opt/etc/init.d/S50tunnel-panel stop`, `/opt/etc/init.d/S99cloudflared-<name> stop`,
`ln -s /opt/home/S99cloudflared /opt/etc/init.d/S99cloudflared`, `/opt/etc/init.d/S99cloudflared start`.
