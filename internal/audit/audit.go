package audit

import (
	"database/sql"
	"log"
	"time"

	"taskflow/internal/database"
)

type Logger struct {
	DB *sql.DB
}

func (l *Logger) Log(userID, action, taskID string) {
	var task any
	if taskID != "" {
		task = taskID
	}

	_, err := l.DB.Exec(
		"INSERT INTO task_audit (user_id, action, task_id, created_at) VALUES (?, ?, ?, ?)",
		userID, action, task, time.Now().UTC().Format(database.TimeLayout),
	)
	if err != nil {
		log.Printf("erro ao gravar auditoria: %v", err)
	}
}
