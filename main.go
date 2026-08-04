package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

const serviceName = "api-auth"

type App struct{ db *sql.DB }

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type UserResponse struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Role       string `json:"role"`
	CustomerID *int64 `json:"customer_id,omitempty"`
}

type LoginResponse struct {
	Token string       `json:"token"`
	User  UserResponse `json:"user"`
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func dbConfig() (string, string) {
	host := env("DB_HOST", "127.0.0.1")
	port := env("DB_PORT", "3306")
	user := env("DB_USER", "root")
	pass := env("DB_PASSWORD", "root")
	name := env("DB_NAME", "core_banking_syariah")
	base := fmt.Sprintf("%s:%s@tcp(%s:%s)/?parseTime=true&multiStatements=true", user, pass, host, port)
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&multiStatements=true", user, pass, host, port, name)
	return base, dsn
}

func main() {
	// Setup slog dengan format JSON ke stdout
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	base, dsn := dbConfig()
	serverDB, err := sql.Open("mysql", base)
	if err != nil {
		log.Fatal(err)
	}
	dbName := env("DB_NAME", "core_banking_syariah")
	if _, err := serverDB.Exec("CREATE DATABASE IF NOT EXISTS " + dbName + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		log.Fatal(err)
	}
	_ = serverDB.Close()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	app := &App{db: db}
	if err := app.migrate(); err != nil {
		slog.Warn("database migration skipped or failed", slog.String("error", err.Error()))
	} else {
		slog.Info("database migration completed successfully")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", app.health)
	mux.HandleFunc("/api/auth/login", app.login)
	mux.HandleFunc("/api/auth/me", app.me)
	mux.HandleFunc("/api/auth/logout", app.logout)

	port := env("AUTH_PORT", "8101")
	slog.Info(serviceName+" listening", slog.String("port", port))
	log.Fatal(http.ListenAndServe(":"+port, loggingMiddleware(serviceName, cors(mux))))
}

func (a *App) migrate() error {
	candidates := []string{
		env("SCHEMA_PATH", ""),
		"../database/schema.sql",
		"database/schema.sql",
		filepath.Join("..", "database", "schema.sql"),
	}
	var content []byte
	for _, c := range candidates {
		if c == "" {
			continue
		}
		b, err := os.ReadFile(c)
		if err == nil {
			content = b
			break
		}
	}
	if len(content) == 0 {
		return fmt.Errorf("schema.sql not found, set SCHEMA_PATH")
	}
	statements := strings.Split(string(content), ";")
	for _, st := range statements {
		q := strings.TrimSpace(st)
		if q == "" {
			continue
		}
		upper := strings.ToUpper(q)
		if strings.HasPrefix(upper, "CREATE DATABASE") || strings.HasPrefix(upper, "USE ") {
			continue
		}
		if _, err := a.db.Exec(q); err != nil {
			return fmt.Errorf("migration failed near %q: %w", firstLine(q), err)
		}
	}
	return nil
}

func firstLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

func (a *App) health(w http.ResponseWriter, r *http.Request) {
	if err := a.db.Ping(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "error", "service": serviceName, "db": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": serviceName})
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errMsg("method not allowed"))
		return
	}
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errMsg("invalid json"))
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, errMsg("username and password are required"))
		return
	}

	hash := sha256.Sum256([]byte(req.Password))
	passwordHash := hex.EncodeToString(hash[:])

	var user UserResponse
	var customer sql.NullInt64
	row := a.db.QueryRow(`SELECT u.id, u.username, u.role, c.id
        FROM users u LEFT JOIN customers c ON c.user_id = u.id
        WHERE u.username = ? AND u.password_hash = ? AND u.is_active = 1`, req.Username, passwordHash)
	if err := row.Scan(&user.ID, &user.Username, &user.Role, &customer); err != nil {
		writeJSON(w, http.StatusUnauthorized, errMsg("invalid username or password"))
		return
	}
	if customer.Valid {
		user.CustomerID = &customer.Int64
	}

	token, err := randomToken(32)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errMsg("failed to create token"))
		return
	}
	expires := time.Now().Add(12 * time.Hour)
	if _, err := a.db.Exec(`INSERT INTO sessions(token, user_id, expires_at) VALUES(?,?,?)`, token, user.ID, expires); err != nil {
		writeJSON(w, http.StatusInternalServerError, errMsg("failed to save session"))
		return
	}
	writeJSON(w, http.StatusOK, LoginResponse{Token: token, User: user})
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token != "" {
		_, _ = a.db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (a *App) currentUser(w http.ResponseWriter, r *http.Request) (UserResponse, bool) {
	token := bearerToken(r)
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, errMsg("missing bearer token"))
		return UserResponse{}, false
	}
	var user UserResponse
	var customer sql.NullInt64
	err := a.db.QueryRow(`SELECT u.id, u.username, u.role, c.id
        FROM sessions s JOIN users u ON u.id = s.user_id LEFT JOIN customers c ON c.user_id = u.id
        WHERE s.token = ? AND s.expires_at > NOW() AND u.is_active = 1`, token).Scan(&user.ID, &user.Username, &user.Role, &customer)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, errMsg("invalid or expired token"))
		return UserResponse{}, false
	}
	if customer.Valid {
		user.CustomerID = &customer.Int64
	}
	return user, true
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// responseWriter membungkus http.ResponseWriter untuk menangkap status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// loggingMiddleware mencatat setiap HTTP request sebagai satu baris JSON ke stdout.
// Log level disesuaikan dengan status code:
//   - 2xx/3xx → Info  (request normal)
//   - 4xx     → Warn  (client error, bukan bug server)
//   - 5xx     → Error (server error, harus diinvestigasi)
//
// Khusus /health: log di-suppress jika status 2xx untuk menghindari noise
// dari Kubernetes/load-balancer probe yang berjalan setiap beberapa detik.
// Jika /health mengembalikan non-2xx, tetap di-log agar tidak terlewat.
func loggingMiddleware(service string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(rw, r)

		// Suppress successful health check logs (probe noise suppression)
		if r.URL.Path == "/health" && rw.statusCode < 400 {
			return
		}

		attrs := []any{
			slog.String("service", service),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rw.statusCode),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
			slog.String("remote_addr", r.RemoteAddr),
		}

		switch {
		case rw.statusCode >= 500:
			slog.Error("http request", attrs...)
		case rw.statusCode >= 400:
			slog.Warn("http request", attrs...)
		default:
			slog.Info("http request", attrs...)
		}
	})
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func errMsg(msg string) map[string]string { return map[string]string{"error": msg} }
