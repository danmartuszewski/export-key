package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/danmartuszewski/export-key/internal/keyitem"
)

func TestNumberInputWaitsWhenPrefixCouldMatchLongerNumber(t *testing.T) {
	m := newModel(testItems(15), "")

	m = pressRune(t, m, '1')

	if m.quitting {
		t.Fatalf("typing 1 should not auto-select when 10-15 exist")
	}
	if m.filter != "1" {
		t.Fatalf("expected filter to be 1, got %q", m.filter)
	}
}

func TestNumberInputMoveCursorToItem(t *testing.T) {
	m := newModel(testItems(15), "")

	m = pressRune(t, m, '8')

	if m.quitting {
		t.Fatalf("typing 8 should not auto-select, should move cursor instead")
	}
	// Cursor should point to item index 7 (8th item, 0-based)
	if m.filtered[m.cursor] != 7 {
		t.Fatalf("expected cursor at item index 7, got %d", m.filtered[m.cursor])
	}
}

func TestTwoDigitInputMoveCursorToItem(t *testing.T) {
	m := newModel(testItems(15), "")

	m = pressRune(t, m, '1')
	m = pressRune(t, m, '2')

	if m.quitting {
		t.Fatalf("typing 12 should not auto-select, should move cursor instead")
	}
	if m.filter != "12" {
		t.Fatalf("expected filter to be 12, got %q", m.filter)
	}
	// Cursor should point to item index 11 (12th item, 0-based)
	if m.filtered[m.cursor] != 11 {
		t.Fatalf("expected cursor at item index 11, got %d", m.filtered[m.cursor])
	}
}

func TestNumberThenEnterSelectsItem(t *testing.T) {
	m := newModel(testItems(20), "")

	m = pressRune(t, m, '2')
	m = pressRune(t, m, '0')
	m = pressKey(t, m, tea.KeyEnter)

	if !m.quitting {
		t.Fatalf("Enter after typing 20 should select the item")
	}
	if m.result.Index != 19 {
		t.Fatalf("expected index 19, got %d", m.result.Index)
	}
}

func pressRune(t *testing.T, m model, r rune) model {
	t.Helper()

	next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})

	updated, ok := next.(model)
	if !ok {
		t.Fatalf("expected model type %T, got %T", m, next)
	}

	return updated
}

func pressKey(t *testing.T, m model, key rune) model {
	t.Helper()

	next, _ := m.Update(tea.KeyPressMsg{Code: key})

	updated, ok := next.(model)
	if !ok {
		t.Fatalf("expected model type %T, got %T", m, next)
	}

	return updated
}

func testItems(count int) []keyitem.KeyItem {
	items := make([]keyitem.KeyItem, count)
	for i := 1; i <= count; i++ {
		envVar := fmt.Sprintf("KEY_%02d", i)
		items[i-1] = keyitem.KeyItem{
			Title:    envVar + "-project",
			EnvVar:   envVar,
			Projects: []string{"project"},
		}
	}

	return items
}

func TestRefreshKeepsCursorSelectionAndFilter(t *testing.T) {
	m := newModel(keyitem.ParseAll([]string{"AA", "AB", "B"}), "")
	m = pressRune(t, m, 'A')
	m.cursor = 1         // AB
	m.selected[0] = true // AA
	m.termHeight = 24

	next, _ := m.Update(itemsMsg(keyitem.ParseAll([]string{"NEW", "NEW_A", "AA", "AB", "B"})))
	m = next.(model)

	if got := m.items[m.filtered[m.cursor]].Title; got != "AB" {
		t.Errorf("cursor on %q, want AB", got)
	}
	if len(m.selected) != 1 || !m.selected[2] {
		t.Errorf("selected = %v, want only AA (index 2)", m.selected)
	}
	if m.filter != "A" || len(m.filtered) != 3 || m.termHeight != 24 {
		t.Errorf("filter %q with %d matches, height %d", m.filter, len(m.filtered), m.termHeight)
	}
}

func TestRefreshToFewerItems(t *testing.T) {
	m := newModel(testItems(5), "")
	m.cursor = 4
	for _, items := range [][]keyitem.KeyItem{testItems(2), nil, testItems(1)} {
		next, _ := m.Update(itemsMsg(items))
		m = next.(model)
		if m.cursor < 0 || m.cursor > max(0, len(items)-1) {
			t.Errorf("cursor %d out of range for %d items", m.cursor, len(items))
		}
	}
}

