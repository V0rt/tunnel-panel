# Cloudflared: туннели через роутер (локальный конфиг)

Публичный `https://<hostname>` прокинут на `http://<LAN-IP>:<port>` (целевой сервис в LAN).
Зона обслуживается Cloudflare, туннель локально-менеджед: UUID зарегистрирован в облаке,
все правила — в `config.yml` туннеля. Повседневное управление — веб-панель на роутере
(см. ниже), файлы трогать не нужно.

## Панель туннелей

    http://<router-ip>:8080

Пароль хранится в /opt/etc/tunnel-panel/tunnel-panel.conf (pbkdf2), меняется на странице
кнопкой «Сменить пароль» — для смены нужен текущий пароль, остальные сессии при этом
завершаются. Доступ только из локальной сети; сессии в памяти, после рестарта панели
нужно войти заново.

Из панели: старт/стоп/рестарт туннеля, просмотр лога, создание нового туннеля
(имя + hostname + сервис — credentials и DNS-запись создаются сами), правка ingress-правил,
переключатель автозапуска. Всё, что делает панель, лежит в манифесте
/opt/etc/tunnel-panel/manifest.json — он источник истины; config.yml туннелей и
init-скрипты генерируются из него при каждом изменении.

## Что где лежит

- /opt/home/cloudflared                        — бинарь cloudflared (mipsle; сборка Le-Maxime/cloudflared, Apache-2.0, см. NOTICE.md)
- /opt/home/tunnel-panel                       — бинарь панели (Go, mipsle); UI зашит в бинарь
- /opt/etc/init.d/S50tunnel-panel              — автозапуск панели (rc.unslung)
- /opt/etc/tunnel-panel/tunnel-panel.conf      — пароль-хеш и настройки панели
- /opt/etc/tunnel-panel/manifest.json          — туннели: UUID, credentials, ingress, автозапуск
- /opt/etc/tunnel-panel/tunnels/<name>/config.yml — конфиг туннеля (генерируется панелью)
- /opt/etc/init.d/S99cloudflared-<name>        — загрузочная обёртка (только при autostart; генерируется панелью);
- /opt/etc/tunnel-panel/tunnels/<name>/run.sh  — start/stop/restart туннеля (генерируется всегда);
                                                 без него автозапуск туннеля выключен
- /opt/etc/cloudflared/.cloudflared/<uuid>.json — credentials (TunnelID, TunnelSecret); не трогать
- /opt/etc/cloudflared/cert.pem                — origin-сертификат для команд управления (create/route dns/cleanup)
- /opt/var/run/cloudflared-<name>.pid          — pidfile туннеля
- /opt/var/log/cloudflared-<name>.log          — лог туннеля; при старте обрезается в .log.1, если больше 4 МБ

## Манифест

    {"version":1,"tunnels":[{"name":"example","uuid":"00000000-0000-0000-0000-000000000000","credentials":"/opt/etc/cloudflared/.cloudflared/00000000-0000-0000-0000-000000000000.json","ingress":[{"hostname":"app.example.com","service":"http://192.168.1.50:8080"}],"autostart":true,"created_at":"2026-01-01T00:00:00Z"}]}

Поля туннеля: `name` (имя туннеля и init-скрипта), `uuid`, `credentials`, `ingress`
(правила `hostname → service`, сервис — `http(s)://`, `tcp://`, `ssh://`, `rdp://`;
список может быть пустым — туннель отвечает 404, пока маршруты не добавлены),
`autostart`. Обычно манифест правит панель; после ручной правки — пересобрать конфиги
(панель проверит имена и правила при загрузке манифеста):

    /opt/home/tunnel-panel -sync

## Получение сертификата и туннеля (новая установка)

    HOME=/opt/etc/cloudflared /opt/home/cloudflared tunnel login
    # открыть URL в браузере, выбрать зону
    cp /opt/etc/cloudflared/.cloudflared/cert.pem /opt/etc/cloudflared/cert.pem
    chmod 600 /opt/etc/cloudflared/cert.pem

Дальше туннель создаётся в панели (имя, hostname, `http://LAN-IP:порт`).

## Администрирование

Обычно — только через панель. Если панель недоступна:

    /opt/etc/init.d/S50tunnel-panel status|start|stop|restart
    /opt/etc/tunnel-panel/tunnels/<name>/run.sh status|start|stop|restart

Проверка живости:

    tail /opt/var/log/cloudflared-<name>.log        # ждать 4x "Registered tunnel connection"
    curl -s https://<hostname>/                     # с любой машины, включая вне локалки

Обновление панели — с рабочей машины, из репозитория:

    ./deploy.sh            # сборка mipsle, копирование на роутер, sync, рестарт панели

Команды управления туннелями (create, route dns, cleanup) вручную — из /opt/home,
с origin-сертификатом (иначе бинарь их не принимает):

    cd /opt/home
    TUNNEL_ORIGIN_CERT=/opt/etc/cloudflared/cert.pem HOME=/opt/etc/cloudflared \
      ./cloudflared tunnel route dns <name> app.example.com

CNAME уйдёт в зону на <uuid>.cfargotunnel.com.

## Как устроено

- панель хранит туннели в манифесте и из него генерирует `config.yml`, `run.sh` и (при
  `autostart: true`) загрузочную обёртку `S99cloudflared-<name>`;
- запуск туннеля — `cloudflared tunnel --config … run <name>`; pid-файл в `/opt/var/run`;
- автозапуск — наличие init-скрипта: `rc.unslung` вызывает `S99cloudflared-<name> start`
  при загрузке; панель скрипт создаёт при `autostart: true` и удаляет иначе;
- статус сверяет путь `config.yml` в `/proc/<pid>/cmdline`, поэтому stale pidfile не врёт;
- сама панель туннели не запускает: при её рестарте уже работающие cloudflared не трогаются.

## Особенности

- В busybox нет nohup/setsid: запуск через субшелл с trap HUP.
- Менеджмент-команды cloudflared требуют TUNNEL_ORIGIN_CERT и HOME=/opt/etc/cloudflared;
  credentials создаются в $HOME/.cloudflared — не переносить между установками.
- pidfile пишется с задержкой ~5 с: статус панели дополнительно ищет процесс по /proc.
- Лог не ротируется.
