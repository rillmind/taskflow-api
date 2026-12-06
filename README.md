# TaskFlow API

Back-end em Go (só `net/http`, sem framework) para o [front-end TaskFlow](https://github.com/gugiaa/TaskFlow), seguindo o `CONTRATO_API_RAUL.md`.

- **SQLite** (relacional): tabelas `users` e `task_audit` (`user_id` é FK para `users.id`).
- **MongoDB** (não relacional): coleção `tasks`, com subtarefas ligadas pelo `parentId`.

Dependências: drivers do SQLite (`modernc.org/sqlite`, sem CGO) e do Mongo, `bcrypt` para senhas e `golang-jwt` para o token.

## Rodando

### Com Docker (API + Mongo)

```bash
docker compose up -d --build
```

A API fica em `http://localhost:3333/api`. O banco SQLite fica no volume `api-data` e o Mongo no volume `mongo-data`.

### Local (sem Docker para a API)

```bash
docker compose up -d mongo
go run ./cmd/taskflow
```

## Variáveis de ambiente

| Variável | Padrão |
|---|---|
| `PORT` | `3333` |
| `SQLITE_PATH` | `data/taskflow.db` |
| `MONGO_URI` | `mongodb://localhost:27017` |
| `MONGO_DB` | `taskflow` |
| `JWT_SECRET` | `troque-este-segredo` |
| `CORS_ORIGIN` | `http://localhost:5173` |

## Ligando o front

No `frontend/.env` do TaskFlow:

```env
VITE_API_URL=http://localhost:3333/api
VITE_USE_MOCK=false
```

## Arquivos

| Arquivo | O que tem |
|---|---|
| `cmd/taskflow/main.go` | configuração, conexões e rotas |
| `cmd/taskflow/db.go` | abertura do SQLite (com o schema) e do Mongo |
| `cmd/taskflow/http.go` | helpers de JSON, formato de erro e CORS |
| `cmd/taskflow/auth.go` | cadastro, login, `/auth/me`, JWT e auditoria |
| `cmd/taskflow/tasks.go` | CRUD de tarefas e regras de subtarefa |

## Rotas

| Método | Rota | Auth |
|---|---|---|
| POST | `/api/auth/register` | não |
| POST | `/api/auth/login` | não |
| GET | `/api/auth/me` | sim |
| GET | `/api/tasks?status=&priority=&search=` | sim |
| POST | `/api/tasks` | sim |
| GET | `/api/tasks/{id}` | sim |
| PATCH | `/api/tasks/{id}` | sim |
| DELETE | `/api/tasks/{id}` | sim |

Erros sempre no formato `{"error": {"code": "...", "message": "..."}}`. Além dos códigos do contrato, a API usa `VALIDATION_ERROR` (400), `INVALID_BODY` (400), `UNAUTHORIZED` (401), `NOT_FOUND` (404) e `INTERNAL_ERROR` (500).