func TestKeyBindings(t *testing.T) {
	m := newModel(testItems(3), "")
	m = pressRune(t, m, ' ')
	if !m.selected[0] || m.cursor != 1 {
		t.Errorf("space: selected = %v, cursor = %d", m.selected, m.cursor)
	}
	m = pressRune(t, m, 'G')
	if m.cursor != 2 {
		t.Errorf("G: cursor = %d, want 2", m.cursor)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if got := next.(model).result.Items; len(got) != 3 {
		t.Errorf("ctrl+a exported %d items, want 3", len(got))
	}
	if m = pressKey(t, m, tea.KeyEscape); !m.quitting || !m.result.Canceled {
		t.Error("esc should cancel")
	}
}

func TestLongListFitsTerminal(t *testing.T) {
	m := newModel(testItems(40), "")
	m.termHeight = 16
	for _, cursor := range []int{0, 1, 20, 38, 39} {
		m.cursor = cursor
		out := m.render()
		if lines := strings.Count(out, "\n"); lines != m.termHeight {
			t.Errorf("cursor %d: %d lines, want %d", cursor, lines, m.termHeight)
		}
		if name := m.items[cursor].EnvVar; !strings.Contains(out, name) {
			t.Errorf("cursor %d: %s is not visible", cursor, name)
		}
	}
}

func TestFirstViewBeforeWindowSize(t *testing.T) {
	m := newModel(testItems(100), "")
	if lines := strings.Count(m.render(), "\n"); lines != initialHeight {
		t.Errorf("initial frame has %d lines, want %d", lines, initialHeight)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Height: 40})
	if out := next.(model).render(); strings.Count(out, "\n") != 40 || !strings.Contains(out, "KEY_34") {
		t.Error("initial frame did not expand to the actual terminal size")
	}
}

func TestFilterMatchesNormalizedProjectsAndBackspaces(t *testing.T) {
	m := newModel(keyitem.ParseAll([]string{"ALPHA", "BETA-Web,  API", "GAMMA-web"}), "")
	for _, r := range "wEb,api" {
		m = pressRune(t, m, r)
	}
	if !slices.Equal(m.filtered, []int{1}) {
		t.Fatalf("normalized project matches = %v, want [1]", m.filtered)
	}
	for range 4 {
		m = pressKey(t, m, tea.KeyBackspace)
	}
	if !slices.Equal(m.filtered, []int{1, 2}) {
		t.Fatalf("after backspace matches = %v, want [1 2]", m.filtered)
	}
	for range 3 {
		m = pressKey(t, m, tea.KeyBackspace)
	}
	if !slices.Equal(m.filtered, []int{0, 1, 2}) {
		t.Errorf("cleared filter matches = %v, want [0 1 2]", m.filtered)
	}
}

func TestRowRenderingAfterSelectionAndRefresh(t *testing.T) {
	m := newModel(keyitem.ParseAll([]string{"ONE", "TWO", "OLD-web"}), "")
	m.render()
	m = pressRune(t, m, ' ')
	if out := m.render(); !strings.Contains(out, "[x]") || !strings.Contains(out, selectedEnvVarStyle.Render("TWO")) {
		t.Error("row did not show selection or new cursor")
	}
	m = m.setItems(keyitem.ParseAll([]string{"ONE", "TWO", "NEW-api"}))
	if out := m.render(); !strings.Contains(out, "NEW") || strings.Contains(out, "OLD") {
		t.Error("stale row after refresh")
	}
}

func TestSelectionOrderAndFilteredSelectAll(t *testing.T) {
	m := newModel(keyitem.ParseAll([]string{"ONE", "TWO", "THREE"}), "")
	m.selected[2], m.selected[0] = true, true
	m = pressRune(t, m, 't')
	enter := pressKey(t, m, tea.KeyEnter)
	if names := keyitem.EnvVarNames(enter.result.Items); !slices.Equal(names, []string{"ONE", "THREE"}) {
		t.Errorf("enter returned %v, want ONE THREE", names)
	}
	all, _ := m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if names := keyitem.EnvVarNames(all.(model).result.Items); !slices.Equal(names, []string{"TWO", "THREE"}) {
		t.Errorf("ctrl+a returned %v, want TWO THREE", names)
	}
}

func TestRefreshRemovingChosenItemIgnoresNextEnter(t *testing.T) {
	for _, selected := range []bool{false, true} {
		m := newModel(testItems(3), "")
		if selected {
			m.selected[0] = true
			m.cursor = 1
		}
		next, _ := m.Update(itemsMsg(testItems(3)[1:]))
		m = pressKey(t, next.(model), tea.KeyEnter)
		if m.quitting {
			t.Errorf("selected=%v: enter exported another item", selected)
		}
		if m = pressKey(t, m, tea.KeyEnter); !m.quitting {
			t.Errorf("selected=%v: second enter ignored", selected)
		}
	}
}

func BenchmarkPickerFirstView(b *testing.B) {
	items := testItems(10_000)
	for b.Loop() {
		newModel(items, "v1").View()
	}
}

func BenchmarkPickerScroll(b *testing.B) {
	m := newModel(testItems(10_000), "v1")
	m.termHeight = 32
	for b.Loop() {
		m.cursor = (m.cursor + 1) % len(m.items)
		m.View()
	}
}

func BenchmarkPickerFilter(b *testing.B) {
	items := testItems(10_000)
	for b.Loop() {
		m := newModel(items, "v1")
		for _, filter := range []string{"e", "ey", "ey_", "ey_5", "ey_56", "ey_5", "ey_", "ey", "e", ""} {
			m.filter = filter
			m.applyFilter()
		}
	}
}

func BenchmarkPickerSelectAll(b *testing.B) {
	m := newModel(testItems(10_000), "v1")
	press := tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	for b.Loop() {
		m.Update(press)
	}
}
