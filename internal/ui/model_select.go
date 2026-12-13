package ui

import (
	"image"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/pixelbender/claudit/internal/theme"
)

// selection is the text the left button drags over, kept within the text of the pane where the
// press was: the chat or a pane of the IDE.
type selection struct {
	box      image.Rectangle // the pane's text on screen; empty for none
	from, to image.Point     // where the press was, where the mouse is; in the chat, a row is a line of the whole conversation
	chat     bool            // in the chat: it scrolls with the conversation, past what the screen shows
	mouse    image.Point     // where the mouse is on screen
	row      int             // the screen row of the press
	left     bool            // the mouse has been off that row since the press
	drag     bool            // the mouse moved with the button down: there is something to copy
	text     string          // what it covers, as the last frame drew it
	block    string          // what a block of code clicked holds, as written: what it copies instead
	code     chatBlock       // the block clicked, to light it where the chat draws it
	gone     bool            // that block is not on screen
	released time.Time       // when the button let go and what it covers was copied
}

// chatInserted keeps a copied block attached to its entry. An insertion during a
// drag cancels it rather than copying text that moved under the selection.
func (m *Model) chatInserted(at int) {
	switch {
	case m.mouseDown && m.sel.chat:
		m.onRelease, m.sel = nil, selection{}
	case m.sel.block != "" && m.sel.code.entry >= at:
		m.sel.code.entry++
	case m.sel.chat:
		m.sel.drag = false // keep the copy's note after its rows move
	}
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

// chatView is the chat as the last frame drew it.
type chatView struct {
	box     image.Rectangle // its text on screen: past the "›", short of the times; empty for no chat
	entries []ChatEntry     // what it drew, tw cells wide, kept in cache
	tw      int
	cache   *chatCache
	lines   []string // every line of the conversation, styled, from the first: drawn when asked
	drawn   bool
}

// chatText is every line of the conversation as the last frame drew the chat, styled, from the
// first. A frame draws only the lines it shows: the rest are drawn once a selection asks.
func (m *Model) chatText() []string {
	v := &m.chatView
	if !v.drawn && !v.box.Empty() {
		v.lines, _, _ = drawChatLines(v.cache, v.entries, v.tw, 0)
		v.drawn = true
	}
	return v.lines
}

// selScrollFrame is how often a drag held past the top or bottom of the chat scrolls it, and
// selScrollMax the most lines a frame scrolls, however far past the mouse is.
const (
	selScrollFrame = 50 * time.Millisecond
	selScrollMax   = 10
)

// chatTextCol is the column of a chat line where its text a drag selects starts: past the "› ".
const chatTextCol = 2

// selScrollMsg scrolls the chat a frame's worth under a drag held past its edge.
type selScrollMsg struct{}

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
		s := selection{box: box, from: p, to: p, chat: z.chat, mouse: p, row: y}
		if z.chat {
			s.from = m.chatPoint(x, y)
			s.to = s.from
		}
		return s
	}
	return selection{}
}

// chatTop is the line of the conversation on the chat's top row as it is scrolled now; < 0 when
// the chat is short of its rows.
func (m *Model) chatTop() int {
	return len(m.chatText()) - min(m.ChatScroll, m.chatMax) - m.chatView.box.Dy()
}

// chatPoint is where the conversation is under (x, y) on the screen as the chat is scrolled now:
// a column of its text, a line of it, < 0 on the blank rows over a short chat. Above or below the
// chat it is on its top or bottom row.
func (m *Model) chatPoint(x, y int) image.Point {
	b := m.chatView.box
	line := m.chatTop() + min(max(y, b.Min.Y), b.Max.Y-1) - b.Min.Y
	return image.Pt(min(max(x, b.Min.X), b.Max.X-1), min(line, len(m.chatText())-1))
}

// dragTo moves the selection's end to (x, y), within its pane's text.
func (m *Model) dragTo(x, y int) {
	if m.sel.box.Empty() {
		return
	}
	m.sel.mouse = image.Pt(x, y)
	m.sel.left = m.sel.left || y != m.sel.row
	b := m.sel.box
	to := image.Pt(min(max(x, b.Min.X), b.Max.X-1), min(max(y, b.Min.Y), b.Max.Y-1))
	if m.sel.chat {
		if len(m.chatText()) == 0 { // the chat is gone from the screen: the drag waits for it
			return
		}
		to = m.chatPoint(x, y)
	}
	if to != m.sel.from {
		m.onRelease = nil
		m.sel.drag = true
	}
	m.sel.to = to
}

