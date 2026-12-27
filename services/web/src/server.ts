// web: the user-facing UI of linkly. Renders HTML and calls the shortener's HTTP API.
// Contract: docs/contracts.md. No database, no queue: the shortener is its only dependency.

import http from "node:http";

// --- config -----------------------------------------------------------------

function env(name: string): string {
  const value = process.env[name];
  if (!value) {
    log("error", "missing required environment variable", { var: name });
    process.exit(1);
  }
  return value;
}

const LEVELS = { debug: 10, info: 20, warn: 30, error: 40 } as const;
type Level = keyof typeof LEVELS;
const minLevel: number = LEVELS[(process.env.LOG_LEVEL ?? "info") as Level] ?? LEVELS.info;

// One JSON object per line on stdout, same shape as the other services.
function log(level: Level, msg: string, fields: Record<string, unknown> = {}): void {
  if (LEVELS[level] < minLevel) return;
  console.log(JSON.stringify({ time: new Date().toISOString(), level: level.toUpperCase(), msg, ...fields }));
}

const HTTP_ADDR = env("HTTP_ADDR");
const SHORTENER_URL = env("SHORTENER_URL").replace(/\/$/, "");

let shuttingDown = false;

// --- shortener client ---------------------------------------------------------

type Link = { code: string; url: string; short_url?: string };
type LinkDetails = Link & { created_at: string; clicks_total: number; clicks_by_day: { day: string; count: number }[] };

async function callShortener(path: string, init: RequestInit = {}): Promise<Response> {
  return fetch(SHORTENER_URL + path, { ...init, signal: AbortSignal.timeout(3000) });
}

// --- HTML -------------------------------------------------------------------

