package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// /game — мини-игры поверх чата, пока Клод работает. Общий топ хранит мозг.

const (
	gmMenu = iota
	gmPlay
	gmTop
)

type gameUI struct {
	mode    int
	idx     int // выбранная игра в меню
	g       game
	id      string
	gen     int
	paused  bool
	sent    bool
	tops    map[string]Ev
	topGame int
	doneAt  time.Time // Клод закончил, пока играли
}

type gameTickMsg struct{ gen int }

func gameTick(gen int, d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return gameTickMsg{gen} })
}

func gameIdx(id string) int {
	for i, g := range gameList {
		if g.id == id {
			return i
		}
	}
	return -1
}

func (m *model) openGame(arg string) tea.Cmd {
	if m.game == nil {
		m.game = &gameUI{tops: map[string]Ev{}}
	}
	for _, g := range gameList {
		_ = m.c.Send(map[string]any{"t": "top", "game": g.id})
	}
	m.pal, m.panelOn = nil, false
	m.ta.Blur()
	arg = strings.ToLower(strings.TrimSpace(arg))
	if arg == "top" || arg == "топ" {
		m.game.mode = gmTop
		return nil
	}
	for i, g := range gameList {
		if arg != "" && (g.id == arg || strings.HasPrefix(strings.ToLower(g.name), arg)) {
			m.game.idx = i
			return m.startGame()
		}
	}
	m.game.mode = gmMenu
	return nil
}

func (m *model) closeGame() {
	if m.game != nil && m.game.mode == gmPlay {
		m.submitScore()
	}
	m.game = nil
	m.ta.Focus()
	m.layout()
	m.refresh()
}

// масштаб пикселей: крупно, если влезает по высоте
func (m *model) gameScale(rowsAt2 int) int {
	if m.vp.Height-5 >= rowsAt2 && m.w-10 >= 40 {
		return 2
	}
	return 1
}

func (m *model) startGame() tea.Cmd {
	gi := gameList[m.game.idx]
	scale := 1
	switch gi.id {
	case "snake":
		scale = m.gameScale(14)
	case "tetris":
		scale = m.gameScale(20)
	}
	m.game.g, m.game.id = gi.mk(scale), gi.id
	m.game.mode, m.game.paused, m.game.sent = gmPlay, false, false
	m.game.gen++
	if d := m.game.g.speed(); d > 0 {
		return gameTick(m.game.gen, d)
	}
	return nil
}

func (m *model) submitScore() {
	gu := m.game
	if gu == nil || gu.g == nil || gu.sent {
		return
	}
	gu.sent = true
	if s := gu.g.score(); s > 0 {
		_ = m.c.Send(map[string]any{"t": "score", "game": gu.id, "score": s})
	}
}

func (m *model) onGameTick(msg gameTickMsg) tea.Cmd {
	gu := m.game
	if gu == nil || msg.gen != gu.gen || gu.mode != gmPlay || gu.g == nil {
		return nil
	}
	if gu.paused || m.ask != nil { // пауза; на вопрос Клода — тоже
		return gameTick(gu.gen, 150*time.Millisecond)
	}
	gu.g.step()
	if gu.g.over() {
		m.submitScore()
		return nil
	}
	return gameTick(gu.gen, gu.g.speed())
}

