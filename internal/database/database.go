package database

import (
	"context"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/skudra-go/ant"
	"github.com/skudra-go/ant/dialect/sqlite"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	_ "modernc.org/sqlite"
)

// TimeLayout é o formato das datas gravadas no SQLite.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// O ant não tem migrations para SQLite, então as tabelas continuam criadas por SQL.
const schema = `
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	name          TEXT NOT NULL,
	email         TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS task_audit (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	action     TEXT NOT NULL,
	task_id    TEXT,
	created_at TEXT NOT NULL
);
`

// AppDB é o banco SQLite visto pelo ant: uma tabela por model.
type AppDB struct {
	ant.Context
	Users     ant.Table[User]
	TaskAudit ant.Table[TaskAudit]
}

type User struct {
	ID           int64
	Name         string
	Email        string `ant:"unique"`
	PasswordHash string
	CreatedAt    Timestamp
}

type TaskAudit struct {
	ID        int64
	UserID    int64
	Action    string
	TaskID    *string
	CreatedAt Timestamp
}

func (TaskAudit) Configure(b *ant.ModelBuilder[TaskAudit]) {
	b.Table("task_audit")
}

// Probes: &Users.Email nomeia a coluna users.email nas consultas.
var (
	Users      = ant.Fields[User]()
	TaskAudits = ant.Fields[TaskAudit]()
)

// Timestamp grava a data como TEXT no formato TimeLayout, o mesmo dos dados já existentes.
// Um time.Time puro não serve: o driver só converte colunas DATETIME, e as nossas são TEXT.
type Timestamp struct {
	time.Time
}

func Now() Timestamp {
	return Timestamp{time.Now().UTC().Truncate(time.Millisecond)}
}

func (t Timestamp) String() string {
	return t.UTC().Format(TimeLayout)
}

func (t Timestamp) Value() (driver.Value, error) {
	return t.String(), nil
}

func (t *Timestamp) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		t.Time = v.UTC()
		return nil
	case string:
		return t.parse(v)
	case []byte:
		return t.parse(string(v))
	default:
		return fmt.Errorf("timestamp: tipo não suportado %T", src)
	}
}

func (t *Timestamp) parse(s string) error {
	parsed, err := time.Parse(TimeLayout, s)
	if err != nil {
		return err
	}
	t.Time = parsed
	return nil
}

func OpenSQLite(ctx context.Context, path string) (*AppDB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate"
	db, err := ant.Open[AppDB](ctx, sqlite.Dialect, dsn)
	if err != nil {
		return nil, err
	}
	db.DB().SetMaxOpenConns(1)

	if _, err := db.DB().ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func OpenMongo(uri, dbName string) (*mongo.Client, *mongo.Collection, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Ping(ctx, nil); err != nil {
		return nil, nil, err
	}

	return client, client.Database(dbName).Collection("tasks"), nil
}
