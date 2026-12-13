package httpapi

import (
	"net/http"

	"github.com/dh-kam/agent-room/internal/adapter/sqlite"
	"github.com/dh-kam/agent-room/internal/usecase"
)

// openTestHub wires the real graph the way bootstrap does.
func openTestHub(dbPath, adminToken string) (http.Handler, error) {
	h, _, err := openTestHubStore(dbPath, adminToken)
	return h, err
}

func openTestHubStore(dbPath, adminToken string) (http.Handler, *sqlite.Store, error) {
	store, err := sqlite.Open(dbPath, adminToken)
	if err != nil {
		return nil, nil, err
	}
	return Handler(usecase.NewService(store), store, store), store, nil
}
