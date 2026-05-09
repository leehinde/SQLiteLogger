# 4D Log Sink

Small Go service that accepts local HTTP log events from 4D Server and stores them in SQLite.

## Build

```bash
go build -o 4d-log-sink ./cmd/4d-log-sink
```

## Run Locally

```bash
./4d-log-sink --db ./logs.sqlite --listen 127.0.0.1:8787
```

Optional flags:

```text
--db ./logs.sqlite
--listen 127.0.0.1:8787
--api-key optional-secret
--retention-days 30
```

Set `--retention-days 0` to disable cleanup.

## API

Health:

```bash
curl http://127.0.0.1:8787/health
```

Insert one event:

```bash
curl -X POST http://127.0.0.1:8787/logs \
  -H 'Content-Type: application/json' \
  -d '{
    "ts": "2026-05-08T14:22:31.123-07:00",
    "level": "error",
    "source": "4d-server",
    "category": "invoice.posting",
    "message": "Failed to post invoice",
    "context": {
      "invoice_id": 12345,
      "user": "lhinde",
      "method": "PostInvoice",
      "duration_ms": 842
    }
  }'
```

Insert a batch:

```bash
curl -X POST http://127.0.0.1:8787/logs/batch \
  -H 'Content-Type: application/json' \
  -d '{
    "events": [
      {
        "ts": "2026-05-08T14:22:31.123-07:00",
        "level": "info",
        "source": "4d-server",
        "category": "startup",
        "message": "Server started",
        "context": {}
      }
    ]
  }'
```

Query logs:

```bash
curl 'http://127.0.0.1:8787/logs?level=error&source=4d-server&limit=100'
```

Supported filters are `from`, `to`, `level`, `source`, `category`, `limit`, and `offset`.

If `--api-key` is set, include it on protected endpoints:

```bash
curl -H 'X-Log-API-Key: optional-secret' 'http://127.0.0.1:8787/logs'
```

## macOS launchd Install

Build the binary first, then install:

```bash
sudo mkdir -p "/Library/Application Support/4DLogSink"
sudo mkdir -p "/Library/Logs/4DLogSink"
sudo cp 4d-log-sink /usr/local/bin/
sudo cp launchd/com.yourcompany.4d-log-sink.plist /Library/LaunchDaemons/
sudo launchctl bootstrap system /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
```

Stop and remove:

```bash
sudo launchctl bootout system /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
sudo rm /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
```

Edit the plist before installing if you need a different database path, listen address, API key, or company label.
