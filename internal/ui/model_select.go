package ui

import (
	"image"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pixelbender/claudit/internal/theme"
)

// selection is the text the left button drags over, kept within the text of the pane where the
// press was: the chat or a pane of the IDE.
type selection struct {
	box      image.Rectangle // the pane's text on screen; empty for none
	from, to image.Point     // where the press was, where the mouse is
	drag     bool            // the mouse moved with the button down: there is something to copy
	text     string          // what it covers, as the last frame drew it
	block    string          // what a block of code clicked holds, as written: what it copies instead
	code     chatBlock       // the block clicked, to light it where the chat draws it
	gone     bool            // that block is not on screen
	released time.Time       // when the button let go and what it covers was copied
}

// chatBlock is a block of code of a reply's in the conversation: the block-th of entry. Neither
// changes as the chat is drawn again, another width or more of a reply streamed.
type chatBlock struct {
	entry, block int
}

// chatBlockAt is the block of code that row r of the chat is a row of, by its index among the
// entry's blocks; false for none.
func (m *Model) chatBlockAt(r chatRow) (chatBlock, bool) {
	for i, b := range m.chatLines.codeOf(r.entry) {
		if r.line >= b.from && r.line < b.to {
			return chatBlock{entry: r.entry, block: i}, true
		}
	}
	return chatBlock{}, false
}

// copyBlock selects the rows of block c as the chat draws it now, in box, as a drag over them
// would, to copy what it holds as written as the button lets go: a block still streaming has more
// of it than at the press.
func (m *Model) copyBlock(c chatBlock, box image.Rectangle) {
	code := m.chatLines.codeOf(c.entry)
	if c.block >= len(code) {
		return
	}
	text := code[c.block].text
	m.sel = selection{box: box, from: box.Min, to: box.Min, drag: true, text: text, block: text, code: c}
}

// forgetBlock lets go of the block of code that was clicked, its light gone out or the chat it was
// in cleared: no frame lights it again, and the entry it names is not another's.
func (m *Model) forgetBlock() {
	if m.sel.block != "" {
		m.sel.block, m.sel.code, m.sel.gone = "", chatBlock{}, true
	}
}

// lightBlock puts the ends of the selection of a block of code clicked on the rows of the block
// among shown, the rows of the chat from row top of the screen, in box; the rows are gone from
// the screen when it scrolled away.
func (m *Model) lightBlock(shown []chatRow, top int, box image.Rectangle) {
	first, last := -1, -1
	if code := m.chatLines.codeOf(m.sel.code.entry); m.sel.code.block < len(code) {
		b := code[m.sel.code.block]
		for i, r := range shown {
			if r.entry == m.sel.code.entry && r.line >= b.from && r.line < b.to {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
	}
	m.sel.box, m.sel.gone = box, first < 0
	if first >= 0 {
		m.sel.from, m.sel.to = image.Pt(box.Min.X, top+first), image.Pt(box.Max.X-1, top+last)
	}
}

// How a copied selection goes out: a flash as the button lets go, lit a moment, so that the copy
// shows, then fading; the status line's note of the copy stays a while longer, then fades too.
const (
	selFlash  = 100 * time.Millisecond
	selHold   = 300 * time.Millisecond
	selFade   = 200 * time.Millisecond
	noteHold  = time.Second
	noteFade  = 300 * time.Millisecond
	drawNoted = "copied to clipboard"

	drawPromptBusy = "prompt is not empty" // a click on a ! command of claude's finds a draft
)

// copiedColor is the light blue of a copy: the status line's note of it, the flash of what it took.
var copiedColor = theme.Mix(theme.Cyan, theme.Bright, 0.35)

// selFlashBg lights a selection as it is copied: in the light blue of the note that says so.
var selFlashBg = theme.Mix(copiedColor, theme.Bg, 0.45)

// out is how far the light of s has gone at now: 0 while it is dragged and for selHold after the
// release, then up to 1 over selFade.
func (s selection) out(now time.Time) float64 {
	if s.released.IsZero() {
		return 0
	}
	return min(max(float64(now.Sub(s.released)-selHold)/float64(selFade), 0), 1)
}

// lit is the colour s lights its cells in at now: the flash for selFlash after the release.
func (s selection) lit(now time.Time) color.Color {
	if !s.released.IsZero() && now.Sub(s.released) < selFlash {
		return selFlashBg
	}
	return theme.SelBg
}

// noted is how bright the status line's note of the copy of s is at now: 1 from the release, down
// to 0 over noteFade after noteHold; 0 for no copy.
func (s selection) noted(now time.Time) float64 {
	return noteBright(s.released, now)
}

// noteBright is how bright a note made at since is at now: 1 for noteHold, then down to 0 over
// noteFade; 0 for none made.
func noteBright(since, now time.Time) float64 {
	if since.IsZero() {
		return 0
	}
	return 1 - min(max(float64(now.Sub(since)-noteHold)/float64(noteFade), 0), 1)
}

// note shows text in the status line in place of the hints, as the note of a copy is, then fades
// it; it is lit as the copy's is, and the copy's, if made later, takes its place.
func (m *Model) note(text string) {
	m.noteText, m.noteAt = text, m.clock()
}

// selectAt starts a selection at a press on (x, y), in the text of the topmost zone there.
func (m *Model) selectAt(x, y int) selection {
	p := image.Pt(x, y)
	for i := len(m.zones) - 1; i >= 0; i-- {
		z := m.zones[i]
		if !p.In(image.Rect(z.x, z.y, z.x+z.w, z.y+z.h)) {
			continue
		}
		if z.text == nil {
			return selection{}
		}
		box := z.text(x-z.x, y-z.y).Add(image.Pt(z.x, z.y))
		if !p.In(box) {
			return selection{}
		}
		return selection{box: box, from: p, to: p}
	}
	return selection{}
}

// dragTo moves the selection's end to (x, y), within its pane's text.
func (m *Model) dragTo(x, y int) {
	if m.sel.box.Empty() {
		return
	}
	b := m.sel.box
	to := image.Pt(min(max(x, b.Min.X), b.Max.X-1), min(max(y, b.Min.Y), b.Max.Y-1))
	if to != m.sel.from {
		m.sel.drag = true
	}
	m.sel.to = to
}

// copySelection ends the selection at the release of the button and copies what it covers; its
// light goes out after it.
func (m *Model) copySelection() tea.Cmd {
	text := m.sel.text
	if !m.sel.released.IsZero() { // copied already: another button let go
		return nil
	}
	if strings.TrimSpace(text) == "" { // blank rows light nothing: nothing to copy
		m.sel = selection{}
		return nil
	}
	m.sel.released = m.clock()
	return copyText(text)
}

// copyText uses the system clipboard, falling back to the terminal's OSC 52 support.
func copyText(text string) tea.Cmd {
	return func() tea.Msg {
		if writeClipboardText(text) == nil {
			return nil
		}
		return tea.SetClipboard(text)()
	}
}
