package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Entry is everything we know about one game page.
type Entry struct {
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Cover     string    `json:"cover"`
	Console   string    `json:"console"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	FetchedAt time.Time `json:"fetched_at,omitempty"`
	Details   *Details  `json:"details,omitempty"`
}

type Store struct {
	mu      sync.RWMutex
	path    string
	Entries map[string]*Entry `json:"entries"`
}

func LoadStore(path string) (*Store, error) {
	s := &Store{path: path, Entries: map[string]*Entry{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	if s.Entries == nil {
		s.Entries = map[string]*Entry{}
	}
	return s, nil
}

// Save writes the store atomically (temp file + rename).
func (s *Store) Save() error {
	if s.path == "" {
		return nil
	}
	s.mu.RLock()
	b, err := json.MarshalIndent(s, "", "  ")
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Snapshot returns copies of all entries.
func (s *Store) Snapshot() []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Entry, 0, len(s.Entries))
	for _, e := range s.Entries {
		out = append(out, *e)
	}
	return out
}
