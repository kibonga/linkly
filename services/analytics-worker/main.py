"""analytics-worker: consumes click events from NATS JetStream and counts clicks per code per day.

Contract: docs/contracts.md. Delivery is at-least-once; the worker is idempotent because
the event_id is recorded in processed_events in the same transaction as the counter update.
"""

import asyncio
import json
import logging
import os
import signal
import sys

import nats
from aiohttp import web
from nats.js.api import ConsumerConfig, StorageType, StreamConfig
from nats.js.errors import BadRequestError
from psycopg_pool import AsyncConnectionPool

STREAM = "LINKLY_CLICKS"
SUBJECT = "linkly.clicks"
DURABLE = "analytics-worker"
RETRY_WAIT = 2  # seconds between startup retries
FETCH_TIMEOUT = 1  # seconds; also bounds how long shutdown waits for the fetch loop

SCHEMA = """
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
"""

log = logging.getLogger("analytics-worker")


class JSONFormatter(logging.Formatter):
    """One JSON object per line on stdout, like the shortener's slog output."""

    def format(self, record: logging.LogRecord) -> str:
        entry = {
            "time": self.formatTime(record, "%Y-%m-%dT%H:%M:%S%z"),
            "level": record.levelname,
            "msg": record.getMessage(),
        }
        entry.update(getattr(record, "fields", {}))
        if record.exc_info:
            entry["exc"] = self.formatException(record.exc_info)
        return json.dumps(entry)


def setup_logging() -> None:
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(JSONFormatter())
    logging.basicConfig(level=os.environ.get("LOG_LEVEL", "info").upper(), handlers=[handler])


