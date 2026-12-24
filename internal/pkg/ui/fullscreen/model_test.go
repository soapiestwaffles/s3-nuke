package fullscreen

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/soapiestwaffles/s3-nuke/internal/pkg/workflow"
)

func TestBrowseAndConfirm(t *testing.T) {
	m := &model{Options: Options{Client: workflow.Demo(), Workers: 2, Demo: true}, ctx: t.Context(), width: 80, height: 24}
	_, first := m.Update(m.Init()())
	stale := first()
	m.key("/", "")
	_, filtered := m.Update(tea.PasteMsg{Content: "infra"})
	m.key("enter", "")
	m.Update(filtered())
	m.Update(stale)
	if m.target.Name != "infra-state" || len(m.visible) != 1 {
		t.Fatal(m.target)
	}
	m.key("enter", "")
	m.key("", "wrong")
	m.key("enter", "")
	if m.stage != review || m.job != nil {
		t.Fatal("allowed wrong bucket")
	}
	m.key("ctrl+u", "")
	m.key("", m.target.Name)
	m.key("enter", "")
	m.key("enter", "")
	if m.stage != confirm || m.job != nil {
		t.Fatal("enter must not delete")
	}
	m.key("n", "")
	if m.stage != browse || m.typed != "" {
		t.Fatal("did not clear confirmation")
	}
	m.key("enter", "")
	m.key("", m.target.Name)
	m.key("enter", "")
	cmd := m.key("y", "y")
	for end := time.Now().Add(3 * time.Second); cmd != nil && time.Now().Before(end); {
		_, cmd = m.Update(cmd())
	}
	if m.stage != result || m.status.Removed != 248 || m.status.Failed != 0 {
		t.Fatal(m.status)
	}
}

func TestLayouts(t *testing.T) {
	m := &model{Options: Options{Client: workflow.Demo(), Workers: 5, Demo: true}, ctx: t.Context()}
	_, cmd := m.Update(m.Init()())
	m.Update(cmd())
	for _, size := range [][2]int{{72, 20}, {80, 24}, {120, 35}, {65, 16}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, m.stage = range []stage{browse, search, review, confirm, running, result} {
			view := m.View()
			if !view.AltScreen || lip.Height(view.Content) > m.height || lip.Width(view.Content) > m.width {
				t.Fatalf("overflow %v stage %d: %dx%d", size, m.stage, lip.Width(view.Content), lip.Height(view.Content))
			}
			if m.stage == browse && m.width >= 72 && !strings.Contains(view.Content, "Review deletion") {
				t.Fatal("action clipped")
			}
		}
	}
}
