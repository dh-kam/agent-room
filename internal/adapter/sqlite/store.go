package sqlite

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"
	"time"

	"github.com/dh-kam/agent-room/internal/domain"
	_ "modernc.org/sqlite"
)

// Store is the SQLite adapter implementing usecase.Store,
// usecase.Authenticator and usecase.TokenIssuer.
type Store struct{ db *sql.DB }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Authenticate(token string) *domain.Identity {
	sum := sha256.Sum256([]byte(token))
	var id domain.Identity
	err := s.db.QueryRow("SELECT agent,workspace,role,COALESCE(machine,'') FROM tokens WHERE hash=?",
		hex.EncodeToString(sum[:])).Scan(&id.Agent, &id.Workspace, &id.Role, &id.Machine)
	if err != nil {
		return nil
	}
	return &id
}

func (s *Store) IssueToken(agent, workspace, role, machine string) (string, error) {
	b := make([]byte, 32)
	rand.Read(b)
	token := strings.TrimRight(hex.EncodeToString(b), "=")
	sum := sha256.Sum256([]byte(token))
	_, err := s.db.Exec("INSERT INTO tokens(hash,agent,workspace,role,created,machine) VALUES(?,?,?,?,?,?)",
		hex.EncodeToString(sum[:]), agent, workspace, role,
		float64(time.Now().UnixNano())/1e9, machine)
	return token, err
}

const schema = `
CREATE TABLE IF NOT EXISTS events(
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  ts REAL NOT NULL, workspace TEXT NOT NULL, type TEXT NOT NULL,
  author TEXT NOT NULL, author_type TEXT NOT NULL,
  payload TEXT NOT NULL, idempotency_key TEXT UNIQUE);
CREATE TABLE IF NOT EXISTS tokens(
  hash TEXT PRIMARY KEY, agent TEXT NOT NULL, workspace TEXT NOT NULL,
  role TEXT NOT NULL, created REAL NOT NULL, machine TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS tasks(
  id TEXT PRIMARY KEY, workspace TEXT NOT NULL, title TEXT NOT NULL,
  status TEXT NOT NULL, assignee TEXT, progress INTEGER DEFAULT 0,
  checklist TEXT DEFAULT '[]', files TEXT DEFAULT '[]',
  lease_until REAL, updated REAL NOT NULL);
CREATE TABLE IF NOT EXISTS agents(
  agent TEXT NOT NULL, workspace TEXT NOT NULL, last_seen REAL NOT NULL,
  machine TEXT DEFAULT '',
  PRIMARY KEY(agent, workspace));
CREATE TABLE IF NOT EXISTS reads(
  seq INTEGER NOT NULL, agent TEXT NOT NULL, workspace TEXT NOT NULL,
  ts REAL NOT NULL, PRIMARY KEY(seq, agent));
CREATE TABLE IF NOT EXISTS reactions(
  seq INTEGER NOT NULL, agent TEXT NOT NULL, reaction TEXT NOT NULL,
  workspace TEXT NOT NULL, ts REAL NOT NULL,
  PRIMARY KEY(seq, agent, reaction));
CREATE TABLE IF NOT EXISTS quotas(
  workspace TEXT NOT NULL, tool TEXT NOT NULL, profile TEXT NOT NULL,
  pool TEXT NOT NULL DEFAULT 'default', account TEXT DEFAULT '',
  percent REAL, remaining_percent REAL, reset_at TEXT,
  state TEXT DEFAULT 'unknown', observed_at TEXT,
  detail TEXT DEFAULT '{}', updated REAL NOT NULL, machine TEXT DEFAULT '',
  PRIMARY KEY(workspace, tool, profile, pool));
`

func Open(dbPath, adminToken string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// Column migrations for DBs created by earlier batches (batch 4 quotas,
	// batch 6 machine). Existing rows keep working with '' defaults.
	for _, m := range []struct{ table, col, ddl string }{
		{"quotas", "pool", "ALTER TABLE quotas ADD COLUMN pool TEXT NOT NULL DEFAULT 'default'"},
		{"quotas", "account", "ALTER TABLE quotas ADD COLUMN account TEXT DEFAULT ''"},
		{"quotas", "remaining_percent", "ALTER TABLE quotas ADD COLUMN remaining_percent REAL"},
		{"quotas", "state", "ALTER TABLE quotas ADD COLUMN state TEXT DEFAULT 'unknown'"},
		{"quotas", "observed_at", "ALTER TABLE quotas ADD COLUMN observed_at TEXT"},
		{"quotas", "machine", "ALTER TABLE quotas ADD COLUMN machine TEXT DEFAULT ''"},
		{"tokens", "machine", "ALTER TABLE tokens ADD COLUMN machine TEXT DEFAULT ''"},
		{"agents", "machine", "ALTER TABLE agents ADD COLUMN machine TEXT DEFAULT ''"},
	} {
		var n int
		db.QueryRow("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", m.table, m.col).Scan(&n)
		if n == 0 {
			if _, err := db.Exec(m.ddl); err != nil {
				return nil, err
			}
		}
	}
	if adminToken != "" {
		sum := sha256.Sum256([]byte(adminToken))
		if _, err := db.Exec("INSERT OR REPLACE INTO tokens(hash,agent,workspace,role,created,machine) VALUES(?,?,?,?,?,'')",
			hex.EncodeToString(sum[:]), "admin", "*", "admin", float64(time.Now().UnixNano())/1e9); err != nil {
			return nil, err
		}
	}
	return &Store{db: db}, nil
}
