package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Task struct {
	ID          bson.ObjectID  `bson:"_id" json:"id"`
	UserID      string         `bson:"userId" json:"userId"`
	ParentID    *bson.ObjectID `bson:"parentId" json:"parentId"`
	Title       string         `bson:"title" json:"title"`
	Description string         `bson:"description" json:"description"`
	Priority    string         `bson:"priority" json:"priority"`
	Status      string         `bson:"status" json:"status"`
	DueDate     *string        `bson:"dueDate" json:"dueDate"`
	CreatedAt   time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time      `bson:"updatedAt" json:"updatedAt"`
	Subtasks    []Task         `bson:"-" json:"subtasks,omitzero"`
}

var (
	priorities = []string{"low", "medium", "high"}
	statuses   = []string{"pending", "in_progress", "completed"}
)

func (a *app) listTasks(w http.ResponseWriter, r *http.Request) {
	all, err := a.findTasks(r.Context(), bson.M{"userId": userID(r)})
	if err != nil {
		internalError(w, err)
		return
	}

	status := r.URL.Query().Get("status")
	priority := r.URL.Query().Get("priority")
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))

	tasks := []Task{}
	for _, task := range buildTree(all) {
		if status != "" && task.Status != status {
			continue
		}
		if priority != "" && task.Priority != priority {
			continue
		}
		if search != "" && !matchesSearch(task, search) {
			continue
		}
		tasks = append(tasks, task)
	}

	writeJSON(w, http.StatusOK, map[string][]Task{"tasks": tasks})
}

func (a *app) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := a.findTask(r.Context(), userID(r), r.PathValue("id"))
	if errors.Is(err, mongo.ErrNoDocuments) {
		taskNotFound(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}

	if task.ParentID == nil {
		task.Subtasks, err = a.findSubtasks(r.Context(), task)
		if err != nil {
			internalError(w, err)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]Task{"task": task})
}

func (a *app) createTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Priority    string  `json:"priority"`
		Status      string  `json:"status"`
		DueDate     *string `json:"dueDate"`
		ParentID    *string `json:"parentId"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	if body.Status == "" {
		body.Status = "pending"
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	task := Task{
		ID:          bson.NewObjectID(),
		UserID:      userID(r),
		Title:       strings.TrimSpace(body.Title),
		Description: strings.TrimSpace(body.Description),
		Priority:    body.Priority,
		Status:      body.Status,
		DueDate:     normalizeDueDate(body.DueDate),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if message := validateTask(task); message != "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", message)
		return
	}

	if body.ParentID != nil && *body.ParentID != "" {
		parent, err := a.findTask(r.Context(), task.UserID, *body.ParentID)
		if errors.Is(err, mongo.ErrNoDocuments) {
			writeError(w, http.StatusNotFound, "TASK_NOT_FOUND", "Tarefa principal não encontrada.")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if parent.ParentID != nil {
			writeError(w, http.StatusBadRequest, "NESTING_LIMIT_EXCEEDED",
				"Limite de 1 nível: não é permitido criar subtarefa dentro de outra subtarefa.")
			return
		}
		task.ParentID = &parent.ID
	}

	if _, err := a.tasks.InsertOne(r.Context(), task); err != nil {
		internalError(w, err)
		return
	}

	if task.ParentID == nil {
		task.Subtasks = []Task{}
	}

	a.audit(task.UserID, "task_create", task.ID.Hex())
	writeJSON(w, http.StatusCreated, map[string]Task{"task": task})
}

func (a *app) updateTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title       *string         `json:"title"`
		Description *string         `json:"description"`
		Priority    *string         `json:"priority"`
		Status      *string         `json:"status"`
		DueDate     json.RawMessage `json:"dueDate"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	task, err := a.findTask(r.Context(), userID(r), r.PathValue("id"))
	if errors.Is(err, mongo.ErrNoDocuments) {
		taskNotFound(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}

	if body.Title != nil {
		task.Title = strings.TrimSpace(*body.Title)
	}
	if body.Description != nil {
		task.Description = strings.TrimSpace(*body.Description)
	}
	if body.Priority != nil {
		task.Priority = *body.Priority
	}
	if body.Status != nil {
		task.Status = *body.Status
	}

	// Raw porque o front manda "dueDate": null para limpar a data, e isso é diferente de não enviar o campo.
	if body.DueDate != nil {
		var dueDate *string
		if err := json.Unmarshal(body.DueDate, &dueDate); err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Data de entrega inválida.")
			return
		}
		task.DueDate = normalizeDueDate(dueDate)
	}

	if message := validateTask(task); message != "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", message)
		return
	}

	if task.ParentID == nil {
		task.Subtasks, err = a.findSubtasks(r.Context(), task)
		if err != nil {
			internalError(w, err)
			return
		}
	}

	if task.Status == "completed" && hasOpenSubtasks(task) {
		writeError(w, http.StatusConflict, "PARENT_HAS_OPEN_SUBTASKS",
			"Conclua ou remova todas as subtarefas pendentes antes de concluir a tarefa principal.")
		return
	}

	task.UpdatedAt = time.Now().UTC().Truncate(time.Millisecond)
	if _, err := a.tasks.ReplaceOne(r.Context(), bson.M{"_id": task.ID}, task); err != nil {
		internalError(w, err)
		return
	}

	a.audit(task.UserID, "task_update", task.ID.Hex())
	writeJSON(w, http.StatusOK, map[string]Task{"task": task})
}