func (m *model) gameKey(msg tea.KeyMsg) tea.Cmd {
	gu := m.game
	k := msg.String()
	if k == "ctrl+c" {
		m.closeGame()
		return nil
	}
	switch gu.mode {
	case gmMenu:
		switch dirKey(k) {
		case "up":
			gu.idx = (gu.idx + len(gameList) - 1) % len(gameList)
		case "down":
			gu.idx = (gu.idx + 1) % len(gameList)
		case "enter", "space":
			return m.startGame()
		case "t", "е", "tab":
			gu.mode, gu.topGame = gmTop, gu.idx
		case "esc", "q", "й":
			m.closeGame()
		default:
			if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(gameList) {
				gu.idx = int(k[0] - '1')
				return m.startGame()
			}
		}
	case gmTop:
		switch dirKey(k) {
		case "left", "up":
			gu.topGame = (gu.topGame + len(gameList) - 1) % len(gameList)
		case "right", "down", "tab":
			gu.topGame = (gu.topGame + 1) % len(gameList)
		case "enter", "space":
			gu.idx = gu.topGame
			return m.startGame()
		default:
			if k == "esc" || k == "t" || k == "е" || k == "q" || k == "й" {
				gu.mode = gmMenu
			}
		}
	case gmPlay:
		if gu.g.over() {
			switch dirKey(k) {
			case "enter", "space", "r", "к":
				return m.startGame()
			case "t", "е", "tab":
				gu.mode, gu.topGame = gmTop, gu.idx
			case "esc", "q", "й":
				gu.mode = gmMenu
			}
			return nil
		}
		switch k {
		case "esc", "q", "й":
			m.submitScore()
			gu.mode = gmMenu
			return nil
		case "p", "з":
			gu.paused = !gu.paused
			return nil
		}
		if gu.paused {
			gu.paused = false
			return nil
		}
		gu.g.key(k)
		if gu.g.over() {
			m.submitScore()
		}
	}
	return nil
}

// --- рендер ---

func medal(i int) string {
	switch i {
	case 0:
		return "🥇"
	case 1:
		return "🥈"
	case 2:
		return "🥉"
	}
	return fmt.Sprintf("%2d.", i+1)
}

func (m *model) claudeLine() string {
	switch {
	case m.busy:
		st := "думает"
		if m.live != nil && len(m.live.Steps) > 0 {
			st = m.live.Steps[len(m.live.Steps)-1]
		} else if m.live != nil && m.live.Text != "" {
			st = "пишет ответ"
		}
		return m.shimmer("Клод работает") + m.th.Faint.Render(" · ") + m.th.Muted.Render(trunc(st, max(10, m.w-30)))
	case m.game != nil && !m.game.doneAt.IsZero():
		return m.th.Ok.Render("✓ Клод ответил") + m.th.Faint.Render(" — Esc, чтобы вернуться к чату")
	}
	return m.th.Faint.Render("Клод свободен — Esc, чтобы вернуться к чату")
}

