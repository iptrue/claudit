package ui

import (
	tea "charm.land/bubbletea/v2"
)

// pathZone is the chat's zone under, w×h cells, with the paths its entries name on top: a press
// on one opens it as the button lets go, unless the press starts a selection. Elsewhere, a Bash
// call's line among them, under takes the press.
func (m *Model) pathZone(under zone, entries []ChatEntry, w, h int) zone {
	scroll, z := m.ChatScroll, under
	z.click = func(x, y int) tea.Cmd {
		t, ok := chatPathAt(&m.chatLines, entries, w, h, scroll, x, y)
		switch {
		case ok:
			m.PanelFocus = false
			m.onRelease = func() { m.openPath(t) }
		case under.click != nil:
			return under.click(x, y)
		}
		return nil
	}
	return z
}

// openPath shows t in the file view as a click in the explorer does, its row revealed in the
// explorer. The path is looked at again first: a file swapped for a link that leads out of the
// project since it was drawn is not opened, and a link that leads elsewhere inside it opens what
// it leads to now. A file that cannot be read any more says so in the chat.
func (m *Model) openPath(t pathTarget) {
	real, ok := pathReal(m.Sim.State().Root, t.path)
	if ok {
		m.Sim.Reveal(real)
		ok = m.viewFile(real)
	}
	if !ok {
		m.local("Error: open " + t.shown + ": it cannot be read")
	}
}
