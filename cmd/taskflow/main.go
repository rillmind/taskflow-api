package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"taskflow/internal/audit"
	"taskflow/internal/auth"
	"taskflow/internal/database"
	"taskflow/internal/httpx"
	"taskflow/internal/tasks"
)

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	port := getenv("PORT", "3333")
	corsOrigin := getenv("CORS_ORIGIN", "http://localhost:5173")

	db, err := database.OpenSQLite(context.Background(), getenv("SQLITE_PATH", "data/taskflow.db"))
	if err != nil {
		log.Fatalf("erro ao abrir sqlite: %v", err)
	}
	defer db.Close()

	client, taskCollection, err := database.OpenMongo(getenv("MONGO_URI", "mongodb://localhost:27017"), getenv("MONGO_DB", "taskflow"))
	if err != nil {
		log.Fatalf("erro ao conectar no mongo: %v", err)
	}
	defer client.Disconnect(context.Background())

	auditLog := &audit.Logger{DB: db}
	authHandler := &auth.Handler{
		DB:        db,
		JWTSecret: []byte(getenv("JWT_SECRET", "troque-este-segredo")),
		Audit:     auditLog,
	}
	taskHandler := &tasks.Handler{Tasks: taskCollection, Audit: auditLog}

	mux := http.NewServeMux()
	routes(mux, authHandler, taskHandler)

	log.Printf("API ouvindo em http://localhost:%s/api", port)
	log.Fatal(http.ListenAndServe(":"+port, httpx.CORS(corsOrigin, mux)))
}

func routes(mux *http.ServeMux, a *auth.Handler, t *tasks.Handler) {
	mux.HandleFunc("/", httpx.NotFound)

	mux.HandleFunc("POST /api/auth/register", a.Register)
	mux.HandleFunc("POST /api/auth/login", a.Login)
	mux.HandleFunc("GET /api/auth/me", a.RequireAuth(a.Me))

	mux.HandleFunc("GET /api/tasks", a.RequireAuth(t.List))
	mux.HandleFunc("POST /api/tasks", a.RequireAuth(t.Create))
	mux.HandleFunc("GET /api/tasks/{id}", a.RequireAuth(t.Get))
	mux.HandleFunc("PATCH /api/tasks/{id}", a.RequireAuth(t.Update))
	mux.HandleFunc("DELETE /api/tasks/{id}", a.RequireAuth(t.Delete))
}