// Every user-provided value goes through escape(): URLs come from users and end up in HTML.
function escape(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

function page(title: string, body: string): string {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${escape(title)} · linkly</title>
<style>
  body { font-family: system-ui, sans-serif; max-width: 40rem; margin: 3rem auto; padding: 0 1rem; line-height: 1.5; }
  input[type=url] { width: 100%; padding: .5rem; font-size: 1rem; box-sizing: border-box; }
  button { margin-top: .5rem; padding: .5rem 1rem; font-size: 1rem; }
  table { border-collapse: collapse; } td, th { padding: .25rem .75rem; border-bottom: 1px solid #ddd; text-align: left; }
  .error { color: #b00020; } code { background: #f2f2f2; padding: 0 .25rem; }
</style>
</head>
<body>
<h1><a href="/" style="color:inherit;text-decoration:none">linkly</a></h1>
${body}
</body>
</html>`;
}

function homePage(error = ""): string {
  return page(
    "Shorten a link",
    `${error ? `<p class="error">${escape(error)}</p>` : ""}
<form method="post" action="/shorten">
  <label for="url">Long URL</label>
  <input type="url" id="url" name="url" placeholder="https://example.com/some/long/path" required>
  <button type="submit">Shorten</button>
</form>`,
  );
}

function detailsPage(d: LinkDetails, shortUrl: string): string {
  const rows = d.clicks_by_day.map((r) => `<tr><td>${escape(r.day)}</td><td>${r.count}</td></tr>`).join("");
  return page(
    d.code,
    `<p>Short link: <a href="${escape(shortUrl)}">${escape(shortUrl)}</a></p>
<p>Target: <code>${escape(d.url)}</code></p>
<p>Clicks: <strong>${d.clicks_total}</strong></p>
${rows ? `<table><tr><th>Day</th><th>Clicks</th></tr>${rows}</table>` : "<p>No clicks yet.</p>"}
<p><a href="/links/${encodeURIComponent(d.code)}">Refresh</a> · <a href="/">Shorten another</a></p>`,
  );
}

// --- handlers ---------------------------------------------------------------

function send(res: http.ServerResponse, status: number, body: string, type = "text/html; charset=utf-8"): void {
  res.writeHead(status, { "Content-Type": type });
  res.end(body);
}

async function readForm(req: http.IncomingMessage, limit = 8 << 10): Promise<URLSearchParams> {
  let size = 0;
  const chunks: Buffer[] = [];
  for await (const chunk of req) {
    size += chunk.length;
    if (size > limit) throw new Error("body too large");
    chunks.push(chunk);
  }
  return new URLSearchParams(Buffer.concat(chunks).toString("utf8"));
}

async function shorten(req: http.IncomingMessage, res: http.ServerResponse): Promise<void> {
  const form = await readForm(req);
  const resp = await callShortener("/api/links", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ url: form.get("url") ?? "" }),
  });
  if (resp.status === 400) {
    const { error } = (await resp.json()) as { error: string };
    return send(res, 400, homePage(error));
  }
  if (!resp.ok) throw new Error(`shortener returned ${resp.status}`);
  const link = (await resp.json()) as Link;
  // Post/redirect/get: a browser refresh must not create a second link.
  res.writeHead(303, { Location: `/links/${encodeURIComponent(link.code)}` });
  res.end();
}

async function details(code: string, res: http.ServerResponse): Promise<void> {
  const resp = await callShortener(`/api/links/${encodeURIComponent(code)}`);
  if (resp.status === 404) return send(res, 404, page("Not found", `<p class="error">Unknown link <code>${escape(code)}</code>.</p>`));
  if (!resp.ok) throw new Error(`shortener returned ${resp.status}`);
  const d = (await resp.json()) as LinkDetails;
  send(res, 200, detailsPage(d, d.short_url ?? `${SHORTENER_URL}/r/${d.code}`));
}

async function ready(res: http.ServerResponse): Promise<void> {
  if (shuttingDown) return send(res, 503, "shutting down", "text/plain");
  try {
    const resp = await fetch(SHORTENER_URL + "/healthz", { signal: AbortSignal.timeout(1000) });
    if (!resp.ok) return send(res, 503, "shortener unhealthy", "text/plain");
  } catch {
    return send(res, 503, "shortener unavailable", "text/plain");
  }
  send(res, 200, "ok", "text/plain");
}

async function route(req: http.IncomingMessage, res: http.ServerResponse): Promise<void> {
  const { pathname } = new URL(req.url ?? "/", "http://web");
  const method = req.method ?? "GET";

  if (method === "GET" && pathname === "/healthz") return send(res, 200, "ok", "text/plain");
  if (method === "GET" && pathname === "/ready") return ready(res);
  if (method === "GET" && pathname === "/") return send(res, 200, homePage());
  if (method === "POST" && pathname === "/shorten") return shorten(req, res);
  const m = pathname.match(/^\/links\/([A-Za-z0-9]{1,16})$/);
  if (method === "GET" && m) return details(m[1]!, res);
  send(res, 404, page("Not found", "<p>Not found.</p>"));
}

// --- server -----------------------------------------------------------------

const server = http.createServer((req, res) => {
  route(req, res).catch((err: unknown) => {
    log("error", "request failed", { path: req.url, err: String(err) });
    if (!res.headersSent) send(res, 502, page("Error", '<p class="error">The shortener is not available right now.</p>'));
    else res.end();
  });
});

const sep = HTTP_ADDR.lastIndexOf(":");
const host = HTTP_ADDR.slice(0, sep) || "0.0.0.0";
const port = Number(HTTP_ADDR.slice(sep + 1));
server.listen(port, host, () => log("info", "listening", { addr: HTTP_ADDR, shortener: SHORTENER_URL }));

// Graceful shutdown: report not ready, stop accepting connections, let in-flight requests finish.
function shutdown(signal: string): void {
  if (shuttingDown) return;
  shuttingDown = true;
  log("info", "shutting down", { signal });
  server.close(() => {
    log("info", "stopped");
    process.exit(0);
  });
  server.closeIdleConnections(); // keep-alive connections with no request in flight
  setTimeout(() => {
    log("warn", "forced exit after timeout");
    process.exit(1);
  }, 8000).unref();
}
process.on("SIGTERM", () => shutdown("SIGTERM"));
process.on("SIGINT", () => shutdown("SIGINT"));
