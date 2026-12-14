package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pixelbender/claudit/internal/protocol"
	"github.com/pixelbender/claudit/internal/sessions"
)

func TestQueuedPromptWaitsForMouseRelease(t *testing.T) {
	for _, drag := range []bool{false, true} {
		m, _ := modelMouseNew(t)
		m.Status.Busy, m.Status.State = true, "responding"
		m.Chat = []ChatEntry{{Kind: AssistantEntry, Text: "```\nalpha\nbeta\n```"}}
		m.pending, m.pendingAt = []string{"queued"}, m.clock()
		x, y := modelMouseAt(t, m, "alpha")
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if drag {
			m.Update(tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
		}
		m.Update(tickMsg(modelAt(m, 5*time.Second)))
		m.View()
		if len(m.pending) != 1 {
			t.Fatalf("drag %v: queue changed during mouse interaction", drag)
		}
		_, cmd := m.Update(tea.MouseReleaseMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
		want := "alpha\nbeta"
		if drag {
			want = "alpha"
		}
		if cmd == nil || m.sel.text != want {
			t.Fatalf("drag %v: copied %q, want %q", drag, m.sel.text, want)
		}
		m.Update(tickMsg(modelAt(m, 5050*time.Millisecond)))
		if len(m.pending) != 0 {
			t.Fatalf("drag %v: queue stayed blocked after release", drag)
		}
	}
}

func TestIdleQueueResumesAfterMouseRelease(t *testing.T) {
	m, _ := modelMouseNew(t)
	m.Status.Busy, m.Status.State = true, "responding"
	m.Chat = []ChatEntry{{Kind: AssistantEntry, Text: "```\nalpha\n```"}}
	m.pending = []string{"/help"}
	x, y := modelMouseAt(t, m, "alpha")
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	modelEvents(m, protocol.Result{})
	if len(m.pending) != 1 {
		t.Fatal("result sent the queue while the button was held")
	}
	m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if len(m.pending) != 0 {
		t.Fatal("idle queue did not resume after release")
	}
}

func TestCodeHighlightFollowsFlushedPrompt(t *testing.T) {
	m, _ := modelMouseNew(t)
	m.Status.Busy, m.Status.State = true, "responding"
	m.Chat = []ChatEntry{{Kind: AssistantEntry, Text: "```\nalpha\nbeta\n```"}}
	m.pending, m.pendingAt = []string{"queued"}, m.clock().Add(-5*time.Second)
	x, y := modelMouseAt(t, m, "alpha")
	modelCodeRelease(m, x, y)
	m.Update(tickMsg(m.clock().Add(50 * time.Millisecond)))
	if first, _ := modelCodeLit(m); first < 0 || m.sel.code.entry != 1 {
		t.Fatalf("copied block lost its highlight: %+v", m.sel)
	}
}

func TestCodeClickCancelledOnConversationChange(t *testing.T) {
	for name, change := range map[string]func(*Model){
		"clear":  func(m *Model) { modelEvents(m, protocol.Reset{}) },
		"resume": func(m *Model) { m.Update(historyMsg{info: sessions.Info{ID: "next"}}) },
		"local":  func(m *Model) { m.local("new output") },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := modelMouseNew(t)
			m.Status.Busy = true
			m.Chat = []ChatEntry{{Kind: AssistantEntry, Text: "```\noriginal\n```"}}
			x, y := modelMouseAt(t, m, "original")
			m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			change(m)
			m.Chat = []ChatEntry{{Kind: AssistantEntry, Text: "```\nreplacement\n```"}}
			m.View()
			if _, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}); cmd != nil {
				t.Fatalf("stale click copied %q", m.sel.text)
			}
		})
	}
}

func TestDragResizeDoesNotCopyWholeBlock(t *testing.T) {
	m := modelCodeNew(t)
	x, y := modelMouseAt(t, m, "make login")
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x + 3, Y: y, Button: tea.MouseLeft})
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m.View()
	if _, cmd := m.Update(tea.MouseReleaseMsg{X: x + 3, Y: y, Button: tea.MouseLeft}); cmd != nil {
		t.Fatalf("cancelled drag copied %q", m.sel.text)
	}
}
