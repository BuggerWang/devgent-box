package vault

import (
	"sync"
	"time"
)

// EphemeralEntry stores a short-lived credential (e.g. bastion temporary token)
// strictly in memory with automatic TTL expiration. Never written to disk.
type EphemeralEntry struct {
	Secret    string
	ExpiresAt time.Time
}

type EphemeralStatus struct {
	Active       bool   `json:"active"`
	ExpiresAt    string `json:"expires_at,omitempty"`
	RemainingSec int64  `json:"remaining_sec"`
}

type EphemeralStore struct {
	mu      sync.RWMutex
	entries map[string]EphemeralEntry
}

func NewEphemeralStore() *EphemeralStore {
	return &EphemeralStore{entries: make(map[string]EphemeralEntry)}
}

func (e *EphemeralStore) Set(resourceID, secret string, ttl time.Duration) EphemeralStatus {
	if ttl <= 0 {
		ttl = 4 * time.Hour
	}
	exp := time.Now().Add(ttl)
	e.mu.Lock()
	e.entries[resourceID] = EphemeralEntry{Secret: secret, ExpiresAt: exp}
	e.mu.Unlock()
	return EphemeralStatus{
		Active:       true,
		ExpiresAt:    exp.UTC().Format(time.RFC3339),
		RemainingSec: int64(ttl.Seconds()),
	}
}

func (e *EphemeralStore) Get(resourceID string) (string, bool) {
	e.mu.RLock()
	ent, ok := e.entries[resourceID]
	e.mu.RUnlock()
	if !ok {
		return "", false
	}
	if time.Now().After(ent.ExpiresAt) {
		e.Delete(resourceID)
		return "", false
	}
	return ent.Secret, true
}

func (e *EphemeralStore) Status(resourceID string) EphemeralStatus {
	e.mu.RLock()
	ent, ok := e.entries[resourceID]
	e.mu.RUnlock()
	if !ok {
		return EphemeralStatus{}
	}
	rem := time.Until(ent.ExpiresAt)
	if rem <= 0 {
		e.Delete(resourceID)
		return EphemeralStatus{}
	}
	return EphemeralStatus{
		Active:       true,
		ExpiresAt:    ent.ExpiresAt.UTC().Format(time.RFC3339),
		RemainingSec: int64(rem.Seconds()),
	}
}

func (e *EphemeralStore) Delete(resourceID string) {
	e.mu.Lock()
	delete(e.entries, resourceID)
	e.mu.Unlock()
}
