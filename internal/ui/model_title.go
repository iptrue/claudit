package ui

import (
	"cmp"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// The terminal's title tells claudit's windows apart: a mark for what claude does, the name of
// the conversation and the project. Only an explicit /rename or saved session name is used.

// The most cells the title gives the conversation's name and the project, so that a tab bar
// still shows several windows.
const (
	titleName    = 40
	titleProject = 24
)

// The marks of the title: claude works, a turn that ended while the user was away went well or
// failed, claude exited.
const (
	titleBusy   = "●"
	titleDone   = "✓"
	titleFailed = "!"
	titleExited = "✗"
)

// sessionName is the explicit name from /rename or the resumed conversation.
func (m *Model) sessionName() string { return cmp.Or(m.naming, m.named) }

// project is the name of the folder claude works in, for the title; "" while not known.
func (m *Model) project() string {
	root := m.Sim.State().Root
	if root == "" {
		return ""
	}
	if name := filepath.Base(root); name != string(filepath.Separator) { // a root has no name
		return name
	}
	return ""
}

// titleText is s cleaned for a title: one line, no escapes, control or format characters (those
// of bidirectional text, zero-width ones), single spaces, at most w cells.
func titleText(s string, w int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, drawOneLine(s))
	return ansi.Truncate(strings.Join(strings.Fields(s), " "), w, "…")
}

// claude -p runs /rename itself: it saves the name in the conversation's file, where /resume
// finds it, and says which name it took. That can differ from the one asked for: another live
// session may hold it.

// renameSent notes the prompt on its way to claude: a /rename's name shows at once, until claude
// says which it took.
func (m *Model) renameSent(text string) {
	cmd, isCmd := slash(text)
	m.renameTurn = isCmd && (cmd == "rename" || cmd == "name")
	if m.renameTurn {
		m.naming = strings.TrimSpace(strings.TrimPrefix(text, "/"+cmd))
	}
}

// renamedRe reads the name out of claude's reply to /rename (claude 2.1.321): "Session renamed
// to: <name>", maybe with why it is not the one asked for, and what failed to keep it.
var renamedRe = regexp.MustCompile(`^Session (?:renamed to|is named): (.+?)(?: \("[^"]*" is held by another live session on this machine\)| \(a newer rename landed first\))?(?:\. (?:The new name may not last|Other sessions may still show the old name)[^\n]*)?$`)

// renamed takes the name claude's reply to /rename says it took.
func (m *Model) renamed(reply string) {
	if r := renamedRe.FindStringSubmatch(strings.TrimSpace(reply)); r != nil {
		m.named, m.naming = r[1], ""
	}
}

// nameReport answers /rename without a name: what the conversation is called. Claude Code would
// have a model make a name up.
func (m *Model) nameReport() string {
	if name := m.sessionName(); name != "" {
		return "This conversation is named " + drawOneLine(name) + " · /rename <name> renames it"
	}
	return "This conversation has no name · /rename <name> names it"
}
