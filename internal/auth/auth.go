package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/skudra-go/ant"
	"golang.org/x/crypto/bcrypt"

	"taskflow/internal/audit"
	"taskflow/internal/database"
	"taskflow/internal/httpx"
)

type Handler struct {
	DB        *database.AppDB
	JWTSecret []byte
	Audit     *audit.Logger
}

type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	CreatedAt string `json:"createdAt"`
}

func toUser(u *database.User) User {
	return User{
		ID:        strconv.FormatInt(u.ID, 10),
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: u.CreatedAt.String(),
	}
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

	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}

	user := &database.User{Name: name, Email: email, PasswordHash: string(hash), CreatedAt: database.Now()}
	err = h.DB.Users.Insert(r.Context(), user)
	if ant.IsUniqueViolation(err) {
		httpx.WriteError(w, http.StatusConflict, "EMAIL_ALREADY_EXISTS", "Este e-mail já está cadastrado.")
		return
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}

	h.respondWithToken(w, http.StatusCreated, toUser(user), "register")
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

	user, err := h.DB.Users.Where(ant.Eq(&database.Users.Email, email)).Single(r.Context())
	if errors.Is(err, ant.ErrNotFound) {
		httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Password)) != nil {
		httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "E-mail ou senha incorretos.")
		return
	}

	h.respondWithToken(w, http.StatusOK, toUser(user), "login")
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, err := h.findUser(r.Context(), UserID(r))
	if errors.Is(err, ant.ErrNotFound) {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Usuário da sessão não encontrado.")
		return
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]User{"user": toUser(user)})
}

func (h *Handler) findUser(ctx context.Context, id string) (*database.User, error) {
	key, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, ant.ErrNotFound
	}
	return h.DB.Users.Find(ctx, key)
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
