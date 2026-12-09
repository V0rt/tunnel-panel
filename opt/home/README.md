# Cloudflared: туннель через роутер (локальный конфиг)

Публичный `https://<hostname>` прокинут на `http://<LAN-IP>:<port>` (целевой сервис в LAN).
Зона обслуживается Cloudflare, туннель локально-менеджед: UUID зарегистрирован в облаке,
все правила — в config.yml туннеля. Повседневное управление — веб-панель на роутере
(см. ниже), файлы трогать не нужно.

## Панель туннелей

    http://192.168.1.1:8080

Пароль хранится в /opt/etc/tunnel-panel/tunnel-panel.conf (pbkdf2), меняется на странице
кнопкой «Сменить пароль». Доступ только из локальной сети; сессии в памяти, после
рестарта панели нужно войти заново.

Из панели: старт/стоп/рестарт туннеля, просмотр лога, создание нового туннеля
(имя + hostname + сервис — credentials и DNS-запись создаются сами), правка ingress-правил,
переключатель автозапуска. Всё, что делает панель, лежит в манифесте
/opt/etc/tunnel-panel/manifest.json — он источник истины; config.yml туннелей и
init-скрипты генерируются из него при каждом изменении.

## Что где лежит

- /opt/home/cloudflared                        — бинарь cloudflared 2026.12.0
- /opt/home/tunnel-panel                       — бинарь панели (Go, mipsle); UI зашит в бинарь
- /opt/etc/init.d/S50tunnel-panel              — автозапуск панели (rc.unslung)
- /opt/etc/tunnel-panel/tunnel-panel.conf      — пароль-хеш и настройки панели
- /opt/etc/tunnel-panel/manifest.json          — туннели: UUID, credentials, ingress, автозапуск
- /opt/etc/tunnel-panel/tunnels/<name>/config.yml — конфиг туннеля (генерируется панелью)
- /opt/etc/init.d/S99cloudflared-<name>        — init-скрипт туннеля (генерируется панелью);
                                                 без него автозапуск туннеля выключен
- /opt/etc/cloudflared/.cloudflared/<uuid>.json — credentials (TunnelID, TunnelSecret); не трогать
- /opt/etc/cloudflared/cert.pem                — origin-сертификат для команд управления (create/route dns/cleanup)
- /opt/var/run/cloudflared-<name>.pid          — pidfile туннеля
- /opt/var/log/cloudflared-<name>.log          — лог туннеля; растёт без ротации — раз в месяцы обрезать

Старые файлы на случай отката: /opt/home/S99cloudflared и /opt/etc/cloudflared/config.yml
(ручной режим без панели). Симлинк /opt/etc/init.d/S99cloudflared удалить — иначе туннель
поднимался бы дважды.

## Получение сертификата и туннеля (новая установка)

    HOME=/opt/etc/cloudflared /opt/home/cloudflared tunnel login
    # открыть URL в браузере, выбрать зону
    cp /opt/etc/cloudflared/.cloudflared/cert.pem /opt/etc/cloudflared/cert.pem
    chmod 600 /opt/etc/cloudflared/cert.pem

Дальше туннель создаётся в панели (имя, hostname, `http://LAN-IP:порт`).

## Администрирование

Обычно — только через панель. Если панель недоступна:

    /opt/etc/init.d/S50tunnel-panel status|start|stop|restart
    /opt/etc/init.d/S99cloudflared-<name> status|start|stop|restart

Проверка живости:

    tail /opt/var/log/cloudflared-<name>.log        # ждать 4x "Registered tunnel connection"
    curl -s https://<hostname>/                     # с любой машины, включая вне локалки

Обновление панели — с рабочей машины, из репозитория:

    ./deploy.sh            # сборка mipsle, копирование на роутер, рестарт панели
    ./deploy.sh --migrate  # то же + перегенерировать манифест из текущих config.yml
                           #   (перезаписывает manifest.json — только осознанно)

Пересборка конфигов из манифеста (если правили манифест руками):

    /opt/home/tunnel-panel -sync

Команды управления туннелями (create, route dns, cleanup) вручную — из /opt/home,
с origin-сертификатом (иначе бинарь их не принимает):

    cd /opt/home
    TUNNEL_ORIGIN_CERT=/opt/etc/cloudflared/cert.pem HOME=/opt/etc/cloudflared \
      ./cloudflared tunnel route dns <name> app.example.com

CNAME уйдёт в зону на <uuid>.cfargotunnel.com.

## Грабли (уже учтены — не ломать)

- В busybox нет nohup/setsid: запуск через субшелл с trap HUP.
- Менеджмент-команды cloudflared требуют TUNNEL_ORIGIN_CERT и HOME=/opt/etc/cloudflared;
  credentials создаются в $HOME/.cloudflared — не переносить.
- status сверяет путь config.yml в /proc/PID/cmdline — защита от stale pidfile.
- pidfile пишется с задержкой ~5 с: статус панели дополнительно ищет процесс по /proc.
- НЕ запускать «tunnel run --token»: это remote-режим, игнорирует config.yml.
- Лог не ротируется.
