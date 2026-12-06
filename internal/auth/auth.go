package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"taskflow/internal/audit"
	"taskflow/internal/database"
	"taskflow/internal/httpx"
)

type Handler struct {
	DB        *sql.DB
	JWTSecret []byte
	Audit     *audit.Logger
}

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

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}

	name := strings.TrimSpace(body.Name)
	email := strings.ToLower(strings.TrimSpace(body.Email))

	if len([]rune(name)) < 2 {
		httpx.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "O nome deve ter pelo menos 2 caracteres.")
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Informe um e-mail válido.")
		return
	}
	if len(body.Password) < 6 {
		httpx.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "A senha deve ter pelo menos 6 caracteres.")
		return
	}

	var exists bool
	if err := h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE email = ?)", email).Scan(&exists); err != nil {
		httpx.InternalError(w, err)
		return
	}
	if exists {
		httpx.WriteError(w, http.StatusConflict, "EMAIL_ALREADY_EXISTS", "Este e-mail já está cadastrado.")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}

	createdAt := time.Now().UTC().Format(database.TimeLayout)
	result, err := h.DB.Exec(
		"INSERT INTO users (name, email, password_hash, created_at) VALUES (?, ?, ?, ?)",
		name, email, string(hash), createdAt,
	)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	id, err := result.LastInsertId()
	if err != nil {
		httpx.InternalError(w, err)
		return
	}

	user := User{ID: strconv.FormatInt(id, 10), Name: name, Email: email, CreatedAt: createdAt}
	h.respondWithToken(w, http.StatusCreated, user, "register")
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}

	email := strings.ToLower(strings.TrimSpace(body.Email))

	var user User
	var hash string
	err := h.DB.QueryRow(
		"SELECT id, name, email, created_at, password_hash FROM users WHERE email = ?", email,
	).Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt, &hash)

	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Password)) != nil {
		httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}

	h.respondWithToken(w, http.StatusOK, user, "login")
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, err := h.findUser(UserID(r))
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Usuário da sessão não encontrado.")
		return
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]User{"user": user})
}

func (h *Handler) findUser(id string) (User, error) {
	var user User
	err := h.DB.QueryRow("SELECT id, name, email, created_at FROM users WHERE id = ?", id).
		Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt)
	return user, err
}

func (h *Handler) respondWithToken(w http.ResponseWriter, status int, user User, action string) {
	claims := jwt.RegisteredClaims{
		Subject:   user.ID,
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(h.JWTSecret)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}

	h.Audit.Log(user.ID, action, "")
	httpx.WriteJSON(w, status, authResponse{Token: token, User: user})
}

func (h *Handler) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenString, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Faça login para continuar.")
			return
		}

		var claims jwt.RegisteredClaims
		_, err := jwt.ParseWithClaims(tokenString, &claims, func(*jwt.Token) (any, error) {
			return h.JWTSecret, nil
		}, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Sessão expirada ou inválida. Faça login novamente.")
			return
		}

		ctx := context.WithValue(r.Context(), ctxKey{}, claims.Subject)
		next(w, r.WithContext(ctx))
	}
}

func UserID(r *http.Request) string {
	return r.Context().Value(ctxKey{}).(string)
}
