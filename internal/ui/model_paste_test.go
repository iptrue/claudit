package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pixelbender/claudit/internal/protocol"
)

// modelPastePNG writes a w×h PNG to dir/name and returns its path.
func modelPastePNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// modelPasteRun pastes s and feeds the model what the paste's command brings.
func modelPasteRun(m *Model, s string) {
	_, cmd := m.Update(tea.PasteMsg{Content: s})
	if cmd != nil {
		m.Update(cmd())
	}
}

func TestPasteLongTextStandsAsPlaceholder(t *testing.T) {
	m, sent := modelNew(t, false)
	long := "a\nb\nc\nd"
	modelPress(m, inputTyped("See ")...)
	modelPasteRun(m, long)
	if got := string(m.Input.Text); got != "See [Pasted text #1 +3 lines]" {
		t.Fatalf("prompt %q", got)
	}
	modelPasteRun(m, strings.Repeat("x", pasteChars+1))
	if got := string(m.Input.Text); !strings.HasSuffix(got, "[Pasted text #2]") {
		t.Fatalf("a long line: prompt %q", got)
	}
	modelPress(m, inputKey("enter"))
	if len(*sent) != 1 || modelUserText((*sent)[0]) != "See "+long+strings.Repeat("x", pasteChars+1) {
		t.Fatalf("sent %#v", *sent)
	}
	if got := m.Chat[len(m.Chat)-1].Text; got != "See [Pasted text #1 +3 lines][Pasted text #2]" {
		t.Errorf("chat %q, want the placeholders", got)
	}
}

func TestPasteQueuedAndRecalledKeepTheirText(t *testing.T) {
	m, sent := modelNew(t, false)
	m.Status.Busy = true
	modelPasteRun(m, "1\n2\n3\n4")
	modelPress(m, inputKey("enter"))
	modelPress(m, inputKey("up")) // back to edit, then again
	modelPress(m, inputKey("enter"))
	modelEvents(m, protocol.Result{})
	if len(*sent) != 1 || modelUserText((*sent)[0]) != "1\n2\n3\n4" {
		t.Fatalf("sent %#v", *sent)
	}
	modelPress(m, inputKey("up"), inputKey("enter")) // from the history
	modelEvents(m, protocol.Result{})
	if len(*sent) != 2 || modelUserText((*sent)[1]) != "1\n2\n3\n4" {
		t.Fatalf("sent %#v", *sent)
	}
}

func TestPasteBackspaceDeletesPlaceholder(t *testing.T) {
	m, _ := modelNew(t, false)
	modelPress(m, inputTyped("x")...)
	modelPasteRun(m, "1\n2\n3\n4")
	modelPress(m, inputKey("backspace"))
	if got := string(m.Input.Text); got != "x" || m.Input.Cursor != 1 {
		t.Fatalf("prompt %q cursor %d", got, m.Input.Cursor)
	}
	modelPress(m, inputKey("backspace"))
	if len(m.Input.Text) != 0 {
		t.Fatalf("prompt %q", string(m.Input.Text))
	}
}

func TestPasteDroppedPicturesAttach(t *testing.T) {
	m, sent := modelNew(t, false)
	dir := t.TempDir()
	a := modelPastePNG(t, dir, "shot one.png", 4, 3)
	b := modelPastePNG(t, dir, "b.PNG", 2, 2)
	modelPress(m, inputTyped("Look ")...)
	modelPasteRun(m, strings.ReplaceAll(filepath.ToSlash(a), " ", `\ `)+" '"+b+"' ")
	if got := string(m.Input.Text); got != "Look [Image #1] [Image #2] " {
		t.Fatalf("prompt %q", got)
	}
	modelPress(m, inputKey("enter"))
	u := (*sent)[0].(protocol.UserMessage)
	want, _ := os.ReadFile(a)
	if u.Text != "Look [Image #1] [Image #2]" || len(u.Images) != 2 || u.Images[0].Media != "image/png" || !bytes.Equal(u.Images[0].Data, want) {
		t.Fatalf("sent %q with %d images", u.Text, len(u.Images))
	}
}

