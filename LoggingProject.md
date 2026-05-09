# 4D Logging Service Proposal

## Goal

Build a small standalone logging service that runs on the same macOS machine as 4D Server. 4D sends log events to the service through an HTTP API, and the service writes them to a local SQLite database for later querying through API endpoints.

Target systems:

- macOS Sequoia
- macOS Tahoe
- 4D Database Server machine

The first version should be intentionally small: reliable local ingestion, durable SQLite storage, and basic API querying.

## Recommended Architecture

Use a single native service process:

- Go single binary
- SQLite database stored on the local disk
- HTTP API bound to `127.0.0.1` by default
- `launchd` service for boot/startup/restart management
- Append-only logging table
- WAL mode enabled for better read/write behavior

This keeps runtime overhead low and avoids managing Python, Node.js, package environments, app servers, or external databases.

## Why Go

Go is a good fit for this service because it can produce one small compiled binary with no separate runtime dependency. That makes it easier to deploy on production macOS server machines.

Benefits:

- Single executable
- Low memory use
- Good HTTP server in the standard library
- Mature SQLite drivers
- Easy to run under `launchd`
- Simple cross-machine distribution if needed later

Python, Node.js, or 4D itself could also do this, but Go is likely the lowest-maintenance option for a quiet background service.

## Runtime Layout

Suggested file locations:

```text
/usr/local/bin/4d-log-sink
/Library/Application Support/4DLogSink/logs.sqlite
/Library/Logs/4DLogSink/service.log
/Library/Logs/4DLogSink/service.err.log
/Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
```

The service should create the SQLite database and required tables automatically if they do not exist.

## HTTP API

Minimum endpoints:

```text
GET  /health
POST /logs
POST /logs/batch
GET  /logs
```

### POST /logs

Accepts a single log event.

Example request:

```json
{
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
}
```

### POST /logs/batch

Accepts multiple log events in one request.

Example request:

```json
{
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
}
```

Batching is preferred where practical because it reduces SQLite transaction overhead.

### GET /logs

Supports simple filtering:

```text
GET /logs?level=error&source=4d-server&from=2026-05-08T00:00:00Z&to=2026-05-09T00:00:00Z&limit=100
```

Initial filters:

- `from`
- `to`
- `level`
- `source`
- `category`
- `limit`
- `offset`

Text search can be added later if needed.

## SQLite Schema

Initial schema:

```sql
CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts TEXT NOT NULL,
  level TEXT NOT NULL,
  source TEXT,
  category TEXT,
  message TEXT NOT NULL,
  context_json TEXT,
  created_at TEXT DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_logs_ts ON logs(ts);
CREATE INDEX IF NOT EXISTS idx_logs_level ON logs(level);
CREATE INDEX IF NOT EXISTS idx_logs_source ON logs(source);
CREATE INDEX IF NOT EXISTS idx_logs_category ON logs(category);
```

Keep `context_json` flexible at first. It allows each log event to carry useful structured data without changing the database schema every time a new field is needed.

## SQLite Settings

Apply these at startup:

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;
```

WAL mode allows readers and the writer to coexist more smoothly. The service should be the only writer to the SQLite database file.

Do not place the SQLite database on a network share. Keep it on the local disk of the 4D Server machine.

## Write Path

The write path should be simple:

1. 4D sends a log event or batch over HTTP.
2. Service validates required fields.
3. Service inserts using prepared statements.
4. Service commits writes inside a transaction.
5. Service returns a small JSON response.

For low-volume logging, direct inserts per request may be acceptable. For higher volume, the service can buffer events briefly and flush them in batches every 100-500ms or when a size threshold is reached.

Example thresholds:

- Flush every 250ms
- Flush when 100 events are queued
- Flush immediately on shutdown

## launchd Service

Example `launchd` plist:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
 "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
  <dict>
    <key>Label</key>
    <string>com.yourcompany.4d-log-sink</string>

    <key>ProgramArguments</key>
    <array>
      <string>/usr/local/bin/4d-log-sink</string>
      <string>--db</string>
      <string>/Library/Application Support/4DLogSink/logs.sqlite</string>
      <string>--listen</string>
      <string>127.0.0.1:8787</string>
    </array>

    <key>RunAtLoad</key>
    <true/>

    <key>KeepAlive</key>
    <true/>

    <key>StandardOutPath</key>
    <string>/Library/Logs/4DLogSink/service.log</string>

    <key>StandardErrorPath</key>
    <string>/Library/Logs/4DLogSink/service.err.log</string>
  </dict>
</plist>
```

Install commands:

```bash
sudo mkdir -p "/Library/Application Support/4DLogSink"
sudo mkdir -p "/Library/Logs/4DLogSink"
sudo cp 4d-log-sink /usr/local/bin/
sudo cp com.yourcompany.4d-log-sink.plist /Library/LaunchDaemons/
sudo launchctl bootstrap system /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
```

Stop/uninstall commands:

```bash
sudo launchctl bootout system /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
sudo rm /Library/LaunchDaemons/com.yourcompany.4d-log-sink.plist
```

## Security

Default to binding the service to localhost:

```text
127.0.0.1:8787
```

If only 4D on the same machine sends logs, this is enough for a first version.

If other machines need to send logs:

- Bind to a private LAN interface.
- Require an API key header.
- Restrict access with firewall rules.
- Consider TLS if traffic crosses an untrusted network.

Simple API key header:

```text
X-Log-API-Key: some-secret-value
```

## Retention

Add simple retention early so the database cannot grow forever.

Example policy:

- Keep 30 days by default.
- Allow configuration for 7, 30, 90, or 180 days.
- Run cleanup periodically in the service.

Example cleanup SQL:

```sql
DELETE FROM logs
WHERE ts < datetime('now', '-30 days');
```

Run cleanup on startup and then every few hours.

## Configuration

Support command-line flags first:

```text
--db /Library/Application Support/4DLogSink/logs.sqlite
--listen 127.0.0.1:8787
--api-key optional-secret
--retention-days 30
```

A config file can be added later if needed.

## MVP Scope

Version 1 should include:

- Go HTTP server
- SQLite initialization
- WAL mode
- `POST /logs`
- `POST /logs/batch`
- `GET /logs`
- `GET /health`
- Basic field validation
- Localhost binding by default
- Optional API key
- Basic retention cleanup
- `launchd` plist
- Simple install instructions

Defer these until needed:

- Web UI
- Full-text search
- Log dashboards
- Multi-user permissions
- Remote agents
- Message queues
- Centralized multi-server aggregation
- Complex schema migrations

## Practical First Build

The first implementation can be a compact Go project:

```text
4d-log-sink/
  cmd/4d-log-sink/main.go
  internal/config/config.go
  internal/httpapi/server.go
  internal/store/sqlite.go
  launchd/com.yourcompany.4d-log-sink.plist
  README.md
```

Start with direct transactional inserts. Add the internal buffered writer only if real log volume shows that it is needed.

## Main Risks

SQLite write contention is manageable as long as the service is the only writer.

Database growth needs retention from the beginning.

If exposed beyond localhost, the API needs authentication and firewall restrictions.

If 4D sends one HTTP request per tiny log line at high volume, request overhead may become more significant than SQLite overhead. Batch logging from 4D, or short service-side buffering, solves that.

## Recommendation

Build this as a small Go service managed by `launchd`, with SQLite in WAL mode and a minimal HTTP API. Keep the first version focused on reliable local ingest and useful querying. Avoid a UI, external database, or queue until real usage proves they are needed.
