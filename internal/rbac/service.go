package rbac

import (
	"context"
	"sync"
	"time"
)

type permissionKey struct {
	tenantID, membershipID string
	version                int64
}

type cacheEntry struct {
	codes   map[string]struct{}
	expires time.Time
}

type permissionRepository interface {
	permissions(ctx context.Context, tenantID, userID string, cached func(permissionKey) (cacheEntry, bool)) (permissionKey, cacheEntry, error)
}

type Service struct {
	repo  permissionRepository
	mu    sync.Mutex
	cache map[permissionKey]cacheEntry
}

func NewService(repo permissionRepository) *Service {
	return &Service{repo: repo, cache: make(map[permissionKey]cacheEntry)}
}

func (s *Service) Allows(ctx context.Context, tenantID, userID, code string) (bool, error) {
	key, entry, err := s.repo.permissions(ctx, tenantID, userID, s.cached)
	if err != nil {
		return false, err
	}
	if entry.codes == nil {
		return false, nil
	}
	if entry.expires.IsZero() {
		entry.expires = time.Now().Add(time.Minute)
		s.mu.Lock()
		if len(s.cache) >= 1024 {
			clear(s.cache)
		}
		s.cache[key] = entry
		s.mu.Unlock()
	}
	_, allowed := entry.codes[code]
	return allowed, nil
}

func (s *Service) cached(key permissionKey) (cacheEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if ok && !time.Now().Before(entry.expires) {
		delete(s.cache, key)
		return cacheEntry{}, false
	}
	return entry, ok
}