// A terminal that pastes a picture as base64, wrapped or as a data URL, gives a picture; base64
// of anything else stays text.
func TestPasteBase64PictureAttaches(t *testing.T) {
	data, _ := os.ReadFile(modelPastePNG(t, t.TempDir(), "a.png", 3, 2))
	enc := base64.StdEncoding.EncodeToString(data)
	wrapped := enc[:20] + "\n" + enc[20:]
	for i, s := range []string{wrapped, "data:image/png;base64," + enc} {
		m, sent := modelNew(t, false)
		modelPasteRun(m, s)
		if got := string(m.Input.Text); got != "[Image #1] " {
			t.Fatalf("paste %d: prompt %q", i, got)
		}
		modelPress(m, inputKey("enter"))
		if u := (*sent)[0].(protocol.UserMessage); len(u.Images) != 1 || !bytes.Equal(u.Images[0].Data, data) {
			t.Fatalf("paste %d: sent %d images", i, len(u.Images))
		}
	}
	m, _ := modelNew(t, false)
	modelPasteRun(m, "aGVsbG8=") // "hello"
	if got := string(m.Input.Text); got != "aGVsbG8=" {
		t.Errorf("base64 text: prompt %q", got)
	}
}

func TestPastePathsThatAreNotPicturesStayText(t *testing.T) {
	m, _ := modelNew(t, false)
	dir := t.TempDir()
	txt := filepath.Join(dir, "notes.txt")
	os.WriteFile(txt, []byte("hi"), 0o644)
	for _, s := range []string{txt, filepath.Join(dir, "gone.png"), modelPastePNG(t, dir, "a.png", 1, 1) + " " + txt} {
		m.Input = Input{}
		modelPasteRun(m, s)
		if got := string(m.Input.Text); got != s {
			t.Errorf("paste %q: prompt %q", s, got)
		}
	}
}

