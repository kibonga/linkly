# Service contracts

The interfaces between linkly services. Code follows this document, not the other way around: change it here first.

## Services and ports

| Service | Port | Talks to |
|---|---|---|
| `shortener` (Go) | 8080 | Postgres, Redis, NATS (publish) |
| `web` (Node/TS) | 3000 | shortener (HTTP) |
| `analytics-worker` (Python) | 8081 (health only) | NATS (consume), Postgres |

Every service exposes:

| Endpoint | Meaning | Checks dependencies? |
|---|---|---|
| `GET /healthz` | the process is alive and can answer | **no**: a failing database must not make Kubernetes restart this process |
| `GET /ready` | the service can do useful work right now | **yes**: returns `503` when a required dependency is unreachable |

`200` with body `ok` on success, `503` with a short reason otherwise.

## Shortener HTTP API

### `POST /api/links`

Create a short link.

Request:
```json
{ "url": "https://example.com/some/long/path" }
```

Responses:

| Status | When | Body |
|---|---|---|
| `201 Created` | link created | `{ "code": "aZ3k9Qx", "url": "https://example.com/...", "short_url": "http://linkly.localhost/r/aZ3k9Qx" }` |
| `400 Bad Request` | body is not JSON, `url` missing, not `http`/`https`, or longer than 2048 chars | `{ "error": "<reason>" }` |

- The code is **7 random characters from `[A-Za-z0-9]`** (62^7 ≈ 3.5 × 10^12). On a collision (unique key violation) the shortener retries with a new code, up to 3 times.
- Shortening the same URL twice creates **two different codes**. Deduplication is not needed and would cost an extra lookup.
- `short_url` is built from `PUBLIC_BASE_URL`.

### `GET /r/{code}`

Redirect to the original URL.

| Status | When | Headers / body |
|---|---|---|
| `302 Found` | code exists | `Location: <original url>` |
| `404 Not Found` | unknown code | `{ "error": "not found" }` |

- **`302`, not `301`:** browsers cache a `301` and skip the server on the next visit, so those clicks would never be counted.
- Lookup order: Redis (`link:<code>`, TTL `CACHE_TTL_SECONDS`) → on a miss, Postgres → write the result back to Redis (cache-aside). Redis being down degrades to Postgres-only; it never fails the redirect.
- After a successful lookup the shortener publishes a click event (below). **The redirect does not wait for the publish and does not fail if NATS is down**: the event is dropped and the error logged. A lost click is cheaper than a broken link.

### `GET /api/links/{code}`

Link details with click counts.

| Status | When | Body |
|---|---|---|
| `200 OK` | code exists | `{ "code": "aZ3k9Qx", "url": "...", "created_at": "2026-12-19T19:00:00Z", "clicks_total": 42, "clicks_by_day": [{ "day": "2026-12-19", "count": 42 }] }` |
| `404 Not Found` | unknown code | `{ "error": "not found" }` |

Click counts are read from the `daily_clicks` table written by the worker. Sharing a table between two services is a shortcut for Epic 0; `stats-api` takes over reads in Epic 7.

## Click event

Published by `shortener` on every successful redirect.

```json
{
  "event_id": "0b6f1c1e-6f0e-4c6a-9d43-1f4f6f1d2a7e",
  "code": "aZ3k9Qx",
  "ts": "2026-12-19T19:00:00.123Z"
}
```

| Field | Type | Meaning |
|---|---|---|
| `event_id` | UUID v4 string | unique per click; used for deduplication |
| `code` | string | the short code that was followed |
| `ts` | RFC 3339 timestamp, UTC | when the redirect happened (decides the day bucket) |

No IP, User-Agent or referer: counting clicks per day does not need them, and not storing personal data is simpler than protecting it.

## NATS JetStream

| Item | Value |
|---|---|
| Stream | `LINKLY_CLICKS` |
| Subjects | `linkly.clicks` |
| Storage / retention | file storage, limits retention, max age 7 days |
| Consumer | durable pull consumer `analytics-worker`, explicit ack, `max_deliver` 5 |
| Publish header | `Nats-Msg-Id: <event_id>` (JetStream drops duplicates within its dedup window) |

The stream and the consumer are created before the services start, by a one-shot `nats-init` step (in `docker-compose.yaml`; a Job in Kubernetes later). The services never create or change them: the shortener only publishes to the subject, the worker only binds to the existing consumer. This keeps the definition in one place and the services without permission to manage streams.

## Delivery semantics

Delivery is **at-least-once**: an event may arrive more than once, never "exactly once" for free.

| Worker dies... | Result | Handling |
|---|---|---|
| before writing to Postgres | no ack → JetStream redelivers after `ack_wait` | nothing lost |
| after writing, before ack | redelivered → **would be counted twice** | the worker inserts `event_id` into `processed_events` in the **same transaction** as the counter update; a duplicate `event_id` hits the primary key, the transaction is skipped and the message acked |

So the worker is **idempotent**: processing the same event twice has the same effect as once.

## Database schema (Postgres)

```sql
-- owned by shortener
CREATE TABLE IF NOT EXISTS links (
    code        VARCHAR(16) PRIMARY KEY,
    url         TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- owned by analytics-worker
CREATE TABLE IF NOT EXISTS daily_clicks (
    code   VARCHAR(16) NOT NULL,
    day    DATE        NOT NULL,
    count  BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (code, day)
);

CREATE TABLE IF NOT EXISTS processed_events (
    event_id      UUID        PRIMARY KEY,
    processed_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

The schema lives in `deploy/sql/001_init.sql` and is applied by a one-shot `db-init` step before the services start (in `docker-compose.yaml`; a Job in Kubernetes later). The services never create or change tables. L-705 replaces the plain SQL file with a migration tool that tracks applied versions.

## Configuration (environment variables)

| Variable | Used by | Example |
|---|---|---|
| `HTTP_ADDR` | all | `:8080` / `:3000` / `:8081` |
| `DATABASE_URL` | shortener, worker | `postgres://linkly:linkly@postgres:5432/linkly?sslmode=disable` |
| `REDIS_ADDR` | shortener | `redis:6379` |
| `NATS_URL` | shortener, worker | `nats://nats:4222` |
| `CACHE_TTL_SECONDS` | shortener | `3600` |
| `PUBLIC_BASE_URL` | shortener | `http://linkly.localhost` |
| `SHORTENER_URL` | web | `http://shortener:8080` |
| `LOG_LEVEL` | all | `info` |

No defaults for addresses or credentials in code: a missing variable fails fast at startup with a clear message.

## Shutdown

On `SIGTERM` every service: marks itself not ready (`/ready` → `503`), stops accepting new connections, finishes in-flight requests or the current message, closes connections and exits `0` within 10 seconds.
