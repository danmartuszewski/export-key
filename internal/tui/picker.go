package tui

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/danmartuszewski/export-key/internal/keyitem"
)

const (
	pageSize      = 10
	initialHeight = 24
)

// PickerResult contains what the user selected.
type PickerResult struct {
	// Item is set when a single item is selected (enter without space selections).
	Item keyitem.KeyItem
	// Items is set when multiple items are selected via space.
	Items []keyitem.KeyItem
	// Index of the single selected item.
	Index    int
	Canceled bool
}

// RunPicker shows the interactive TUI picker on stderr and returns the selection.
// If refresh is not nil it runs in the background, and the items it returns
// replace the initial ones while the picker is open.
func RunPicker(items []keyitem.KeyItem, version string, refresh func() ([]keyitem.KeyItem, error)) (PickerResult, error) {
	m := newModel(items, version)
	m.refresh = refresh

	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))

	finalModel, err := p.Run()
	if err != nil {
		return PickerResult{Canceled: true}, err
	}

	fm := finalModel.(model)
	return fm.result, nil
}

type model struct {
	items    []keyitem.KeyItem
	filtered []int // indices into items
	cursor   int
	filter   string
	version  string
	result   PickerResult
	quitting bool
	selected map[int]bool // indices of space-selected items

	maxEnvLen   int
	maxTitleLen int
	termHeight  int
	search      []searchText   // built on the first text filter
	rows        map[int]string // recently rendered rows without the cursor or checkbox

	refresh func() ([]keyitem.KeyItem, error)
	// itemGone is set when a refresh removed the item under the cursor or a
	// selected one. The next enter is ignored, as it may be meant for that item.
	itemGone bool
}

// itemsMsg carries refreshed items into the running picker.
type itemsMsg []keyitem.KeyItem

func newModel(items []keyitem.KeyItem, version string) model {
	indices := make([]int, len(items))
	maxEnv, maxTitle := 0, 0
	for i, item := range items {
		indices[i] = i
		if len(item.EnvVar) > maxEnv {
			maxEnv = len(item.EnvVar)
		}
		if len(item.Title) > maxTitle {
			maxTitle = len(item.Title)
		}
	}

	return model{
		items:       items,
		filtered:    indices,
		version:     version,
		maxEnvLen:   maxEnv,
		maxTitleLen: maxTitle,
		rows:        make(map[int]string),
		selected:    make(map[int]bool),
		result:      PickerResult{Canceled: true},
	}
}

func (m model) Init() tea.Cmd {
	if m.refresh == nil {
		return nil
	}
	return func() tea.Msg {
		items, err := m.refresh()
		if err != nil {
			// Keep the current items. A persisting problem, such as a locked
			// vault, is reported when the secret is fetched.
			return nil
		}
		return itemsMsg(items)
	}
}

// setItems replaces the items, keeping the filter, the space selections and
// the item under the cursor.
func (m model) setItems(items []keyitem.KeyItem) model {
	current := ""
	if len(m.filtered) > 0 {
		current = m.items[m.filtered[m.cursor]].Title
	}
	selected := make(map[string]bool, len(m.selected))
	for idx := range m.selected {
		selected[m.items[idx].Title] = true
	}

	next := newModel(items, m.version)
	next.refresh = m.refresh
	next.termHeight = m.termHeight
	next.filter = m.filter
	// A numeric filter moves the cursor instead of narrowing the list.
	if _, err := strconv.Atoi(m.filter); m.filter != "" && err != nil {
		next.applyFilter()
	}
	if len(selected) > 0 {
		for i, item := range items {
			if selected[item.Title] {
				next.selected[i] = true
			}
		}
	}
	next.itemGone = m.itemGone || len(next.selected) < len(selected)
	next.cursor = min(m.cursor, max(0, len(next.filtered)-1))
	found := false
	for i, idx := range next.filtered {
		if items[idx].Title == current {
			next.cursor = i
			found = true
			break
		}
	}
	if len(m.filtered) > 0 && !found {
		next.itemGone = true
	}
	return next
}

