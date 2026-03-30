package snippets

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Snippet holds shared text data.
type Snippet struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Content   string    `json:"content,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Store provides in-memory snippet storage with auto-expiry.
type Store struct {
	mu       sync.RWMutex
	snippets map[string]*Snippet
	maxCount int
	maxSize  int
}

func NewStore(maxCount, maxSize int) *Store {
	s := &Store{
		snippets: make(map[string]*Snippet),
		maxCount: maxCount,
		maxSize:  maxSize,
	}
	go s.cleanupLoop()
	return s
}

func (s *Store) Create(label, content string, ttl time.Duration) (*Snippet, error) {
	if len(content) > s.maxSize {
		return nil, fmt.Errorf("snippet exceeds max size of %d bytes", s.maxSize)
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}

	id, err := generateID()
	if err != nil {
		return nil, fmt.Errorf("generate ID: %w", err)
	}

	snippet := &Snippet{
		ID:        id,
		Label:     label,
		Content:   content,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(ttl),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.snippets) >= s.maxCount {
		return nil, fmt.Errorf("snippet limit reached (%d)", s.maxCount)
	}

	s.snippets[id] = snippet
	return snippet, nil
}

func (s *Store) Get(id string) (*Snippet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snippet, ok := s.snippets[id]
	if !ok {
		return nil, fmt.Errorf("snippet not found")
	}
	if time.Now().After(snippet.ExpiresAt) {
		return nil, fmt.Errorf("snippet expired")
	}
	return snippet, nil
}

// List returns all non-expired snippets (content omitted).
func (s *Store) List() []*Snippet {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	var result []*Snippet
	for _, sn := range s.snippets {
		if now.Before(sn.ExpiresAt) {
			result = append(result, &Snippet{
				ID:        sn.ID,
				Label:     sn.Label,
				CreatedAt: sn.CreatedAt,
				ExpiresAt: sn.ExpiresAt,
			})
		}
	}
	return result
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.snippets[id]; !ok {
		return fmt.Errorf("snippet not found")
	}
	delete(s.snippets, id)
	return nil
}

func (s *Store) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for id, sn := range s.snippets {
			if now.After(sn.ExpiresAt) {
				delete(s.snippets, id)
			}
		}
		s.mu.Unlock()
	}
}

func generateID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
