package backend

import "errors"

// ErrNotFound is returned by GetSecrets if an item doesn't exist, for example
// because it was renamed since it was listed.
var ErrNotFound = errors.New("key not found")

// Backend is the interface for secret storage providers.
type Backend interface {
	// ListItems returns all item titles from the backend.
	ListItems() ([]string, error)
	// GetSecrets fetches the secret values for the given item titles,
	// returned in the same order. It fails if any one of them fails.
	GetSecrets(titles []string) ([]string, error)
}

// Cached is implemented by backends whose listing is slow enough that callers
// may want to act on a possibly outdated one and refresh it afterwards.
type Cached interface {
	Backend
	// CachedItems returns the last known item titles. ok is false if there is
	// no usable cache. fresh is false if the listing should be refreshed.
	CachedItems() (titles []string, fresh, ok bool)
	// Refresh lists items from the backend, bypassing and updating the cache.
	Refresh() ([]string, error)
}