// selectedItems receives unique indices in display order. When all items
// are selected the original list is already the result.
func (m model) selectedItems(indices []int) []keyitem.KeyItem {
	if len(indices) == len(m.items) {
		return m.items
	}
	items := make([]keyitem.KeyItem, len(indices))
	for i, idx := range indices {
		items[i] = m.items[idx]
	}
	return items
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case itemsMsg:
		if m.quitting {
			return m, nil
		}
		return m.setItems(msg), nil

	case tea.WindowSizeMsg:
		m.termHeight = msg.Height
		return m, nil

	case tea.KeyPressMsg:
		key := msg.String()

		itemGone := m.itemGone
		m.itemGone = false
		if itemGone && key == "enter" {
			return m, nil
		}

		// Always handle these regardless of filter state
		switch key {
		case "ctrl+c", "esc":
			m.quitting = true
			return m, tea.Quit

		case "enter":
			if len(m.selected) > 0 {
				// Multi-select: export all space-selected items
				indices := slices.Sorted(maps.Keys(m.selected))
				m.result = PickerResult{Items: m.selectedItems(indices)}
			} else if len(m.filtered) > 0 {
				// Single select: export cursor item
				idx := m.filtered[m.cursor]
				m.result = PickerResult{
					Item:  m.items[idx],
					Index: idx,
				}
			}
			m.quitting = true
			return m, tea.Quit

		case "ctrl+a":
			// Export all visible (filtered) items
			if len(m.filtered) > 0 {
				m.result = PickerResult{Items: m.selectedItems(m.filtered)}
				m.quitting = true
				return m, tea.Quit
			}
			return m, nil

		case "space":
			// Toggle selection on current item
			if len(m.filtered) > 0 {
				idx := m.filtered[m.cursor]
				if m.selected[idx] {
					delete(m.selected, idx)
				} else {
					m.selected[idx] = true
				}
				// Move cursor down after toggling
				if m.cursor < len(m.filtered)-1 {
					m.cursor++
				}
			}
			return m, nil

		case "up":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil

		case "down":
			if m.cursor < len(m.filtered)-1 {
				m.cursor++
			}
			return m, nil

		case "pgup":
			m.cursor -= pageSize
			if m.cursor < 0 {
				m.cursor = 0
			}
			return m, nil

		case "pgdown":
			m.cursor += pageSize
			if m.cursor >= len(m.filtered) {
				m.cursor = max(0, len(m.filtered)-1)
			}
			return m, nil

		case "home":
			m.cursor = 0
			return m, nil

		case "end":
			m.cursor = max(0, len(m.filtered)-1)
			return m, nil

		case "backspace":
			if len(m.filter) > 0 {
				m.filter = m.filter[:len(m.filter)-1]
				m.applyFilter()
			}
			return m, nil
		}

		// Vim-style navigation only when not filtering
		if m.filter == "" {
			switch key {
			case "q":
				m.quitting = true
				return m, tea.Quit
			case "k":
				if m.cursor > 0 {
					m.cursor--
				}
				return m, nil
			case "j":
				if m.cursor < len(m.filtered)-1 {
					m.cursor++
				}
				return m, nil
			case "g":
				m.cursor = 0
				return m, nil
			case "G":
				m.cursor = max(0, len(m.filtered)-1)
				return m, nil
			}
		}

		// Everything else: add to filter
		if len(key) == 1 {
			m.filter += key

			// If the filter is a number, jump the cursor to that item
			// instead of fuzzy filtering. User confirms with Enter.
			if num, err := strconv.Atoi(m.filter); err == nil {
				idx := num - 1 // user sees 1-based numbers
				if idx >= 0 && idx < len(m.items) {
					// Find this item's position in the filtered list
					if i, ok := slices.BinarySearch(m.filtered, idx); ok {
						m.cursor = i
					}
				}
				return m, nil
			}

			m.applyFilter()
		}
	}

	return m, nil
}

type searchText struct {
	title, projects string
}

func (m *model) applyFilter() {
	// The initial indices have room for every match, including after backspace.
	m.filtered = m.filtered[:0]
	if m.filter == "" {
		for i := range m.items {
			m.filtered = append(m.filtered, i)
		}
		m.cursor = 0
		return
	}

	if m.search == nil {
		m.search = make([]searchText, len(m.items))
		for i, item := range m.items {
			// The title contains the env var and every individual project.
			// Multiple projects may also match after trimming spaces and
			// joining with commas (e.g. "web, api" becomes "web,api").
			m.search[i].title = strings.ToLower(item.Title)
			if len(item.Projects) > 1 {
				m.search[i].projects = strings.ToLower(item.ProjectString())
			}
		}
	}

	lower := strings.ToLower(m.filter)
	for i, text := range m.search {
		if strings.Contains(text.title, lower) || strings.Contains(text.projects, lower) {
			m.filtered = append(m.filtered, i)
		}
	}

	if m.cursor >= len(m.filtered) {
		m.cursor = max(0, len(m.filtered)-1)
	}
}

