// shortener creates short links, redirects to the original URL and publishes
// a click event per redirect. Contract: docs/contracts.md.
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"
)

const (
	codeLen      = 7
	codeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	maxURLLen    = 2048
	streamName   = "LINKLY_CLICKS"
	clickSubject = "linkly.clicks"
)

type config struct {
	httpAddr      string
	databaseURL   string
	redisAddr     string
	natsURL       string
	publicBaseURL string
	cacheTTL      time.Duration
}

type server struct {
	cfg      config
	log      *slog.Logger
	db       *pgxpool.Pool
	cache    *redis.Client
	js       jetstream.JetStream
	shutdown atomic.Bool // set on SIGTERM: /ready starts failing
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()}))

	cfg, err := loadConfig()
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Postgres: required. The pool connects lazily, so startup does not fail
	// if the database is still booting; /ready reports it instead.
	db, err := pgxpool.New(ctx, cfg.databaseURL)
	if err != nil {
		log.Error("bad DATABASE_URL", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	// Redis: optional cache. Failures fall back to Postgres.
	cache := redis.NewClient(&redis.Options{Addr: cfg.redisAddr})
	defer cache.Close()

	// NATS: optional for redirects. Keep retrying in the background.
	nc, err := nats.Connect(cfg.natsURL,
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		log.Error("bad NATS_URL", "err", err)
		os.Exit(1)
	}
	defer nc.Drain()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Error("jetstream init failed", "err", err)
		os.Exit(1)
	}

	s := &server{cfg: cfg, log: log, db: db, cache: cache, js: js}
	go s.ensureSchema(ctx)
	go s.ensureStream(ctx)

	srv := &http.Server{Addr: cfg.httpAddr, Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Info("listening", "addr", cfg.httpAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	// Graceful shutdown (L-009): fail readiness, then stop accepting
	// connections and let in-flight requests finish.
	log.Info("shutdown signal received")
	s.shutdown.Store(true)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("forced shutdown", "err", err)
	}
	log.Info("stopped")
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /ready", s.ready)
	mux.HandleFunc("POST /api/links", s.createLink)
	mux.HandleFunc("GET /api/links/{code}", s.getLink)
	mux.HandleFunc("GET /r/{code}", s.redirect)
	return mux
}

// healthz: alive, no dependency checks (a dead database must not cause restarts).
func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Write([]byte("ok"))
}

