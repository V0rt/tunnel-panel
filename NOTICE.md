# Сторонние компоненты

В репозитории лежат два готовых бинарника. Код самой панели — здесь же; `cloudflared`
собран не нами.

## cloudflared для mipsle — `opt/home/cloudflared`

- Исходный код: [cloudflare/cloudflared](https://github.com/cloudflare/cloudflared),
  лицензия Apache-2.0; полный текст — [`LICENSES/Apache-2.0.txt`](LICENSES/Apache-2.0.txt).
- Готовая сборка: [Le-Maxime/cloudflared](https://github.com/Le-Maxime/cloudflared) —
  сборка из тех же исходников без изменений под `linux/mipsle`
  (`GOMIPS=softfloat`, `-trimpath -ldflags="-s -w"`, Go 1.27.4).
- Использованная версия: `2026.12.0` (сборка от 2026-12-04), файл
  [`cloudflared-linux-mipsle`](https://github.com/Le-Maxime/cloudflared/releases/download/2026.12.0/cloudflared-linux-mipsle).
- SHA-256 совпадает с опубликованным в релизе:
  `7b512da5bc2bbf7e3c4b1ef1a5fb82bac939a37035ede58706ced77ad26a1b1f`.
- Вопросы по работе cloudflared — к upstream, по mipsle-сборке — к Le-Maxime/cloudflared.

## tunnel-panel — `opt/home/tunnel-panel`

Собственный бинарник: собирается из исходников этого репозитория командой `./build.sh`.