def env(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        log.error("missing required environment variable", extra={"fields": {"var": name}})
        sys.exit(1)
    return value


class Worker:
    def __init__(self, database_url: str, nats_url: str) -> None:
        self.nats_url = nats_url
        # open=False: the pool connects in the background, so startup does not block on Postgres.
        self.pool = AsyncConnectionPool(database_url, min_size=1, max_size=4, open=False)
        self.nc: nats.NATS | None = None
        self.sub = None  # pull subscription, closed before draining the connection
        self.stop = asyncio.Event()
        self.shutting_down = False
        self.consuming = False  # true once schema, stream and consumer are in place

    # --- health -------------------------------------------------------------

    async def healthz(self, _: web.Request) -> web.Response:
        return web.Response(text="ok")

    async def ready(self, _: web.Request) -> web.Response:
        if self.shutting_down:
            return web.Response(status=503, text="shutting down")
        if not self.consuming:
            return web.Response(status=503, text="starting")
        if self.nc is None or not self.nc.is_connected:
            return web.Response(status=503, text="nats unavailable")
        try:
            async with asyncio.timeout(1):
                async with self.pool.connection() as conn:
                    await conn.execute("SELECT 1")
        except Exception:
            return web.Response(status=503, text="postgres unavailable")
        return web.Response(text="ok")

    # --- startup ------------------------------------------------------------

    async def retry(self, what: str, fn) -> bool:
        """Run fn until it succeeds or shutdown starts. Returns False if interrupted."""
        while not self.stop.is_set():
            try:
                await fn()
                return True
            except Exception as e:
                log.warning("retrying", extra={"fields": {"what": what, "err": str(e)}})
            try:
                await asyncio.wait_for(self.stop.wait(), RETRY_WAIT)
            except TimeoutError:
                pass
        return False

    async def connect_nats(self) -> None:
        self.nc = await nats.connect(
            self.nats_url,
            allow_reconnect=True,
            max_reconnect_attempts=-1,  # after the first connect, reconnect forever
            reconnect_time_wait=RETRY_WAIT,
        )

    async def ensure_schema(self) -> None:
        async with self.pool.connection() as conn:
            await conn.execute(SCHEMA)

    async def ensure_stream(self) -> None:
        # Same settings as the shortener: whichever service starts first creates it.
        config = StreamConfig(
            name=STREAM,
            subjects=[SUBJECT],
            storage=StorageType.FILE,
            max_age=7 * 24 * 3600,
        )
        js = self.nc.jetstream()
        try:
            await js.add_stream(config)
        except BadRequestError:
            await js.update_stream(config)  # exists with different settings

    # --- consuming ----------------------------------------------------------

    async def handle(self, msg) -> None:
        try:
            event = json.loads(msg.data)
            event_id, code, ts = event["event_id"], event["code"], event["ts"]
        except (ValueError, KeyError, TypeError) as e:
            # A malformed event will never succeed: terminate it instead of redelivering 5 times.
            log.error("malformed event, terminated", extra={"fields": {"err": str(e)}})
            await msg.term()
            return

        try:
            async with self.pool.connection() as conn, conn.transaction():
                cur = await conn.execute(
                    "INSERT INTO processed_events (event_id) VALUES (%s) ON CONFLICT DO NOTHING",
                    (event_id,),
                )
                if cur.rowcount == 0:
                    log.info("duplicate event skipped", extra={"fields": {"event_id": event_id}})
                else:
                    # The day bucket is the UTC date of the click; Postgres parses the RFC 3339 ts.
                    await conn.execute(
                        """
                        INSERT INTO daily_clicks (code, day, count)
                        VALUES (%s, (%s::timestamptz AT TIME ZONE 'UTC')::date, 1)
                        ON CONFLICT (code, day) DO UPDATE SET count = daily_clicks.count + 1
                        """,
                        (code, ts),
                    )
        except Exception as e:
            # Not acked: JetStream redelivers after the delay (up to max_deliver).
            log.warning("write failed, will be redelivered", extra={"fields": {"event_id": event_id, "err": str(e)}})
            await msg.nak(delay=RETRY_WAIT)
            return

        # Ack only after the commit. Dying between commit and ack means a redelivery,
        # which processed_events turns into a no-op.
        await msg.ack()
        log.debug("event processed", extra={"fields": {"event_id": event_id, "code": code}})

    async def consume(self) -> None:
        js = self.nc.jetstream()
        self.sub = await js.pull_subscribe(
            SUBJECT,
            durable=DURABLE,
            stream=STREAM,
            config=ConsumerConfig(ack_wait=30, max_deliver=5),
        )
        self.consuming = True
        log.info("consuming", extra={"fields": {"stream": STREAM, "durable": DURABLE}})
        while not self.stop.is_set():
            try:
                msgs = await self.sub.fetch(batch=10, timeout=FETCH_TIMEOUT)
            except TimeoutError:
                continue  # nothing to do; loop to re-check the stop flag
            except Exception as e:
                log.warning("fetch failed", extra={"fields": {"err": str(e)}})
                await asyncio.sleep(RETRY_WAIT)
                continue
            for msg in msgs:
                await self.handle(msg)  # finish the whole batch, even during shutdown

    async def run(self) -> None:
        await self.pool.open(wait=False)
        if not await self.retry("connect nats", self.connect_nats):
            return
        if not await self.retry("ensure schema", self.ensure_schema):
            return
        if not await self.retry("ensure stream", self.ensure_stream):
            return
        await self.retry("consume", self.consume)

    async def close(self) -> None:
        if self.nc is not None and self.nc.is_connected:
            # Drain alone waits on the idle pull subscription until drain_timeout (30 s),
            # past Docker's/Kubernetes' 10 s/30 s grace period. Unsubscribe it first.
            if self.sub is not None:
                await self.sub.unsubscribe()
            await self.nc.drain()  # flushes pending acks, then closes
        await self.pool.close()


async def main() -> None:
    setup_logging()
    http_addr = env("HTTP_ADDR")
    worker = Worker(env("DATABASE_URL"), env("NATS_URL"))

    loop = asyncio.get_running_loop()
    for sig in (signal.SIGTERM, signal.SIGINT):
        loop.add_signal_handler(sig, worker.stop.set)

    app = web.Application()
    app.router.add_get("/healthz", worker.healthz)
    app.router.add_get("/ready", worker.ready)
    runner = web.AppRunner(app, access_log=None)
    await runner.setup()
    host, _, port = http_addr.rpartition(":")
    await web.TCPSite(runner, host or "0.0.0.0", int(port)).start()
    log.info("health server listening", extra={"fields": {"addr": http_addr}})

    consumer = asyncio.create_task(worker.run())
    await worker.stop.wait()

    log.info("shutting down")
    worker.shutting_down = True
    try:
        async with asyncio.timeout(8):
            await consumer  # the fetch loop exits within FETCH_TIMEOUT after the current batch
    except TimeoutError:
        log.warning("consumer did not stop in time")
        consumer.cancel()
    await worker.close()
    await runner.cleanup()
    log.info("stopped")


if __name__ == "__main__":
    asyncio.run(main())