// ready: can serve. Postgres is required; Redis and NATS are not.
func (s *server) ready(w http.ResponseWriter, r *http.Request) {
	if s.shutdown.Load() {
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		http.Error(w, "postgres unreachable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

func (s *server) createLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be JSON with a url field"})
		return
	}
	if err := validateURL(req.URL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	for attempt := 0; attempt < 3; attempt++ {
		code, err := randomCode()
		if err != nil {
			s.fail(w, "code generation failed", err)
			return
		}
		_, err = s.db.Exec(r.Context(), `INSERT INTO links (code, url) VALUES ($1, $2)`, code, req.URL)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation: code collision
			continue
		}
		if err != nil {
			s.fail(w, "insert failed", err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{
			"code":      code,
			"url":       req.URL,
			"short_url": s.cfg.publicBaseURL + "/r/" + code,
		})
		return
	}
	s.fail(w, "could not find a free code", errors.New("3 collisions"))
}

func (s *server) redirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	target, err := s.lookup(r.Context(), code)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if err != nil {
		s.fail(w, "lookup failed", err)
		return
	}
	s.publishClick(code)
	http.Redirect(w, r, target, http.StatusFound) // 302: browsers must not cache it
}

// lookup is cache-aside: Redis first, Postgres on a miss, then fill Redis.
func (s *server) lookup(ctx context.Context, code string) (string, error) {
	key := "link:" + code
	if target, err := s.cache.Get(ctx, key).Result(); err == nil {
		return target, nil
	} else if !errors.Is(err, redis.Nil) {
		s.log.Warn("redis get failed, falling back to postgres", "err", err)
	}

	var target string
	if err := s.db.QueryRow(ctx, `SELECT url FROM links WHERE code = $1`, code).Scan(&target); err != nil {
		return "", err
	}
	if err := s.cache.Set(ctx, key, target, s.cfg.cacheTTL).Err(); err != nil {
		s.log.Warn("redis set failed", "err", err)
	}
	return target, nil
}

// publishClick sends the event in the background: the redirect never waits
// for NATS and never fails because of it (a lost click < a broken link).
func (s *server) publishClick(code string) {
	id := uuid.NewString()
	payload, _ := json.Marshal(map[string]string{
		"event_id": id,
		"code":     code,
		"ts":       time.Now().UTC().Format(time.RFC3339Nano),
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if _, err := s.js.Publish(ctx, clickSubject, payload, jetstream.WithMsgID(id)); err != nil {
			s.log.Warn("click event dropped", "code", code, "err", err)
		}
	}()
}

func (s *server) getLink(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var (
		target    string
		createdAt time.Time
	)
	err := s.db.QueryRow(r.Context(), `SELECT url, created_at FROM links WHERE code = $1`, code).Scan(&target, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if err != nil {
		s.fail(w, "select failed", err)
		return
	}

	type day struct {
		Day   string `json:"day"`
		Count int64  `json:"count"`
	}
	days := []day{}
	var total int64
	// daily_clicks is owned by analytics-worker and may not exist yet.
	rows, err := s.db.Query(r.Context(),
		`SELECT to_char(day, 'YYYY-MM-DD'), count FROM daily_clicks WHERE code = $1 ORDER BY day`, code)
	if err == nil {
		for rows.Next() {
			var d day
			if err := rows.Scan(&d.Day, &d.Count); err == nil {
				days = append(days, d)
				total += d.Count
			}
		}
		rows.Close()
	} else {
		s.log.Warn("click counts unavailable", "err", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":          code,
		"url":           target,
		"created_at":    createdAt.UTC().Format(time.RFC3339),
		"clicks_total":  total,
		"clicks_by_day": days,
	})
}

// ensureSchema creates the shortener's table, retrying until Postgres is up.
// Moves to a migration Job in L-705.
func (s *server) ensureSchema(ctx context.Context) {
	retry(ctx, s.log, "create schema", func() error {
		_, err := s.db.Exec(ctx, `CREATE TABLE IF NOT EXISTS links (
			code       VARCHAR(16) PRIMARY KEY,
			url        TEXT        NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now())`)
		return err
	})
}

// ensureStream creates the click stream idempotently (same settings as the worker).
func (s *server) ensureStream(ctx context.Context) {
	retry(ctx, s.log, "create stream", func() error {
		_, err := s.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
			Name:     streamName,
			Subjects: []string{clickSubject},
			Storage:  jetstream.FileStorage,
			MaxAge:   7 * 24 * time.Hour,
		})
		return err
	})
}

func retry(ctx context.Context, log *slog.Logger, what string, fn func() error) {
	for {
		err := fn()
		if err == nil {
			log.Info(what + ": done")
			return
		}
		log.Warn(what+": retrying", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *server) fail(w http.ResponseWriter, msg string, err error) {
	s.log.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func validateURL(raw string) error {
	if raw == "" {
		return errors.New("url is required")
	}
	if len(raw) > maxURLLen {
		return fmt.Errorf("url longer than %d characters", maxURLLen)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("url must be an absolute http or https URL")
	}
	return nil
}

func randomCode() (string, error) {
	b := make([]byte, codeLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			return "", err
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b), nil
}

func loadConfig() (config, error) {
	var missing []string
	get := func(k string) string {
		v := os.Getenv(k)
		if v == "" {
			missing = append(missing, k)
		}
		return v
	}
	cfg := config{
		httpAddr:      get("HTTP_ADDR"),
		databaseURL:   get("DATABASE_URL"),
		redisAddr:     get("REDIS_ADDR"),
		natsURL:       get("NATS_URL"),
		publicBaseURL: get("PUBLIC_BASE_URL"),
	}
	ttl := get("CACHE_TTL_SECONDS")
	if len(missing) > 0 {
		return cfg, fmt.Errorf("missing environment variables: %v", missing)
	}
	secs, err := strconv.Atoi(ttl)
	if err != nil || secs <= 0 {
		return cfg, fmt.Errorf("CACHE_TTL_SECONDS must be a positive integer, got %q", ttl)
	}
	cfg.cacheTTL = time.Duration(secs) * time.Second
	return cfg, nil
}

func logLevel() slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))); err != nil {
		return slog.LevelInfo
	}
	return l
}
