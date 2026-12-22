package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// listFreshTTL is how long a cached listing is trusted without a refresh.
	listFreshTTL = 30 * time.Second
	// listMaxAge is how long a cached listing is usable at all.
	listMaxAge = 7 * 24 * time.Hour
	// maxParallelGets bounds the number of concurrent op processes.
	maxParallelGets = 8
)

// OnePassword reads secrets through the op CLI. Every op call is a slow round
// trip, so the item listing (titles and IDs, never secrets) is cached on disk.
type OnePassword struct {
	Vault string
	Field string

	mu sync.Mutex
	// ids maps item titles to IDs. Titles used by several items are left out.
	ids map[string]string
	// authorized is set once an op call has succeeded in this process.
	authorized bool
}

type opItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type opField struct {
	Value string `json:"value"`
}

func NewOnePassword(vault, field string) *OnePassword {
	return &OnePassword{Vault: vault, Field: field}
}

func (op *OnePassword) ListItems() ([]string, error) {
	if titles, fresh, ok := op.CachedItems(); ok && fresh {
		return titles, nil
	}
	return op.Refresh()
}

func (op *OnePassword) CachedItems() (titles []string, fresh, ok bool) {
	items, age, ok := op.readCache()
	if !ok {
		return nil, false, false
	}
	return op.remember(items), age <= listFreshTTL, true
}

func (op *OnePassword) Refresh() ([]string, error) {
	out, err := op.run("item", "list", "--format=json")
	if err != nil {
		return nil, fmt.Errorf("op item list failed: %w", err)
	}

	var items []opItem
	if err := json.Unmarshal(out, &items); err != nil {
		return nil, fmt.Errorf("failed to parse op output: %w", err)
	}

	op.writeCache(items) // best effort
	return op.remember(items), nil
}

// GetSecrets fetches secrets in parallel. Until op has succeeded once in this
// process the first fetch runs alone, so that a locked 1Password asks for
// authorization once rather than once per key.
func (op *OnePassword) GetSecrets(titles []string) ([]string, error) {
	secrets := make([]string, len(titles))
	errs := make([]error, len(titles))

	start := 0
	if len(titles) > 0 && !op.isAuthorized() {
		var err error
		if secrets[0], err = op.getSecret(titles[0]); err != nil {
			return nil, err
		}
		start = 1
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, maxParallelGets)
	for i := start; i < len(titles); i++ {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			secrets[i], errs[i] = op.getSecret(titles[i])
		})
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return secrets, nil
}

func (op *OnePassword) getSecret(title string) (string, error) {
	id := op.itemID(title)
	secret, err := op.fetch(id)
	if err != nil && id != title && strings.Contains(err.Error(), "isn't an item") {
		// The cached ID is outdated, e.g. the item was recreated or moved.
		secret, err = op.fetch(title)
	}
	if err != nil {
		return "", fmt.Errorf("fetching %s: %w", title, err)
	}
	return secret, nil
}

// fetch reads the configured field of an item given by ID or title.
// op resolves IDs faster than titles.
func (op *OnePassword) fetch(item string) (string, error) {
	// JSON, because the plain output CSV-quotes values with special characters.
	out, err := op.run("item", "get", item, "--fields", op.Field, "--reveal", "--format=json")
	if err != nil {
		return "", fmt.Errorf("op item get failed: %w", err)
	}
	return parseFields(out)
}

// parseFields extracts the value from "op item get --fields" JSON: an object
// for a single field, an array for several, which are joined by commas.
func parseFields(out []byte) (string, error) {
	var fields []opField
	if err := json.Unmarshal(out, &fields); err != nil {
		var field opField
		if err := json.Unmarshal(out, &field); err != nil {
			// Don't wrap: the message must not carry parts of a secret.
			return "", errors.New("failed to parse op item get output")
		}
		fields = []opField{field}
	}

	values := make([]string, len(fields))
	for i, f := range fields {
		values[i] = f.Value
	}
	return strings.TrimSpace(strings.Join(values, ",")), nil
}

// run executes op, scoped to the configured vault, and returns its stdout.
func (op *OnePassword) run(args ...string) ([]byte, error) {
	if op.Vault != "" {
		args = append(args, "--vault", op.Vault)
	}

	out, err := exec.Command("op", args...).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, errors.New(strings.TrimSpace(string(exitErr.Stderr)))
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("op not found; install 1Password CLI: https://developer.1password.com/docs/cli")
		}
		return nil, err
	}

	op.mu.Lock()
	op.authorized = true
	op.mu.Unlock()
	return out, nil
}

func (op *OnePassword) isAuthorized() bool {
	op.mu.Lock()
	defer op.mu.Unlock()
	return op.authorized
}

// itemID returns the ID for a title, or the title itself if the ID is unknown
// or ambiguous, in which case op reports the ambiguity.
func (op *OnePassword) itemID(title string) string {
	op.mu.Lock()
	defer op.mu.Unlock()
	if id := op.ids[title]; id != "" {
		return id
	}
	return title
}

// remember records the item IDs and returns the titles.
func (op *OnePassword) remember(items []opItem) []string {
	titles := make([]string, len(items))
	ids := make(map[string]string, len(items))
	for i, item := range items {
		titles[i] = item.Title
		if _, dup := ids[item.Title]; dup {
			ids[item.Title] = ""
		} else {
			ids[item.Title] = item.ID
		}
	}

	op.mu.Lock()
	op.ids = ids
	op.mu.Unlock()
	return titles
}

func (op *OnePassword) cachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	name := "_default"
	if op.Vault != "" {
		name = url.PathEscape(op.Vault)
	}
	// The same vault name can exist in several accounts.
	if account := os.Getenv("OP_ACCOUNT"); account != "" {
		name += "@" + url.PathEscape(account)
	}
	return filepath.Join(dir, "export-key", "items-"+name+".json")
}

func (op *OnePassword) readCache() (items []opItem, age time.Duration, ok bool) {
	path := op.cachePath()
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, false
	}
	age = time.Since(info.ModTime())
	if age > listMaxAge {
		return nil, 0, false
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, false
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, 0, false
	}
	return items, age, true
}

// writeCache replaces the cache atomically, as other instances may read it.
func (op *OnePassword) writeCache(items []opItem) {
	path := op.cachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	data, err := json.Marshal(items)
	if err != nil {
		return
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "items-*.tmp") // mode 0600
	if err != nil {
		return
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
}
