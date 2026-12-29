package keyitem

import (
	"slices"
	"strings"
)

// KeyItem represents a secret item from any backend.
type KeyItem struct {
	// Title is the raw item title from the backend (e.g. "OPENAI_API_KEY-myapp").
	Title string
	// EnvVar is the derived environment variable name (e.g. "OPENAI_API_KEY").
	EnvVar string
	// Projects are the project names extracted from the suffix, comma-separated.
	// e.g. "myapp" or ["web", "api"] from title "KEY-web,api".
	Projects []string
}

// HasProject reports whether the item is assigned to at least one project.
func (k KeyItem) HasProject() bool {
	return len(k.Projects) > 0
}

// ProjectString returns the projects joined by comma for display.
func (k KeyItem) ProjectString() string {
	return strings.Join(k.Projects, ",")
}

// Parse creates a KeyItem from a raw title string.
// Convention: everything before the first "-" is the env var name,
// everything after is comma-separated project names.
func Parse(title string) KeyItem {
	return parse(title, nil)
}

func parse(title string, projects []string) KeyItem {
	env, raw, _ := strings.Cut(title, "-")
	item := KeyItem{Title: title, EnvVar: env}
	if raw == "" {
		return item
	}

	for part := range strings.SplitSeq(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			projects = append(projects, p)
		}
	}
	if n := len(projects); n > 0 {
		// Appending to one item must never overwrite the next item's tags.
		item.Projects = projects[:n:n]
	}
	return item
}

// ParseAll creates KeyItems from a slice of raw titles.
func ParseAll(titles []string) []KeyItem {
	// Reserve the tags together instead of allocating a slice per title.
	n := 0
	for _, title := range titles {
		if _, raw, _ := strings.Cut(title, "-"); raw != "" {
			n += 1 + strings.Count(raw, ",")
		}
	}
	projects := make([]string, n)
	items := make([]KeyItem, len(titles))
	for i, t := range titles {
		items[i] = parse(t, projects[:0])
		projects = projects[len(items[i].Projects):]
	}
	return items
}

// ParseProject filters the freshly parsed items in place, keeping title order.
// An empty project selects untagged keys.
func ParseProject(titles []string, project string) []KeyItem {
	return slices.DeleteFunc(ParseAll(titles), func(item KeyItem) bool {
		if project == "" {
			return item.HasProject()
		}
		return !slices.Contains(item.Projects, project)
	})
}

// EnvVarNames returns a slice of env var names from the items.
func EnvVarNames(items []KeyItem) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.EnvVar
	}
	return names
}
