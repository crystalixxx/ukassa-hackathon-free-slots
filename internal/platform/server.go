package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"freeslot.local/app/api"
	_ "github.com/lib/pq"
)

func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func OpenDB(ctx context.Context, service string) (*sql.DB, error) {
	var dsn string
	switch service {
	case "booking":
		dsn = Env("BOOKING_DATABASE_URL", "postgres://booking_dev:booking_dev@127.0.0.1:55432/freeslot?sslmode=disable")
	case "agent":
		dsn = Env("AGENT_DATABASE_URL", "postgres://agent_dev:agent_dev@127.0.0.1:55432/freeslot?sslmode=disable")
	default:
		return nil, errors.New("unknown database service")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = db.PingContext(probe); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func Serve(ctx context.Context, addr string, handler http.Handler) error {
	return ServeWithWriteTimeout(ctx, addr, handler, 20*time.Second)
}

func ServeWithWriteTimeout(ctx context.Context, addr string, handler http.Handler, timeout time.Duration) error {
	s := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: timeout, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- s.ListenAndServe() }()
	log.Printf("listening on %s", addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.Shutdown(shutdown)
	}
}

func Mux(db *sql.DB) *http.ServeMux {
	mux := http.NewServeMux()
	if Env("METRICS_ENABLED", "false") == "true" {
		mux.HandleFunc("GET /metrics", Metrics(db, false))
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			Error(w, 503, "unavailable", "База недоступна.")
			return
		}
		JSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, api.OpenAPI)
	})
	return mux
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print(err)
	}
}
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]string{"code": code, "message": message})
}
func DBError(w http.ResponseWriter, err error) {
	log.Print(err)
	Error(w, 500, "internal_error", "Не удалось выполнить запрос.")
}
func Read(w http.ResponseWriter, r *http.Request, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(new(any)) != io.EOF {
		Error(w, 400, "validation_failed", "Ожидался JSON по схеме запроса.")
		return false
	}
	return true
}
func Pending(w http.ResponseWriter, r *http.Request) {
	Error(w, http.StatusNotImplemented, "not_implemented", "Этот обработчик предстоит реализовать.")
}

// Legacy local sessions select the original demo studio.
var DemoActor = Actor{StudioID: "studio-clay", GuestID: "guest-pair"}

func Authorized(token string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			Error(w, 403, "forbidden", "Для маршрута нужна соответствующая сессия.")
			return
		}
		next(w, r)
	}
}

const GuestToken = "local-guest"
const StudioToken = "local-studio"

func ServiceToken() string { return Env("SERVICE_TOKEN", "local-service") }
