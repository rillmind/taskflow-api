package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

type app struct {
	db        *sql.DB
	tasks     *mongo.Collection
	jwtSecret []byte
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	port := getenv("PORT", "3333")
	corsOrigin := getenv("CORS_ORIGIN", "http://localhost:5173")

	db, err := openSQLite(getenv("SQLITE_PATH", "data/taskflow.db"))
	if err != nil {
		log.Fatalf("erro ao abrir sqlite: %v", err)
	}
	defer db.Close()

	client, tasks, err := openMongo(getenv("MONGO_URI", "mongodb://localhost:27017"), getenv("MONGO_DB", "taskflow"))
	if err != nil {
		log.Fatalf("erro ao conectar no mongo: %v", err)
	}
	defer client.Disconnect(context.Background())

	a := &app{
		db:        db,
		tasks:     tasks,
		jwtSecret: []byte(getenv("JWT_SECRET", "troque-este-segredo")),
	}

	mux := http.NewServeMux()
	a.routes(mux)

	log.Printf("API ouvindo em http://localhost:%s/api", port)
	log.Fatal(http.ListenAndServe(":"+port, cors(corsOrigin, mux)))
}

func (a *app) routes(mux *http.ServeMux) {
	mux.HandleFunc("/", notFound)

	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("GET /api/auth/me", a.requireAuth(a.me))

	mux.HandleFunc("GET /api/tasks", a.requireAuth(a.listTasks))
	mux.HandleFunc("POST /api/tasks", a.requireAuth(a.createTask))
	mux.HandleFunc("GET /api/tasks/{id}", a.requireAuth(a.getTask))
	mux.HandleFunc("PATCH /api/tasks/{id}", a.requireAuth(a.updateTask))
	mux.HandleFunc("DELETE /api/tasks/{id}", a.requireAuth(a.deleteTask))
}