// selEdge is how many rows past the top (< 0) or the bottom (> 0) of the chat the mouse holds a
// drag that began in it; 0 within, and with no chat on screen or something over it: a popup, the
// help, the completions. With the chat at the top of the screen, its top row is past once the
// mouse has left the row of the press: a drag along that row selects its line, it does not scroll.
func (m *Model) selEdge() int {
	y, b := m.sel.mouse.Y, m.chatView.box
	if !m.mouseDown || !m.sel.chat || b.Empty() || m.Popup != nil || m.ShowHelp || len(m.Suggest) > 0 {
		return 0
	}
	switch {
	case y < b.Min.Y:
		return y - b.Min.Y
	case y <= 0 && m.sel.left:
		return -1
	case y >= b.Max.Y:
		return y - b.Max.Y + 1
	}
	return 0
}

// holdSelScroll starts scrolling the chat under a drag held past its edge, unless it scrolls already.
func (m *Model) holdSelScroll() tea.Cmd {
	if d := m.selEdge(); m.selTick || d == 0 || m.selAtTail(d) {
		return nil
	}
	m.selTick = true
	return tea.Tick(selScrollFrame, func(time.Time) tea.Msg { return selScrollMsg{} })
}

// selAtTail is whether a drag held d rows below the chat's bottom has nothing to scroll: the chat is
// at its tail.
func (m *Model) selAtTail(d int) bool {
	return d > 0 && min(m.ChatScroll, m.chatMax) == 0
}

// selScroll scrolls the chat under a drag held past its edge, a line a frame and more the farther
// past; the selection's end stays under the mouse. Let go, back inside, at the top or at the
// tail, the scroll stops; at the tail the next motion of the mouse starts it again.
func (m *Model) selScroll() tea.Cmd {
	m.selTick = false
	d := m.selEdge()
	if d == 0 || m.tooSmall() || m.selAtTail(d) || d < 0 && m.ChatScroll >= m.chatMax {
		return nil
	}
	m.scrollChat(-min(max(d, -selScrollMax), selScrollMax))
	return m.holdSelScroll()
}

// selText is what the selection covers: in the chat, the text of every line it spans, on screen
// or not, past the arrows and short of the times; elsewhere what the last frame drew. Under a
// popup or the help nothing shows it: it covers nothing.
func (m *Model) selText() string {
	s := m.sel
	if !s.chat || !s.drag || m.Popup != nil || m.ShowHelp { // a click is no selection: the frame drew none
		return s.text
	}
	from, to := s.ends()
	lines := m.chatText()
	var rows []string
	for y := max(from.Y, 0); y <= min(to.Y, len(lines)-1); y++ { // from the blank rows over a short chat, its first line whole
		x0, x1 := s.span(y)
		x0, x1 = x0-s.box.Min.X+chatTextCol, x1-s.box.Min.X+chatTextCol // the line starts 2 cells into the row
		rows = append(rows, strings.TrimRight(selCut(lines[y], x0, x1), " "))
	}
	return strings.Join(rows, "\n")
}

// selCut is the text of styled line l in columns [x0, x1): each character whose first column is
// in them, a wide one whole, as drawSelection takes it from the screen.
func selCut(l string, x0, x1 int) string {
	var b strings.Builder
	g := uniseg.NewGraphemes(ansi.Strip(l))
	for x := 0; x < x1 && g.Next(); x += ansi.StringWidth(g.Str()) { // as the screen measures it
		if x >= x0 {
			b.WriteString(g.Str())
		}
	}
	return b.String()
}

// ends are the selection's ends in reading order.
func (s selection) ends() (from, to image.Point) {
	from, to = s.from, s.to
	if to.Y < from.Y || to.Y == from.Y && to.X < from.X {
		from, to = to, from
	}
	return from, to
}

// span is the columns of row y that s covers: the whole of its box between the ends.
func (s selection) span(y int) (x0, x1 int) {
	from, to := s.ends()
	x0, x1 = s.box.Min.X, s.box.Max.X
	if y == from.Y {
		x0 = from.X
	}
	if y == to.Y {
		x1 = to.X + 1
	}
	return x0, x1
}

// copySelection ends the selection at the release of the button and copies what it covers; its
// light goes out after it.
func (m *Model) copySelection() tea.Cmd {
	if !m.sel.released.IsZero() { // copied already: another button let go
		return nil
	}
	text := m.selText()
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
