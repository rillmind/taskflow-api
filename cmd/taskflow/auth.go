package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const timeLayout = "2006-01-02T15:04:05.000Z"

type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	CreatedAt string `json:"createdAt"`
}

type authResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type ctxKey struct{}

func (a *app) register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	name := strings.TrimSpace(body.Name)
	email := strings.ToLower(strings.TrimSpace(body.Email))

	if len([]rune(name)) < 2 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "O nome deve ter pelo menos 2 caracteres.")
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Informe um e-mail válido.")
		return
	}
	if len(body.Password) < 6 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "A senha deve ter pelo menos 6 caracteres.")
		return
	}

	var exists bool
	if err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email = ?)", email).Scan(&exists); err != nil {
		internalError(w, err)
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "EMAIL_ALREADY_EXISTS", "Este e-mail já está cadastrado.")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		internalError(w, err)
		return
	}

	createdAt := time.Now().UTC().Format(timeLayout)
	result, err := a.db.Exec(
		"INSERT INTO users (name, email, password_hash, created_at) VALUES (?, ?, ?, ?)",
		name, email, string(hash), createdAt,
	)
	if err != nil {
		internalError(w, err)
		return
	}
	id, err := result.LastInsertId()
	if err != nil {
		internalError(w, err)
		return
	}

	user := User{ID: strconv.FormatInt(id, 10), Name: name, Email: email, CreatedAt: createdAt}
	a.respondWithToken(w, http.StatusCreated, user, "register")
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &body) {
		return
	}

	email := strings.ToLower(strings.TrimSpace(body.Email))

	var user User
	var hash string
	err := a.db.QueryRow(
		"SELECT id, name, email, created_at, password_hash FROM users WHERE email = ?", email,
	).Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt, &hash)

	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}

	a.respondWithToken(w, http.StatusOK, user, "login")
}

func (a *app) me(w http.ResponseWriter, r *http.Request) {
	user, err := a.findUser(userID(r))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Usuário da sessão não encontrado.")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]User{"user": user})
}

func (a *app) findUser(id string) (User, error) {
	var user User
	err := a.db.QueryRow("SELECT id, name, email, created_at FROM users WHERE id = ?", id).
		Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt)
	return user, err
}

func (a *app) respondWithToken(w http.ResponseWriter, status int, user User, action string) {
	claims := jwt.RegisteredClaims{
		Subject:   user.ID,
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.jwtSecret)
	if err != nil {
		internalError(w, err)
		return
	}

	a.audit(user.ID, action, "")
	writeJSON(w, status, authResponse{Token: token, User: user})
}

func (a *app) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenString, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Faça login para continuar.")
			return
		}

		var claims jwt.RegisteredClaims
		_, err := jwt.ParseWithClaims(tokenString, &claims, func(*jwt.Token) (any, error) {
			return a.jwtSecret, nil
		}, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sessão expirada ou inválida. Faça login novamente.")
			return
		}

		ctx := context.WithValue(r.Context(), ctxKey{}, claims.Subject)
		next(w, r.WithContext(ctx))
	}
}

func userID(r *http.Request) string {
	return r.Context().Value(ctxKey{}).(string)
}

func (a *app) audit(userID, action, taskID string) {
	var task any
	if taskID != "" {
		task = taskID
	}

	_, err := a.db.Exec(
		"INSERT INTO task_audit (user_id, action, task_id, created_at) VALUES (?, ?, ?, ?)",
		userID, action, task, time.Now().UTC().Format(timeLayout),
	)
	if err != nil {
		log.Printf("erro ao gravar auditoria: %v", err)
	}
}