func (m *model) gameView(h int) string {
	gu := m.game
	iw := m.w - 8
	var title string
	var body []string
	var hint string
	switch gu.mode {
	case gmMenu:
		title = m.th.Accent.Bold(true).Render("🎮 Мини-игры") + m.th.Faint.Render("  — играй, пока Клод работает")
		body = append(body, "")
		for i, g := range gameList {
			best := ""
			if t := gu.tops[g.id]; t != nil && t.F("my") > 0 {
				best = fmt.Sprintf("рекорд %d", int(t.F("my")))
				if p := int(t.F("place")); p > 0 {
					best += fmt.Sprintf(" · #%d из %d", p, int(t.F("total")))
				}
			}
			line := fmt.Sprintf(" %d  %s  %-11s %s", i+1, g.icon, g.name, m.th.Muted.Render(g.desc))
			if i == gu.idx {
				body = append(body, m.th.Accent.Render("❯")+lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(m.th.P.Text)).Render(line)+"   "+m.th.Warn.Render(best))
			} else {
				body = append(body, " "+m.th.Text.Render(line)+"   "+m.th.Faint.Render(best))
			}
		}
		hint = "↑↓ — выбрать · Enter — играть · T — топ · Esc — к чату"
	case gmTop:
		g := gameList[gu.topGame]
		var tabs []string
		for i, x := range gameList {
			if i == gu.topGame {
				tabs = append(tabs, lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Accent)).Foreground(lipgloss.Color(m.th.P.Panel)).Bold(true).Padding(0, 1).Render(x.icon+" "+x.name))
			} else {
				tabs = append(tabs, m.th.Muted.Padding(0, 1).Render(x.name))
			}
		}
		title = m.th.Accent.Bold(true).Render("🏆 Топ игроков") + "  " + strings.Join(tabs, "")
		body = append(body, "")
		t := gu.tops[g.id]
		if t == nil {
			body = append(body, m.th.Faint.Render("   загружаю…"))
		} else if len(t.L("items")) == 0 {
			body = append(body, m.th.Faint.Render("   пока никто не играл — будь первым"))
		} else {
			for i, it := range t.L("items") {
				e := Ev(it.(map[string]any))
				name := trunc(e.S("name"), 20)
				line := fmt.Sprintf("  %s  %-20s  %8d", medal(i), name, int(e.F("score")))
				if e.B("me") {
					body = append(body, m.th.Accent.Bold(true).Render(line+"  ← ты"))
				} else if i < 3 {
					body = append(body, m.th.Text.Render(line))
				} else {
					body = append(body, m.th.Muted.Render(line))
				}
			}
			if p := int(t.F("place")); p > 10 {
				body = append(body, m.th.Faint.Render("   …"), m.th.Accent.Render(fmt.Sprintf("  %3d.  ты — %d", p, int(t.F("my")))))
			}
		}
		hint = "←→ — игра · Enter — сыграть · Esc — назад"
	case gmPlay:
		gi := gameList[gu.idx]
		sc := gu.g.score()
		best := 0
		if t := gu.tops[gu.id]; t != nil {
			best = int(t.F("my"))
		}
		title = m.th.Accent.Bold(true).Render(gi.icon+" "+gi.name) + m.th.Faint.Render("   счёт ") + m.th.Text.Bold(true).Render(fmt.Sprint(sc))
		if best > 0 {
			title += m.th.Faint.Render("   рекорд ") + m.th.Warn.Render(fmt.Sprint(max(best, sc)))
		}
		board := gu.g.view(m.th)
		if gu.g.over() {
			msg := "Игра окончена"
			if sc > best && sc > 0 {
				msg = "🎉 Новый рекорд!"
			}
			ov := []string{"", m.th.Err.Bold(true).Render(msg) + m.th.Text.Render(fmt.Sprintf("  счёт %d", sc)), m.th.Muted.Render("Enter — ещё раз · T — топ · Esc — меню"), ""}
			mid := max(0, len(board)/2-2)
			for i, l := range ov {
				if mid+i < len(board) {
					board[mid+i] = lipgloss.PlaceHorizontal(lipgloss.Width(board[0]), lipgloss.Center, l)
				}
			}
		} else if gu.paused {
			mid := len(board) / 2
			board[mid] = lipgloss.PlaceHorizontal(lipgloss.Width(board[0]), lipgloss.Center, m.th.Warn.Bold(true).Render("⏸ пауза — любая клавиша"))
		}
		body = append(body, board...)
		hint = gu.g.hint() + " · P — пауза · Esc — меню"
	}
	// сборка в рамку ровно на h строк
	inner := h - 2
	lines := []string{title, ""}
	room := inner - 4
	if len(body) > room {
		if gu.mode == gmPlay {
			body = []string{"", m.th.Warn.Render("окно маловато для этой игры — растяни терминал")}
		} else {
			body = body[:room]
		}
	}
	if gu.mode == gmPlay && len(body) < room { // поле — по центру по высоте
		pad := (room - len(body)) / 2
		body = append(make([]string, pad), body...)
	}
	bw := 0
	for _, l := range body {
		bw = max(bw, lipgloss.Width(l))
	}
	for _, l := range body {
		if gu.mode == gmPlay {
			lines = append(lines, lipgloss.PlaceHorizontal(iw, lipgloss.Center, lipgloss.PlaceHorizontal(bw, lipgloss.Left, l)))
		} else {
			lines = append(lines, l)
		}
	}
	for len(lines) < inner-2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.th.Faint.Render(trunc(hint, iw)), m.claudeLine())
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Accent)).
		Padding(0, 2).Width(m.w - 2).MarginLeft(0).Render(strings.Join(lines, "\n"))
}