func (m model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// chromeHeight is the number of lines around the items: header and footer.
const chromeHeight = 6

// visibleRange returns the part of the filtered items that fits the terminal,
// keeping the cursor in view.
func (m model) visibleRange() (start, end int) {
	n := len(m.filtered)
	height := m.termHeight
	if height == 0 {
		// Bubble Tea renders before delivering the initial WindowSizeMsg.
		// Limit that first frame to a standard terminal instead of the full list.
		height = initialHeight
	}
	rows := max(1, height-chromeHeight)
	start = max(0, min(m.cursor-rows/2, n-rows))
	return start, min(n, start+rows)
}

func (m model) render() string {
	if m.quitting {
		return ""
	}

	var b strings.Builder

	// Header
	b.WriteString("\n  ")
	b.WriteString(titleStyle.Render("export-key"))
	if m.version != "" {
		b.WriteString("  ")
		b.WriteString(versionStyle.Render(m.version))
	}
	if len(m.selected) > 0 {
		b.WriteString("  ")
		b.WriteString(selectedCountStyle.Render(fmt.Sprintf("%d selected", len(m.selected))))
	}
	if m.itemGone {
		b.WriteString("  ")
		b.WriteString(selectedCountStyle.Render("a chosen key no longer exists, check the selection"))
	}
	b.WriteString("\n")

	// Filter prompt
	b.WriteString("  ")
	if m.filter != "" {
		b.WriteString(promptStyle.Render("/ "))
		b.WriteString(filterInputStyle.Render(m.filter))
	} else {
		b.WriteString(promptStyle.Render("/ Type to filter (or enter a number)"))
	}
	b.WriteString("\n\n")

	// Only the cursor and checkbox change on most key presses. Keep a few
	// screens of normal rows and discard them on refresh in newModel.
	start, end := m.visibleRange()
	if len(m.rows) > 2*max(m.termHeight, initialHeight) {
		clear(m.rows)
	}
	checked := checkStyle.Render("[x] ")
	unchecked := uncheckStyle.Render("[ ] ")
	for i := start; i < end; i++ {
		idx := m.filtered[i]
		isCursor := i == m.cursor
		if isCursor {
			b.WriteString(cursorStyle.Render(" > "))
		} else {
			b.WriteString("   ")
		}
		if m.selected[idx] {
			b.WriteString(checked)
		} else {
			b.WriteString(unchecked)
		}

		if isCursor {
			b.WriteString(m.renderRow(idx, true))
		} else {
			row, ok := m.rows[idx]
			if !ok {
				row = m.renderRow(idx, false)
				m.rows[idx] = row
			}
			b.WriteString(row)
		}
		b.WriteString("\n")
	}

	if len(m.filtered) == 0 {
		b.WriteString("   ")
		b.WriteString(promptStyle.Render("No matches"))
		b.WriteString("\n")
	}

	// Help footer
	b.WriteString("\n  ")
	b.WriteString(helpStyle.Render("↑/k up  ↓/j down  g/G top/bottom  space select  enter export  ^a export all visible  q quit"))
	b.WriteString("\n")

	content := b.String()

	// Bottom-align: pad with empty lines so content sits at the bottom
	// of the terminal instead of the top.
	if m.termHeight > 0 {
		contentLines := strings.Count(content, "\n")
		padding := m.termHeight - contentLines
		if padding > 0 {
			content = strings.Repeat("\n", padding) + content
		}
	}

	return content
}

func (m model) renderRow(idx int, isCursor bool) string {
	item := m.items[idx]
	number, env := numberStyle, envVarStyle
	title, suffix, project := titleColumnStyle, titleSuffixStyle, projectStyle
	if isCursor {
		number, env = selectedNumberStyle, selectedEnvVarStyle
		title, suffix, project = selectedTitleColumnStyle, selectedTitleSuffixStyle, selectedProjectStyle
	}

	var b strings.Builder
	b.WriteString(number.Render(strconv.Itoa(idx+1) + ")"))
	b.WriteString(" ")
	b.WriteString(env.Render(fmt.Sprintf("%-*s", m.maxEnvLen, item.EnvVar)))
	b.WriteString("  ")
	if item.HasProject() {
		projects := item.ProjectString()
		b.WriteString(title.Render(item.EnvVar))
		b.WriteString(suffix.Render("-" + projects))
		b.WriteString(strings.Repeat(" ", m.maxTitleLen-len(item.Title)))
		b.WriteString(project.Render("  [" + projects + "]"))
	} else {
		b.WriteString(title.Render(fmt.Sprintf("%-*s", m.maxTitleLen, item.Title)))
	}
	return b.String()
}
