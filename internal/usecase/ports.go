package usecase

import (
	"database/sql"

	"github.com/dh-kam/agent-room/internal/domain"
)

// Small ports (ISP): each consumer depends only on what it uses.
// Adapters implement them; bootstrap is the only composition root.

// Store is the persistence port. The SQLite adapter implements it.
type Store interface {
	DB() *sql.DB
}

// Authenticator resolves a bearer token to a token-bound identity.
type Authenticator interface {
	Authenticate(token string) *domain.Identity
}

// TokenIssuer creates agent tokens (admin only at the HTTP layer).
type TokenIssuer interface {
	IssueToken(agent, workspace, role, machine string) (string, error)
}