func TestPasteShellWords(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want []string
	}{
		{`/a\ b.png /c.png`, []string{"/a b.png", "/c.png"}},
		{`'/a b.png' "/c d.png"`, []string{"/a b.png", "/c d.png"}},
		{`'/a b.png`, nil},
		{`C:\Users\me\shot.png`, []string{`C:\Users\me\shot.png`}},
		{`"C:\Users\Иван\shot one.png" "D:\two.png"`, []string{`C:\Users\Иван\shot one.png`, `D:\two.png`}},
		{`\\server\share\shot.png`, []string{`\\server\share\shot.png`}},
		{`"\\server\share\shot one.png" /a\ b.png`, []string{`\\server\share\shot one.png`, "/a b.png"}},
		{"  ", nil},
	} {
		if got := shellWords(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("shellWords(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPasteWindowsShellWords(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want []string
	}{
		{`C:/shots/one\ two.png`, []string{`C:/shots/one two.png`}},
		{`"C:\shots\one two.png"`, []string{`C:\shots\one two.png`}},
		{`"\\server\shots\one two.png"`, []string{`\\server\shots\one two.png`}},
		{`shots\one.png`, []string{`shots\one.png`}},
		{`"shots\one two.png"`, []string{`shots\one two.png`}},
		{`/shots/one\ two.png`, []string{`/shots/one two.png`}},
	} {
		if got := splitPastePaths(tt.in, true); !slices.Equal(got, tt.want) {
			t.Errorf("Windows paths %q = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPasteLargePictureShrinks(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // Resizing must work without external programs.
	dir := t.TempDir()
	small, err := loadImage(modelPastePNG(t, dir, "small.png", 300, 200))
	if err != nil || small.Media != "image/png" {
		t.Fatalf("small: %v %q", err, small.Media)
	}
	big, err := loadImage(modelPastePNG(t, dir, "big.png", 3000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(big.Data))
	if err != nil || big.Media != "image/jpeg" || cfg.Width != 2000 || cfg.Height != 666 || len(big.Data) > imageBytes {
		t.Fatalf("big: %v %q %dx%d", err, big.Media, cfg.Width, cfg.Height)
	}
}

func TestPasteOversizedFormatsShrinkWithoutPrograms(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, format := range []string{"jpeg", "gif"} {
		t.Run(format, func(t *testing.T) {
			var b bytes.Buffer
			im := image.NewPaletted(image.Rect(0, 0, 100, 2500), color.Palette{color.Black, color.White})
			var err error
			if format == "gif" {
				err = gif.Encode(&b, im, nil)
			} else {
				err = jpeg.Encode(&b, im, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "image."+format)
			if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := loadImage(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg, _, err := image.DecodeConfig(bytes.NewReader(got.Data))
			if err != nil || cfg.Width != 80 || cfg.Height != 2000 || len(got.Data) > imageBytes {
				t.Fatalf("resized: %v %dx%d, %d bytes", err, cfg.Width, cfg.Height, len(got.Data))
			}
		})
	}
}

func TestPasteByteLimitReducesQualityWithoutUpscaling(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	im := image.NewRGBA(image.Rect(0, 0, 2000, 2000))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = byte(rng.Uint32()), byte(rng.Uint32()), byte(rng.Uint32()), 255
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	if b.Len() <= imageBytes {
		t.Fatal("fixture must exceed the upload limit")
	}
	path := filepath.Join(t.TempDir(), "noise.jpg")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadImage(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(got.Data))
	if err != nil || cfg.Width != 2000 || cfg.Height != 2000 || len(got.Data) > imageBytes {
		t.Fatalf("resized: %v %dx%d, %d bytes", err, cfg.Width, cfg.Height, len(got.Data))
	}
}

func TestPasteWebPDimensionsAreLimited(t *testing.T) {
	// Solid orange, lossless WebP fixtures: 1x1 and 3000x1000.
	for _, tt := range []struct {
		data   string
		width  int
		height int
		media  string
	}{
		{"UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAdQwMIXpP+BiOh/AAA=", 1, 1, "image/webp"},
		{"UklGRqIAAABXRUJQVlA4TJUAAAAvt8v5AAdQwMIXpP8BAUnS//9kRP8z/vOf//znP//5z3/+85///Oc///nPf/7zn//85z//+c9//vOf//znP//5z3/+85///Oc///nPf/7zn//85z//+c9//vOf//znP//5z3/+85///Oc///nPf/7zn//85z//+c9//vOf//znP//5z3/+85///Oc///nPf/7zn//HBAA=", 2000, 666, "image/jpeg"},
	} {
		data, err := base64.StdEncoding.DecodeString(tt.data)
		if err != nil {
			t.Fatal(err)
		}
		got := loadImageData(data).(imagesMsg)
		if got.err != nil || len(got.images) != 1 {
			t.Fatalf("WebP: %v, %d images", got.err, len(got.images))
		}
		im := got.images[0]
		cfg, _, err := image.DecodeConfig(bytes.NewReader(im.Data))
		if err != nil || cfg.Width != tt.width || cfg.Height != tt.height || im.Media != tt.media || len(im.Data) > imageBytes {
			t.Fatalf("WebP: %v %dx%d %s, %d bytes", err, cfg.Width, cfg.Height, im.Media, len(im.Data))
		}
	}
}

func TestPasteInvalidImageDoesNotAttach(t *testing.T) {
	got := loadImageData([]byte("\x89PNG\r\n\x1a\ninvalid image")).(imagesMsg)
	if got.err == nil || len(got.images) != 0 {
		t.Fatalf("invalid image: err=%v, images=%d", got.err, len(got.images))
	}
}

// A ! command gets the pasted texts in place of their placeholders; a picture's, and one claudit
// does not know, stay.
func TestPastedTexts(t *testing.T) {
	m, _ := modelNew(t, false)
	text := m.attach(attachment{text: "one\ntwo"})
	picture := m.attach(attachment{image: &protocol.Image{Media: "image/png", Data: []byte{0}}})
	got := m.pastedTexts("cat " + text + " " + picture + " [Pasted text #9]")
	if want := "cat one\ntwo [Image #2] [Pasted text #9]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A goal is shown as it was typed, its pasted text folded in its placeholder, as before the
// pasted texts of prompts could be folded; claude is told the text.
func TestPasteInGoal(t *testing.T) {
	const p = "[Pasted text #1 +3 lines]"
	for _, busy := range []bool{false, true} {
		m, sent := modelNew(t, false)
		m.addCommands([]protocol.Command{{Name: "goal"}})
		m.Status.Busy = busy
		modelPress(m, inputTyped("/goal ")...)
		modelPasteRun(m, "fix\nthe\ntests\nnow")
		modelPress(m, inputKey("enter"))
		goal := func() string {
			for _, e := range m.chatEntries() {
				if e.Kind == CommandEntry {
					return e.Text
				}
			}
			return ""
		}
		if want := "Goal set: " + p; goal() != want {
			t.Errorf("busy=%v: goal %q, want %q", busy, goal(), want)
		}
		if busy {
			modelEvents(m, protocol.Result{})
			if want := "Goal set: " + p; goal() != want {
				t.Errorf("busy=%v, sent: goal %q, want %q", busy, goal(), want)
			}
		}
		if len(*sent) != 1 || modelUserText((*sent)[0]) != "/goal fix\nthe\ntests\nnow" {
			t.Errorf("busy=%v: sent %#v", busy, *sent)
		}
	}
}

// modelPasteScreen is what m draws, without colours.
func modelPasteScreen(m *Model) string { return ansi.Strip(m.View().Content) }

// modelPasteUnderlined reports whether text is drawn underlined in screen v.
func modelPasteUnderlined(v, text string) bool {
	var under strings.Builder
	for _, m := range regexp.MustCompile("\x1b\\[([0-9;]*)m([^\x1b]*)").FindAllStringSubmatch(v, -1) {
		switch {
		case m[2] == "": // a reset between two runs
		case slices.Contains(strings.Split(m[1], ";"), "4"):
			under.WriteString(m[2])
		default:
			under.WriteString("\x00")
		}
	}
	return strings.Contains(under.String(), text)
}

// modelPasteNew is a live model on a screen too low for the IDE: the chat has it all.
func modelPasteNew(t *testing.T) *Model {
	t.Helper()
	m, _ := modelNew(t, false)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: drawIDEH - 1})
	return m
}

// A prompt sent keeps a long paste folded in the chat: its placeholder, underlined to click. A
// click opens it to the text in its place, and stays open as the chat is drawn anew, resized and
// scrolled; a click on the text folds it again. A picture keeps its placeholder, which no click
// opens, and a short paste, no placeholder, is text like the rest.
func TestPasteFoldedInChat(t *testing.T) {
	m := modelPasteNew(t)
	modelPress(m, inputTyped("See ")...)
	modelPasteRun(m, "alpha\nbeta\ngamma\ndelta")
	modelPasteRun(m, " short ")
	picture := m.attach(attachment{image: &protocol.Image{Media: "image/png", Data: []byte{0}}})
	m.Input.insert(picture)
	modelPress(m, inputKey("enter"))
	const p = "[Pasted text #1 +3 lines]"
	e := m.Chat[len(m.Chat)-1]
	if e.Text != "See "+p+" short "+picture || e.open != "" {
		t.Fatalf("chat %#v", e)
	}
	v := m.View().Content
	if s := modelPasteScreen(m); !strings.Contains(s, "See "+p+" short [Image #2]") || strings.Contains(s, "beta") {
		t.Errorf("folded:\n%s", s)
	}
	if a, b := modelPasteUnderlined(v, p), modelPasteUnderlined(v, picture); !a || b {
		t.Errorf("the placeholder underlined %v, the picture's %v", a, b)
	}

	modelMouseClick(t, m, picture)
	if s := modelPasteScreen(m); m.Chat[len(m.Chat)-1].open != "" || !strings.Contains(s, picture) {
		t.Errorf("a click on the picture: open %q\n%s", m.Chat[len(m.Chat)-1].open, s)
	}

	click := func(x, y int) {
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	x, y := modelMouseAt(t, m, p)
	click(x-1, y) // the space before it
	if m.Chat[len(m.Chat)-1].open != "" {
		t.Errorf("a click before the placeholder opened it")
	}
	click(x+len(p)-1, y) // its "]"
	open := func(when string) {
		t.Helper()
		s := modelPasteScreen(m)
		if strings.Contains(s, p) || !strings.Contains(s, "See alpha") || !strings.Contains(s, "gamma") || !strings.Contains(s, "delta short [Image #2]") {
			t.Errorf("%s: want the text in place of the placeholder:\n%s", when, s)
		}
	}
	open("opened")
	if e := m.Chat[len(m.Chat)-1]; e.open != p || e.Text != "See "+p+" short "+picture {
		t.Errorf("opened: chat %#v", e)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: drawIDEH - 1})
	open("resized")
	m.Chat = append(m.Chat, ChatEntry{Kind: AssistantEntry, Text: strings.Repeat("more\n\n", 40)})
	modelMouseWheel(m, true)
	modelMouseWheel(m, true)
	modelMouseWheel(m, true)
	modelMouseWheel(m, true)
	m.View()
	m.ChatScroll = m.chatMax // the top of the chat
	open("scrolled")

	modelMouseClick(t, m, "gamma") // not its first row: it stays open
	if got := m.Chat[len(m.Chat)-2].open; got != p || !strings.Contains(modelPasteScreen(m), "gamma") {
		t.Errorf("a click on the text's third row: open %q", got)
	}
	modelMouseClick(t, m, "alpha")
	if s := modelPasteScreen(m); m.Chat[len(m.Chat)-2].open != "" || !strings.Contains(s, "See "+p) || strings.Contains(s, "gamma") {
		t.Errorf("a click on the text's first row: open %q\n%s", m.Chat[len(m.Chat)-2].open, s)
	}
}

// Each prompt opens on its own: the same paste sent again from the history stays folded there.
func TestPasteOpensInItsPromptAlone(t *testing.T) {
	m := modelPasteNew(t)
	modelPasteRun(m, "one\ntwo\nthree\nfour")
	modelPress(m, inputKey("enter"))
	m.Status.Busy = false
	modelPress(m, inputKey("up"), inputKey("enter"))
	if len(m.Chat) != 2 || m.Chat[0].Text != m.Chat[1].Text {
		t.Fatalf("chat %#v", m.Chat)
	}
	modelMouseClick(t, m, "[Pasted text #1 +3 lines]")
	if m.Chat[0].open != "[Pasted text #1 +3 lines]" || m.Chat[1].open != "" {
		t.Errorf("open %q %q, want the one clicked", m.Chat[0].open, m.Chat[1].open)
	}
	if s := modelPasteScreen(m); !strings.Contains(s, "[Pasted text #1 +3 lines]") || !strings.Contains(s, "four") {
		t.Errorf("one folded, one open:\n%s", s)
	}
}

// A drag over a pasted text selects what is drawn, the placeholder or the text, and opens or
// folds nothing.
func TestPasteDragSelectsWhatIsShown(t *testing.T) {
	m := modelPasteNew(t)
	modelPress(m, inputTyped("See ")...)
	modelPasteRun(m, "alpha\nbeta\ngamma\ndelta")
	modelPress(m, inputKey("enter"))
	const p = "[Pasted text #1 +3 lines]"
	x, y := modelMouseAt(t, m, p)
	m.Update(tea.MouseClickMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x + len(p) - 2, Y: y, Button: tea.MouseLeft})
	m.View()
	if m.Update(tea.MouseReleaseMsg{X: x + len(p) - 2, Y: y, Button: tea.MouseLeft}); m.sel.text != "Pasted text #1 +3 lines" || m.Chat[0].open != "" {
		t.Errorf("drag over the placeholder: copied %q, open %q", m.sel.text, m.Chat[0].open)
	}
	m.sel = selection{}
	modelMouseClick(t, m, p)
	x, y = modelMouseAt(t, m, "beta")
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x + 2, Y: y + 1, Button: tea.MouseLeft})
	m.View()
	if m.Update(tea.MouseReleaseMsg{X: x + 2, Y: y + 1, Button: tea.MouseLeft}); m.sel.text != "beta\ngam" || m.Chat[0].open != p {
		t.Errorf("drag over the text: copied %q, open %q", m.sel.text, m.Chat[0].open)
	}
}

// A prompt queued behind a turn keeps its paste folded too; opened there, it stays open as it
// joins the chat, and the export has the text as sent.
func TestPasteFoldedWhileQueued(t *testing.T) {
	m := modelPasteNew(t)
	m.Status.Busy, m.Status.State = true, "thinking"
	modelPasteRun(m, "1\n2\n3\n4")
	modelPress(m, inputKey("enter"))
	const p = "[Pasted text #1 +3 lines]"
	if s := modelPasteScreen(m); len(m.pending) != 1 || !strings.Contains(s, p) || strings.Contains(s, "› 1") {
		t.Fatalf("queued:\n%s", s)
	}
	modelMouseClick(t, m, p)
	if s := modelPasteScreen(m); strings.Contains(s, p) || !strings.Contains(s, "› 1") {
		t.Errorf("queued, opened:\n%s", s)
	}
	modelEvents(m, protocol.Result{})
	if e := m.Chat[len(m.Chat)-1]; len(m.pending) != 0 || e.open != p || e.Text != p || len(m.queuedOpen) != 0 {
		t.Errorf("sent: pending %v, chat %#v, queued open %v", m.pending, e, m.queuedOpen)
	}
	if got := drawExport(m.Chat, "p", "now"); !strings.Contains(got, "›** 1\n2\n3\n4") {
		t.Errorf("export %q", got)
	}
}

// A placeholder wrapped over lines takes a click on each of them, an opened text over many one on
// its first only; the blank lines of the text are not drawn.
func TestPasteFoldWraps(t *testing.T) {
	const p = "[Pasted text #1 +3 lines]"
	e := ChatEntry{Kind: UserEntry, Text: "ab " + p + " cd [Pasted text #9]", pastes: &pasteSet{texts: map[string]string{p: "x\n\ny\nzz"}}}
	cut := func(lines []string, hits []pasteHit) string {
		var got []string
		for _, h := range hits {
			if h.p != p {
				t.Errorf("hit %#v", h)
			}
			got = append(got, ansi.Cut(ansi.Strip(lines[h.line]), h.x0, h.x1))
		}
		return strings.Join(got, "|")
	}
	lines, hits := drawEntryHits(e, 14)
	if got := cut(lines, hits); len(hits) < 2 || strings.ReplaceAll(got, "|", " ") != p {
		t.Errorf("folded: %q in\n%s", got, strings.Join(lines, "\n"))
	}
	e.open = p
	lines, hits = drawEntryHits(e, 14)
	if got := cut(lines, hits); got != "x" || len(lines) != 5 || ansi.Strip(lines[0]) != "› ab x" || ansi.Strip(lines[2]) != "  zz cd" {
		t.Errorf("open: %q in\n%s", got, strings.Join(lines, "\n"))
	}
}

// Two queued prompts of the same placeholder open and fold each on its own, and go to the chat
// as they were left.
func TestPasteQueuedPromptsApart(t *testing.T) {
	const p = "[Pasted text #1 +3 lines]"
	m := modelPasteNew(t)
	m.Status.Busy, m.Status.State = true, "thinking"
	modelPasteRun(m, "1\n2\n3\n4")
	modelPress(m, inputKey("enter"))
	m.pending = append(m.pending, m.pending[0])
	row := func(text string, last bool) (x, y int) { // of text on the screen, the first or the last
		t.Helper()
		x, y = -1, -1
		for r, l := range strings.Split(modelPasteScreen(m), "\n") {
			if i := strings.Index(l, text); i >= 0 && (last || y < 0) {
				x, y = i, r
			}
		}
		if y < 0 {
			t.Fatalf("no %q on the screen:\n%s", text, modelPasteScreen(m))
		}
		return x, y
	}
	opened := func() []string {
		var open []string
		for _, e := range m.chatEntries() {
			if e.Queued {
				open = append(open, e.open)
			}
		}
		return open
	}
	click := func(text string, last bool, dx int) {
		x, y := row(text, last)
		x += dx
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	click(p, true, 0)
	if got := opened(); !slices.Equal(got, []string{"", p}) {
		t.Fatalf("the second opened: %q", got)
	}
	click(p, false, 0)
	if got := opened(); !slices.Equal(got, []string{p, p}) {
		t.Fatalf("both opened: %q", got)
	}
	click("› 1", false, 2) // the first row of the first text
	if got := opened(); !slices.Equal(got, []string{"", p}) {
		t.Fatalf("the first folded: %q", got)
	}
	modelEvents(m, protocol.Result{})
	if n := len(m.Chat); n < 2 || m.Chat[n-2].open != "" || m.Chat[n-1].open != p || len(m.queuedOpen) != 0 {
		t.Errorf("sent: chat %#v, queued open %q", m.Chat, m.queuedOpen)
	}
}

// The tokens of a turn arriving between the press on a placeholder and the release do not lose the
// click.
func TestPasteClickSurvivesTokens(t *testing.T) {
	const p = "[Pasted text #1 +3 lines]"
	m := modelPasteNew(t)
	modelPasteRun(m, "one\ntwo\nthree\nfour")
	modelPress(m, inputKey("enter"))
	x, y := modelMouseAt(t, m, p)
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Chat[0].Tokens = protocol.Usage{Input: 5, Output: 7}
	m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.Chat[0].open != p {
		t.Errorf("open %q, want the placeholder opened", m.Chat[0].open)
	}
}

// A queued prompt that leaves the queue before another takes nothing of that one's open text.
func TestPasteQueuedOpenFollowsQueue(t *testing.T) {
	m := modelPasteNew(t)
	m.Status.Busy, m.Status.State = true, "thinking"
	modelPasteRun(m, "a\nb\nc\nd")
	modelPress(m, inputKey("enter"))
	modelPasteRun(m, "e\nf\ng\nh")
	modelPress(m, inputKey("enter"))
	const p2 = "[Pasted text #2 +3 lines]"
	modelMouseClick(t, m, p2)
	m.walkQueue(-1)
	m.walkQueue(-1) // the first is in the prompt
	m.Input = Input{}
	if !m.keepQueued() || len(m.pending) != 1 {
		t.Fatalf("the first did not leave the queue: %q", m.pending)
	}
	if e := m.chatEntries(); e[len(e)-1].open != p2 || !strings.Contains(modelPasteScreen(m), "› e") {
		t.Errorf("the second is folded: %#v", e[len(e)-1])
	}
}