func (a *app) deleteTask(w http.ResponseWriter, r *http.Request) {
	task, err := a.findTask(r.Context(), userID(r), r.PathValue("id"))
	if errors.Is(err, mongo.ErrNoDocuments) {
		taskNotFound(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}

	ids := []bson.ObjectID{task.ID}
	if task.ParentID == nil {
		subtasks, err := a.findSubtasks(r.Context(), task)
		if err != nil {
			internalError(w, err)
			return
		}
		for _, subtask := range subtasks {
			ids = append(ids, subtask.ID)
		}
	}

	filter := bson.M{"userId": task.UserID, "_id": bson.M{"$in": ids}}
	if _, err := a.tasks.DeleteMany(r.Context(), filter); err != nil {
		internalError(w, err)
		return
	}

	a.audit(task.UserID, "task_delete", task.ID.Hex())
	writeJSON(w, http.StatusOK, map[string][]bson.ObjectID{"deletedIds": ids})
}

func (a *app) findTask(ctx context.Context, userID, id string) (Task, error) {
	var task Task

	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return task, mongo.ErrNoDocuments
	}

	err = a.tasks.FindOne(ctx, bson.M{"_id": objectID, "userId": userID}).Decode(&task)
	return task, err
}

func (a *app) findSubtasks(ctx context.Context, parent Task) ([]Task, error) {
	return a.findTasks(ctx, bson.M{"userId": parent.UserID, "parentId": parent.ID})
}

func (a *app) findTasks(ctx context.Context, filter bson.M) ([]Task, error) {
	cursor, err := a.tasks.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
	if err != nil {
		return nil, err
	}

	tasks := []Task{}
	err = cursor.All(ctx, &tasks)
	return tasks, err
}

func buildTree(tasks []Task) []Task {
	children := map[bson.ObjectID][]Task{}
	for _, task := range tasks {
		if task.ParentID != nil {
			children[*task.ParentID] = append(children[*task.ParentID], task)
		}
	}

	roots := []Task{}
	for _, task := range slices.Backward(tasks) {
		if task.ParentID != nil {
			continue
		}
		task.Subtasks = children[task.ID]
		if task.Subtasks == nil {
			task.Subtasks = []Task{}
		}
		roots = append(roots, task)
	}
	return roots
}

func matchesSearch(task Task, search string) bool {
	if containsText(task, search) {
		return true
	}
	for _, subtask := range task.Subtasks {
		if containsText(subtask, search) {
			return true
		}
	}
	return false
}

func containsText(task Task, search string) bool {
	return strings.Contains(strings.ToLower(task.Title), search) ||
		strings.Contains(strings.ToLower(task.Description), search)
}

func hasOpenSubtasks(task Task) bool {
	for _, subtask := range task.Subtasks {
		if subtask.Status != "completed" {
			return true
		}
	}
	return false
}

func normalizeDueDate(dueDate *string) *string {
	if dueDate == nil || strings.TrimSpace(*dueDate) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*dueDate)
	return &trimmed
}

func validateTask(task Task) string {
	if task.Title == "" {
		return "O título é obrigatório."
	}
	if !slices.Contains(priorities, task.Priority) {
		return "Prioridade inválida. Use low, medium ou high."
	}
	if !slices.Contains(statuses, task.Status) {
		return "Status inválido. Use pending, in_progress ou completed."
	}
	if task.DueDate != nil {
		if _, err := time.Parse(time.DateOnly, *task.DueDate); err != nil {
			return "Data de entrega inválida. Use o formato AAAA-MM-DD."
		}
	}
	return ""
}

func taskNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "TASK_NOT_FOUND", "Tarefa não encontrada.")
}
