package idempotency

import (
	"context"
	"sync"
	"time"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

const KeyHeader = "x-idempotency-key"

func Key(ctx context.Context) string {
	if md, _ := metadata.FromIncomingContext(ctx); len(md.Get(KeyHeader)) > 0 {
		return md.Get(KeyHeader)[0]
	}
	return ""
}

type Store struct {
	mu      sync.Mutex
	entries map[string]entry
	ttl     time.Duration
}

type entry struct {
	payload   []byte
	expiresAt time.Time
}

func New(ttl time.Duration) *Store {
	s := &Store{entries: make(map[string]entry), ttl: ttl}
	go s.gc()
	return s
}

func (s *Store) Get(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[key]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.payload, true
}

func (s *Store) Set(key string, payload []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[key] = entry{payload: payload, expiresAt: time.Now().Add(s.ttl)}
}

func (s *Store) gc() {
	ticker := time.NewTicker(s.ttl)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		s.mu.Lock()
		for k, e := range s.entries {
			if now.After(e.expiresAt) {
				delete(s.entries, k)
			}
		}
		s.mu.Unlock()
	}
}

// Replay unmarshals proto.Message to "out" based on given key and returns result true/false
func (s *Store) Replay(key string, out proto.Message) bool {
	if key == "" {
		return false
	}
	payload, ok := s.Get(key)
	if !ok || proto.Unmarshal(payload, out) != nil {
		return false
	}
	return true
}

func (s *Store) Remember(key string, resp proto.Message) {
	if key == "" {
		return
	}
	if payload, err := proto.Marshal(resp); err == nil {
		s.Set(key, payload)
	}
}

// Checks if resp under the key exists
// If not catches the response and records it
// If it does just returns the cached response
func Do[T any, PT interface {
	*T
	proto.Message
}](s *Store, key string, fn func() (*T, error)) (*T, error) {
	if key != "" {
		var cached T
		if s.Replay(key, PT(&cached)) {
			return &cached, nil
		}
	}
	resp, err := fn()
	if err != nil {
		return nil, err
	}
	s.Remember(key, PT(resp))
	return resp, nil
}
