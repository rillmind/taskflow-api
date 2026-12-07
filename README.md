# TaskFlow API

Back-end em Go (só `net/http`, sem framework) para o [front-end TaskFlow](https://github.com/gugiaa/TaskFlow), seguindo o `CONTRATO_API_RAUL.md`.

- **SQLite** (relacional): tabelas `users` e `task_audit` (`user_id` é FK para `users.id`).
- **MongoDB** (não relacional): coleção `tasks`, com subtarefas ligadas pelo `parentId`.

Dependências: ORM [`ant`](https://pkg.go.dev/github.com/skudra-go/ant) para o SQLite (consultas com ponteiros para os campos, sem strings), drivers do SQLite (`modernc.org/sqlite`, sem CGO) e do Mongo, `bcrypt` para senhas e `golang-jwt` para o token.

Precisa de Go 1.27 ou mais novo (o `ant` usa métodos genéricos).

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

## Estrutura

| Caminho | O que tem |
|---|---|
| `cmd/taskflow/main.go` | configuração, conexões e rotas |
| `internal/database` | abertura do SQLite (models do `ant` e schema em SQL) e do Mongo |
| `internal/httpx` | helpers de JSON, formato de erro e CORS |
| `internal/auth` | cadastro, login, `/auth/me`, JWT e middleware de autenticação |
| `internal/audit` | gravação da auditoria no SQLite (`task_audit`) |
| `internal/tasks` | CRUD de tarefas e regras de subtarefa |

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
