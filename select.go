package main

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Выделение мышью: зажал и тянешь — подсветка, отпустил — текст в буфере обмена (как в tmux).

type selState struct {
	down, on       bool
	x0, y0, x1, y1 int
}

// norm — начало и конец выделения по порядку чтения.
func (s selState) norm() (int, int, int, int) {
	if s.y1 < s.y0 || (s.y1 == s.y0 && s.x1 < s.x0) {
		return s.x1, s.y1, s.x0, s.y0
	}
	return s.x0, s.y0, s.x1, s.y1
}

// span — какие колонки строки y выделены [a, b).
func (s selState) span(y, w int) (int, int, bool) {
	ax, ay, bx, by := s.norm()
	if y < ay || y > by {
		return 0, 0, false
	}
	a, b := 0, w
	if y == ay {
		a = ax
	}
	if y == by {
		b = bx + 1
	}
	return a, max(a, b), true
}

// mouseSel — true, если событие ушло на выделение.
func (m *model) mouseSel(msg tea.MouseMsg) bool {
	switch {
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		m.sel = selState{down: true, x0: msg.X, y0: msg.Y, x1: msg.X, y1: msg.Y}
		return false // обычный клик (курсор в поле) — тоже
	case msg.Action == tea.MouseActionMotion && m.sel.down:
		m.sel.x1, m.sel.y1 = msg.X, msg.Y
		m.sel.on = m.sel.on || msg.X != m.sel.x0 || msg.Y != m.sel.y0
		return true
	case msg.Action == tea.MouseActionRelease && m.sel.down:
		m.sel.down = false
		if m.sel.on {
			m.sel.x1, m.sel.y1 = msg.X, msg.Y
			if t := m.selText(); t != "" {
				copyText(t)
				m.flash("скопировал выделенное")
				m.selAt = time.Now()
			}
			return true
		}
	}
	return false
}

func (m *model) selText() string {
	lines := strings.Split(m.screen, "\n")
	var out []string
	for y := range lines {
		a, b, ok := m.sel.span(y, m.w)
		if !ok {
			continue
		}
		t := ansi.Strip(ansi.Cut(lines[y], a, b))
		t = strings.TrimRight(t, " ")
		t = strings.TrimLeft(t, "┃│ ")
		t = strings.TrimRight(t, "│ ")
		out = append(out, t)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// paintSel — подсветить выделение поверх готового кадра.
func (m *model) paintSel(view string) string {
	if !m.sel.on {
		return view
	}
	lines := strings.Split(view, "\n")
	hl := lipgloss.NewStyle().Reverse(true)
	for y, l := range lines {
		a, b, ok := m.sel.span(y, m.w)
		if !ok {
			continue
		}
		w := lipgloss.Width(l)
		if a >= w {
			continue
		}
		b = min(b, w)
		lines[y] = ansi.Truncate(l, a, "") + "\x1b[0m" + hl.Render(ansi.Strip(ansi.Cut(l, a, b))) + ansi.TruncateLeft(l, b, "")
	}
	return strings.Join(lines, "\n")
}

func copyText(t string) {
	if err := clipboard.WriteAll(t); err != nil { // нет системного буфера (ssh, Linux без xclip) — через терминал, OSC 52
		fmt.Fprint(os.Stdout, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(t))+"\x07")
	}
}

// taSelKey — клавиши при выделенном тексте в поле: Del/Backspace удаляют, печать заменяет, Ctrl+C копирует. true — съели клавишу.
func (m *model) taSelKey(msg tea.KeyMsg) bool {
	k := msg.String()
	if k == "ctrl+a" && m.ta.Value() != "" {
		m.ta.SelectAll()
		return true
	}
	if !m.ta.HasSel() {
		return false
	}
	switch k {
	case "backspace", "delete", "ctrl+h", "ctrl+x":
		if k == "ctrl+x" {
			copyText(m.ta.SelText())
		}
		m.ta.DeleteSel()
		return true
	case "ctrl+c":
		copyText(m.ta.SelText())
		m.ta.ClearSel()
		m.flash("скопировал")
		return true
	case "esc":
		m.ta.ClearSel()
		return true
	}
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace || k == "ctrl+v" || msg.Paste {
		m.ta.DeleteSel() // печать поверх выделенного — заменяет его
	} else {
		m.ta.ClearSel()
	}
	return false
}

// printable — в «буквах» есть хоть один печатный символ (не пустое событие от модификатора).
func printable(r []rune) bool {
	for _, c := range r {
		if c >= 0x20 && c != 0x7f {
			return true
		}
	}
	return false
}
