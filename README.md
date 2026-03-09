# MCProxy

Высокопроизводительный TCP/UDP прокси-сервер для Minecraft-инфраструктуры. Прозрачно проксирует трафик на бэкенд-серверы с мониторингом здоровья, сбором статистики и уведомлениями в Telegram.

## Возможности

- **TCP и UDP проксирование** с поддержкой нескольких серверов одновременно
- **Health check** — автоматическая проверка доступности бэкендов по TCP
- **Уведомления в Telegram** — алерты при падении/восстановлении серверов, ежемесячные отчёты по трафику
- **Статистика** — подсчёт байт (in/out) и соединений с ежечасным flush и персистенцией в JSON
- **Hot reload** — перезагрузка конфигурации без остановки (`SIGHUP`)
- **Лимит соединений** — настраиваемый `max_connections` на сервер
- **PROXY protocol v1** — проброс реального IP клиента на бэкенд (HAProxy-совместимый)
- **Graceful shutdown** — корректное завершение по `SIGINT`/`SIGTERM`

## Требования

- Go 1.23+

## Сборка

```bash
# Через make
make build        # бинарник в bin/mcproxy

# Напрямую
go build -o mcproxy ./cmd/mcproxy
```

## Конфигурация

Скопируйте пример и отредактируйте:

```bash
cp config.example.json config.json
```

```json
{
  "log_file": "/var/log/mcproxy.log",
  "stats_file": "/var/lib/mcproxy/stats.json",
  "telegram": {
    "enabled": false,
    "token": "YOUR_BOT_TOKEN",
    "chat_id": "YOUR_CHAT_ID"
  },
  "servers": [
    {
      "name": "MyServer",
      "port": 25565,
      "target": "192.168.1.100:25565",
      "tcp": true,
      "udp": true,
      "max_connections": 200,
      "health_check": true,
      "proxy_protocol": true
    }
  ]
}
```

| Поле | Описание |
|------|----------|
| `log_file` | Путь к лог-файлу (пусто — вывод в stderr) |
| `stats_file` | Путь к файлу статистики (по умолчанию `/var/lib/mcproxy/stats.json`) |
| `telegram.enabled` | Включить Telegram-уведомления |
| `telegram.token` | Токен бота из @BotFather |
| `telegram.chat_id` | ID чата для отправки сообщений |
| `servers[].name` | Уникальное имя сервера |
| `servers[].port` | Локальный порт для прослушивания |
| `servers[].target` | Адрес бэкенда (`host:port`) |
| `servers[].tcp` / `udp` | Включить TCP/UDP проксирование |
| `servers[].max_connections` | Лимит одновременных TCP-соединений (0 — без лимита) |
| `servers[].health_check` | Включить проверку доступности бэкенда |
| `servers[].proxy_protocol` | Отправлять PROXY protocol v1 header с реальным IP клиента |

## Запуск

```bash
# С конфигом по умолчанию (config.json)
./mcproxy

# С указанием пути к конфигу
./mcproxy -config /etc/mcproxy/config.json

# Через make
make run
```

## Сигналы

| Сигнал | Действие |
|--------|----------|
| `SIGINT` / `SIGTERM` | Graceful shutdown |
| `SIGHUP` | Перезагрузка конфигурации без остановки |

```bash
# Reload конфига
kill -HUP $(pidof mcproxy)
```

## Systemd

```ini
# /etc/systemd/system/mcproxy.service
[Unit]
Description=MCProxy
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/mcproxy -config /etc/mcproxy/config.json
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable --now mcproxy
sudo systemctl reload mcproxy    # hot reload
```

## Docker

```bash
docker build -t mcproxy .

docker run -d \
  -v ./config.json:/etc/mcproxy/config.json:ro \
  -v mcproxy-stats:/var/lib/mcproxy \
  --network host \
  --name mcproxy \
  mcproxy
```

## Статистика

Статистика сохраняется в файл `stats_file` (по умолчанию `/var/lib/mcproxy/stats.json`) и включает:

- Байты входящие/исходящие за каждый месяц (TCP и UDP)
- Количество соединений
- Автоматическая очистка данных старше 13 месяцев
- Ежемесячный отчёт отправляется в Telegram 1-го числа в 09:00 UTC

## PROXY Protocol

При включении `proxy_protocol: true` прокси отправляет [PROXY protocol v1](https://www.haproxy.org/download/1.8/doc/proxy-protocol.txt) header при каждом TCP-соединении к бэкенду:

```
PROXY TCP4 192.168.1.50 10.0.0.1 54321 25565\r\n
```

Бэкенд-сервер видит реальный IP клиента вместо IP прокси. Поддержка IPv4 и IPv6 (`TCP4`/`TCP6`).

**Для Minecraft** на бэкенде необходим плагин, поддерживающий PROXY protocol:
- [HAProxyDetector](https://github.com/andylizi/haproxy-detector) (Paper/Velocity)
- [RealIP](https://github.com/games647/RealIP) (BungeeCord)
- Velocity: встроенная поддержка через `haproxy-protocol = true` в `velocity.toml`

## Разработка

```bash
make test     # запуск тестов
make lint     # линтер (golangci-lint)
make clean    # очистка артефактов
```

## Структура проекта

```
cmd/mcproxy/          — точка входа
internal/
  config/             — загрузка и валидация конфигурации
  health/             — health checker (TCP probe)
  logger/             — structured logging (log/slog)
  proxy/              — TCP и UDP прокси
  stats/              — сбор статистики и персистенция
  telegram/           — уведомления через Telegram Bot API
app.go                — оркестратор приложения
```
