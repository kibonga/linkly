-- Initial schema for linkly (see docs/contracts.md).
-- Applied by the one-shot db-init step before the services start; idempotent, safe to re-run.
-- L-705 replaces this with a migration tool that tracks applied versions.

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
