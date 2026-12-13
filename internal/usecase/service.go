package usecase

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// Service is the hub use-case layer: messages, tasks, reactions, quotas.
// It depends only on the Store port and domain rules (DIP).
// Responsibilities are split by file: events, sync, messages, tasks,
// quota_wake, tools, attention.
type Service struct {
	store Store
	mu    sync.Mutex
}

func NewService(store Store) *Service { return &Service{store: store} }

func nowFloat() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(
		hex.EncodeToString(b), "+", "-"), "/", "_"), "=")
}

var _ = randToken
