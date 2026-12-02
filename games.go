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
	typing  bool      // Tab: клавиши — в поле ввода, игра на паузе
	side    bool      // окошко справа (иначе снизу)
	pw, ph  int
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
	m.game.typing = false
	defer func() { m.layout(); m.refresh() }()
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

// масштаб пикселей: крупно, если окошко справа влезает и чату остаётся место
func (m *model) gameScale(rowsAt2, colsAt2 int) int {
	if m.fullVH()-4 >= rowsAt2 && m.w-colsAt2-6 >= 50 {
		return 2
	}
	return 1
}

func (m *model) startGame() tea.Cmd {
	gi := gameList[m.game.idx]
	scale := 1
	switch gi.id {
	case "snake":
		scale = m.gameScale(14, 40)
	case "tetris":
		scale = m.gameScale(20, 33)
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
	if gu.paused || gu.typing || m.ask != nil { // пауза; на вопрос Клода — тоже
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
	if k == "tab" && !(gu.mode == gmTop) { // к чату: поле ввода, игра на паузе
		gu.typing = true
		m.ta.Focus()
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
		case "t", "е":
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
			case "t", "е":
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

// --- окошко игры: справа от чата или под ним (зависит от игры и размера терминала) ---

const gamePanelW = 34 // ширина меню/топа (без рамки)

// gameBody — строки окошка без рамки и его ширина (постоянная для режима, чтобы окно не дёргалось).
func (m *model) gameBody() ([]string, int) {
	gu := m.game
	var lines []string
	w := gamePanelW
	switch gu.mode {
	case gmMenu:
		lines = append(lines, m.th.Accent.Bold(true).Render("🎮 Мини-игры"), "")
		for i, g := range gameList {
			best := ""
			if t := gu.tops[g.id]; t != nil && t.F("my") > 0 {
				best = fmt.Sprint(int(t.F("my")))
			}
			name := fmt.Sprintf("%d %s %s", i+1, g.icon, g.name)
			pad := max(1, w-2-lipgloss.Width(name)-lipgloss.Width(best))
			if i == gu.idx {
				lines = append(lines, m.th.Accent.Render("❯ ")+m.th.Text.Bold(true).Render(name)+strings.Repeat(" ", pad)+m.th.Warn.Render(best))
			} else {
				lines = append(lines, "  "+m.th.Muted.Render(name)+strings.Repeat(" ", pad)+m.th.Faint.Render(best))
			}
		}
		lines = append(lines, "", m.th.Faint.Render(trunc(gameList[gu.idx].desc, w)), "",
			m.th.Faint.Render("↑↓ Enter · T — топ · Esc"))
	case gmTop:
		g := gameList[gu.topGame]
		lines = append(lines, m.th.Accent.Bold(true).Render("🏆 Топ")+m.th.Faint.Render("  ◀ ")+m.th.Text.Bold(true).Render(g.icon+" "+g.name)+m.th.Faint.Render(" ▶"), "")
		t := gu.tops[g.id]
		n := 0
		switch {
		case t == nil:
			lines = append(lines, m.th.Faint.Render(" загружаю…"))
			n = 1
		case len(t.L("items")) == 0:
			lines = append(lines, m.th.Faint.Render(" пока никто не играл"))
			n = 1
		default:
			for i, it := range t.L("items") {
				e := Ev(it.(map[string]any))
				sc := fmt.Sprint(int(e.F("score")))
				name := trunc(e.S("name"), w-12)
				l := medal(i) + " " + name
				l += strings.Repeat(" ", max(1, w-lipgloss.Width(l)-lipgloss.Width(sc))) + sc
				switch {
				case e.B("me"):
					lines = append(lines, m.th.Accent.Bold(true).Render(l))
				case i < 3:
					lines = append(lines, m.th.Text.Render(l))
				default:
					lines = append(lines, m.th.Muted.Render(l))
				}
				n++
			}
			if p := int(t.F("place")); p > 10 {
				lines = append(lines, m.th.Accent.Render(fmt.Sprintf("%3d. ты — %d", p, int(t.F("my")))))
				n++
			}
		}
		for ; n < 11; n++ {
			lines = append(lines, "")
		}
		lines = append(lines, "", m.th.Faint.Render("←→ игра · Enter · Esc"))
	case gmPlay:
		gi := gameList[gu.idx]
		board := gu.g.view(m.th)
		bw := lipgloss.Width(board[0])
		w = max(bw, 26)
		sc := gu.g.score()
		best := 0
		if t := gu.tops[gu.id]; t != nil {
			best = int(t.F("my"))
		}
		l := m.th.Accent.Bold(true).Render(gi.icon+" "+gi.name) + "  " + m.th.Text.Bold(true).Render(fmt.Sprint(sc))
		if best > 0 {
			r := m.th.Faint.Render("рекорд ") + m.th.Warn.Render(fmt.Sprint(max(best, sc)))
			l += strings.Repeat(" ", max(1, w-lipgloss.Width(l)-lipgloss.Width(r))) + r
		}
		lines = append(lines, l)
		bgc := lipgloss.Color(m.th.P.Panel)
		// надпись поверх поля — на фоне поля, а не дырой в нём
		over := func(rows ...[2]any) {
			mid := max(0, len(board)/2-len(rows)/2)
			for i, r := range rows {
				if mid+i >= len(board) {
					continue
				}
				t := r[1].(string)
				txt := r[0].(lipgloss.Style).Background(bgc).Render(t)
				l := max(0, (bw-lipgloss.Width(t))/2)
				pad := lipgloss.NewStyle().Background(bgc)
				board[mid+i] = pad.Render(strings.Repeat(" ", l)) + txt + pad.Render(strings.Repeat(" ", max(0, bw-l-lipgloss.Width(t))))
			}
		}
		switch {
		case gu.g.over():
			msg := "Игра окончена"
			if sc > best && sc > 0 {
				msg = "🎉 Новый рекорд!"
			}
			over([2]any{m.th.Err.Bold(true), msg}, [2]any{m.th.Text, fmt.Sprintf("счёт %d", sc)}, [2]any{m.th.Muted, "Enter — ещё · Esc — меню"})
		case gu.typing:
			over([2]any{m.th.Warn.Bold(true), "⏸ пишешь в чат"}, [2]any{m.th.Muted, "Tab — обратно к игре"})
		case gu.paused:
			over([2]any{m.th.Warn.Bold(true), "⏸ пауза"}, [2]any{m.th.Muted, "любая клавиша"})
		}
		for _, b := range board {
			lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, b))
		}
		lines = append(lines, m.th.Faint.Render(trunc(gu.g.hint()+" · P пауза · Tab чат · Esc", w)))
	}
	return lines, w
}

func (m *model) gameBox() string {
	lines, w := m.gameBody()
	bc := m.th.P.Accent
	if m.game.typing {
		bc = m.th.P.Border
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(bc)).
		Padding(0, 1).Width(w + 2).Render(strings.Join(lines, "\n"))
}

// gameDock — где окошко: справа (side) или снизу; размеры с рамкой. full — места нет ни там, ни там.
func (m *model) gameDock(vh int) (side bool, pw, ph int) {
	box := m.gameBox()
	pw, ph = lipgloss.Width(box), lipgloss.Height(box)
	wide := m.game.mode == gmPlay && m.game.id == "dino"
	sideOK := m.w-pw-1 >= 40 && ph <= vh
	botOK := vh-ph >= 5 && pw <= m.w
	switch {
	case wide && botOK:
		return false, pw, ph
	case sideOK:
		return true, pw, ph
	case botOK:
		return false, pw, ph
	}
	return m.w-pw-1 >= 20, pw, ph
}

// chatW — ширина чата: уже, если игра стоит справа.
func (m *model) chatW() int {
	if m.game != nil && m.game.side {
		return max(20, m.w-m.game.pw-1)
	}
	return m.w
}

func (m *model) gameView(h int) string {
	box := m.gameBox()
	if m.game.side {
		left := lipgloss.NewStyle().Width(m.vp.Width).Height(h).MaxHeight(h).Render(m.vp.View())
		return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", box)
	}
	return m.vp.View() + "\n" + lipgloss.PlaceHorizontal(m.w, lipgloss.Center, box)
}
