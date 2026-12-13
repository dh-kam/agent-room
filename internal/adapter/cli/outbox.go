package cli

// Offline outbox (batch 6): quota reports and wake pointers produced while
// the hub is unreachable are appended to a local JSONL file and replayed in
// order on reconnect. Every entry carries an idempotency key; the hub
// deduplicates on it, so replaying after a crash mid-flush is safe.
// Local-only for now: this is the multi-machine structure, not a deployment.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type outboxEntry struct {
	Key      string         `json:"key"`  // idempotency key, unique per entry
	Kind     string         `json:"kind"` // quota | wake
	Path     string         `json:"path"` // hub API path
	Body     map[string]any `json:"body"`
	Created  float64        `json:"created"`
	Attempts int            `json:"attempts"`
}

type outbox struct {
	path string
}

func (o *outbox) load() ([]outboxEntry, error) {
	f, err := os.Open(o.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []outboxEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e outboxEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("outbox corrupt line: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

func (o *outbox) save(entries []outboxEntry) error {
	if dir := filepath.Dir(o.path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp := o.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, o.path)
}

// enqueue appends unless the key is already queued. Returns true if added.
func (o *outbox) enqueue(e outboxEntry) (bool, error) {
	entries, err := o.load()
	if err != nil {
		return false, err
	}
	for _, old := range entries {
		if old.Key == e.Key {
			return false, nil
		}
	}
	if e.Created == 0 {
		e.Created = float64(time.Now().UnixNano()) / 1e9
	}
	entries = append(entries, e)
	return true, o.save(entries)
}

func (o *outbox) len() int {
	entries, err := o.load()
	if err != nil {
		return -1
	}
	return len(entries)
}

// flush sends queued entries in order, stopping at the first failure so
// ordering is preserved. Sent entries are removed; the failed entry's
// attempt count is bumped. Returns how many were sent.
func (o *outbox) flush(send func(outboxEntry) error) (int, error) {
	entries, err := o.load()
	if err != nil {
		return 0, err
	}
	sent := 0
	for sent < len(entries) {
		if err := send(entries[sent]); err != nil {
			entries[sent].Attempts++
			_ = o.save(entries[sent:])
			return sent, err
		}
		sent++
	}
	if sent > 0 {
		if err := o.save(nil); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
