package audit

import (
	"context"
	"log"
	"strconv"

	"taskflow/internal/database"
)

type Logger struct {
	DB *database.AppDB
}

func (l *Logger) Log(userID, action, taskID string) {
	uid, err := strconv.ParseInt(userID, 10, 64)
	if err != nil {
		log.Printf("erro ao gravar auditoria: id de usuário inválido %q", userID)
		return
	}

	entry := &database.TaskAudit{UserID: uid, Action: action, CreatedAt: database.Now()}
	if taskID != "" {
		entry.TaskID = &taskID
	}

	if err := l.DB.TaskAudit.Insert(context.Background(), entry); err != nil {
		log.Printf("erro ao gravar auditoria: %v", err)
	}
}
