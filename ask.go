package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Вопросы Клода прямо в терминале (инструмент ask): выбор стрелками, галочки, «Другое — свой ответ», несколько вопросов вкладками.

type askOpt struct{ Label, Desc string }

type askQ struct {
	Q, Header string
	Opts      []askOpt
	Multi     bool
	Other     bool
}

type askState struct {
	id    string
	qs    []askQ
	cur   int
	idx   []int          // курсор в каждом вопросе
	chk   []map[int]bool // отмеченные (multi)
	text  []string       // свой ответ
	done  []bool
	saved string // что было в поле ввода до вопроса
}

func parseAsk(e Ev) *askState {
	a := &askState{id: e.S("id")}
	for _, x := range e.L("questions") {
		q, ok := x.(map[string]any)
		if !ok {
			continue
		}
		qe := Ev(q)
		aq := askQ{Q: qe.S("question"), Header: qe.S("header"), Multi: qe.B("multi"), Other: qe.B("other")}
		for _, o := range qe.L("options") {
			if om, ok := o.(map[string]any); ok {
				aq.Opts = append(aq.Opts, askOpt{Ev(om).S("label"), Ev(om).S("description")})
			}
		}
		if len(aq.Opts) == 0 {
			aq.Other = true
		}
		a.qs = append(a.qs, aq)
	}
	if len(a.qs) == 0 || a.id == "" {
		return nil
	}
	n := len(a.qs)
	a.idx, a.chk, a.text, a.done = make([]int, n), make([]map[int]bool, n), make([]string, n), make([]bool, n)
	for i := range a.chk {
		a.chk[i] = map[int]bool{}
	}
	return a
}

// строки вопроса: варианты, «Другое», для multi — «Готово»
func (a *askState) rows(i int) int {
	q := a.qs[i]
	n := len(q.Opts)
	if q.Other {
		n++
	}
	if q.Multi {
		n++
	}
	return n
}
func (a *askState) otherRow(i int) int {
	if !a.qs[i].Other {
		return -1
	}
	return len(a.qs[i].Opts)
}
func (a *askState) doneRow(i int) int {
	if !a.qs[i].Multi {
		return -1
	}
	return a.rows(i) - 1
}
func (a *askState) onOther() bool { return a.idx[a.cur] == a.otherRow(a.cur) }

func (m *model) startAsk(e Ev) {
	a := parseAsk(e)
	if a == nil {
		return
	}
	if m.ask != nil {
		m.asks = append(m.asks, a)
		return
	}
	m.openAsk(a)
}

func (m *model) openAsk(a *askState) {
	a.saved = m.ta.Value()
	m.ta.Reset()
	m.pal, m.panelOn = nil, false
	m.ask = a
	m.follow = true
	m.ta.Placeholder = " свой ответ — пиши и Enter"
}

func (m *model) closeAsk() {
	a := m.ask
	m.ask = nil
	m.ta.Placeholder = "/ — команды, или просто спроси Clawd…"
	m.ta.SetValue(a.saved)
	m.ta.CursorEnd()
	if len(m.asks) > 0 {
		n := m.asks[0]
		m.asks = m.asks[1:]
		m.openAsk(n)
	}
}

func (m *model) endAsk(id string) { // мозг закрыл вопрос сам (время вышло, ответили в другом месте)
	if m.ask != nil && m.ask.id == id {
		m.info("_вопрос закрыт без ответа_")
		m.closeAsk()
		return
	}
	for i, a := range m.asks {
		if a.id == id {
			m.asks = append(m.asks[:i], m.asks[i+1:]...)
			return
		}
	}
}

func (m *model) answers() []any {
	a := m.ask
	var out []any
	for i, q := range a.qs {
		var sel []string
		if q.Multi {
			for j, o := range q.Opts {
				if a.chk[i][j] {
					sel = append(sel, o.Label)
				}
			}
		} else if a.idx[i] < len(q.Opts) && a.text[i] == "" {
			sel = append(sel, q.Opts[a.idx[i]].Label)
		}
		out = append(out, map[string]any{"question": q.Q, "selected": sel, "text": a.text[i]})
	}
	return out
}

func (m *model) submitAsk() {
	a := m.ask
	ans := m.answers()
	_ = m.c.Send(map[string]any{"t": "appres", "id": a.id, "ok": true, "data": map[string]any{"answers": ans}})
	var lines []string
	for i, x := range ans {
		r := x.(map[string]any)
		parts := append([]string{}, r["selected"].([]string)...)
		if t := r["text"].(string); t != "" {
			parts = append(parts, "«"+t+"»")
		}
		h := a.qs[i].Header
		if h == "" {
			h = trunc(a.qs[i].Q, 40)
		}
		lines = append(lines, "↳ "+h+": "+strings.Join(parts, ", "))
	}
	m.info(strings.Join(lines, "\n"))
	m.closeAsk()
}

func (m *model) skipAsk(why string) {
	_ = m.c.Send(map[string]any{"t": "appres", "id": m.ask.id, "ok": true, "data": map[string]any{"skipped": true, "why": why}})
	m.info("_вопрос пропущен_")
	m.closeAsk()
}

// next — вопрос отвечен: к следующему неотвеченному или отправить всё.
func (m *model) next() {
	a := m.ask
	a.done[a.cur] = true
	for k := 1; k <= len(a.qs); k++ {
		j := (a.cur + k) % len(a.qs)
		if !a.done[j] {
			a.cur = j
			m.syncOther()
			return
		}
	}
	m.submitAsk()
}

// syncOther — на строке «Другое» поле ввода показывает свой ответ этого вопроса.
func (m *model) syncOther() {
	a := m.ask
	if a.onOther() {
		m.ta.SetValue(a.text[a.cur])
		m.ta.CursorEnd()
	} else {
		m.ta.Reset()
	}
}

func (m *model) askKey(msg tea.KeyMsg) tea.Cmd {
	a := m.ask
	q := a.qs[a.cur]
	k := msg.String()
	move := func(d int) {
		if a.onOther() {
			a.text[a.cur] = strings.TrimSpace(m.ta.Value())
		}
		a.idx[a.cur] = (a.idx[a.cur] + d + a.rows(a.cur)) % a.rows(a.cur)
		m.syncOther()
	}
	tab := func(d int) {
		if len(a.qs) < 2 {
			return
		}
		if a.onOther() {
			a.text[a.cur] = strings.TrimSpace(m.ta.Value())
		}
		a.cur = (a.cur + d + len(a.qs)) % len(a.qs)
		m.syncOther()
	}
	switch k {
	case "esc", "ctrl+c":
		m.skipAsk("закрыл вопрос, не ответив")
		return nil
	case "up", "ctrl+p", "shift+tab":
		move(-1)
		return nil
	case "down", "ctrl+n":
		move(1)
		return nil
	case "tab", "right":
		if k == "right" && a.onOther() {
			break
		}
		tab(1)
		return nil
	case "left":
		if a.onOther() {
			break
		}
		tab(-1)
		return nil
	case "pgup", "pgdown":
		if k == "pgup" {
			m.vp.HalfViewUp()
		} else {
			m.vp.HalfViewDown()
		}
		return nil
	case "enter":
		i := a.idx[a.cur]
		switch {
		case i == a.otherRow(a.cur):
			t := strings.TrimSpace(m.ta.Value())
			if t == "" {
				m.flash("напиши свой ответ")
				return nil
			}
			a.text[a.cur] = t
			if q.Multi {
				a.idx[a.cur] = a.doneRow(a.cur)
				m.ta.Reset()
				return nil
			}
			m.ta.Reset()
			m.next()
		case i == a.doneRow(a.cur):
			if len(a.chk[a.cur]) == 0 && a.text[a.cur] == "" {
				m.flash("отметь хоть что-то (пробел) или Esc")
				return nil
			}
			m.next()
		case q.Multi:
			a.chk[a.cur][i] = !a.chk[a.cur][i]
			if !a.chk[a.cur][i] {
				delete(a.chk[a.cur], i)
			}
		default:
			a.text[a.cur] = ""
			m.next()
		}
		return nil
	}
	if a.onOther() { // печатает свой ответ
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		return cmd
	}
	if k == " " && q.Multi && a.idx[a.cur] < len(q.Opts) {
		i := a.idx[a.cur]
		if a.chk[a.cur][i] {
			delete(a.chk[a.cur], i)
		} else {
			a.chk[a.cur][i] = true
		}
		return nil
	}
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		n := int(k[0] - '1')
		if n < len(q.Opts) {
			a.idx[a.cur] = n
			if q.Multi {
				if a.chk[a.cur][n] {
					delete(a.chk[a.cur], n)
				} else {
					a.chk[a.cur][n] = true
				}
			} else {
				a.text[a.cur] = ""
				m.next()
			}
		} else if n == len(q.Opts) && q.Other {
			a.idx[a.cur] = n
			m.syncOther()
		}
		return nil
	}
	if msg.Type == tea.KeyRunes && q.Other { // начал печатать — сразу в «Другое»
		a.idx[a.cur] = a.otherRow(a.cur)
		m.syncOther()
		var cmd tea.Cmd
		m.ta, cmd = m.ta.Update(msg)
		return cmd
	}
	return nil
}

func (m *model) askView() string {
	a := m.ask
	th := m.th
	q := a.qs[a.cur]
	w := m.w - 10
	var b []string
	title := th.Accent.Bold(true).Render("? Clawd спрашивает")
	if len(m.asks) > 0 {
		title += th.Faint.Render(fmt.Sprintf("   ещё %d в очереди", len(m.asks)))
	}
	b = append(b, title)
	if len(a.qs) > 1 {
		var tabs []string
		for i, x := range a.qs {
			h := x.Header
			if h == "" {
				h = fmt.Sprintf("Вопрос %d", i+1)
			}
			mark := "☐ "
			if a.done[i] {
				mark = "✔ "
			}
			s := mark + h
			if i == a.cur {
				tabs = append(tabs, lipgloss.NewStyle().Background(lipgloss.Color(th.P.Accent)).Foreground(lipgloss.Color(th.P.Panel)).Bold(true).Padding(0, 1).Render(s))
			} else if a.done[i] {
				tabs = append(tabs, th.Ok.Padding(0, 1).Render(s))
			} else {
				tabs = append(tabs, th.Muted.Padding(0, 1).Render(s))
			}
		}
		b = append(b, strings.Join(tabs, " "))
	}
	head, rest, _ := strings.Cut(q.Q, "\n") // первая строка — вопрос, дальше подробности (зачем, команда) — бледно
	b = append(b, "", th.Bold.Width(w).Render(head))
	for _, ln := range strings.Split(rest, "\n") {
		if strings.TrimSpace(ln) != "" {
			b = append(b, th.Faint.Width(w).Render(ln))
		}
	}
	if q.Multi {
		b = append(b, th.Faint.Render("можно несколько"))
	}
	b = append(b, "")
	row := func(i int, label, desc string, special bool) {
		sel := i == a.idx[a.cur]
		cur := "  "
		st := th.Text
		if sel {
			cur = th.Accent.Render("❯ ")
			st = th.Accent.Bold(true)
		}
		num := th.Faint.Render(fmt.Sprintf("%d. ", i+1))
		box := ""
		if q.Multi && !special {
			if a.chk[a.cur][i] {
				box = th.Ok.Render("[✓] ")
			} else {
				box = th.Muted.Render("[ ] ")
			}
		}
		if special {
			num = th.Faint.Render("   ")
		}
		b = append(b, cur+num+box+st.Render(label))
		if desc != "" {
			b = append(b, lipgloss.NewStyle().PaddingLeft(7).Width(w).Render(th.Muted.Render(desc)))
		}
	}
	for i, o := range q.Opts {
		row(i, o.Label, o.Desc, false)
	}
	if q.Other {
		i := a.otherRow(a.cur)
		lbl := "Другое — свой ответ"
		if a.onOther() {
			lbl = "Другое — пиши в поле ниже"
		} else if a.text[a.cur] != "" {
			lbl = "Другое: «" + trunc(a.text[a.cur], 50) + "»"
		}
		sel := i == a.idx[a.cur]
		cur := "  "
		st := th.Muted
		if sel {
			cur, st = th.Accent.Render("❯ "), th.Accent.Bold(true)
		}
		box := ""
		if q.Multi {
			if a.text[a.cur] != "" {
				box = th.Ok.Render("[✓] ")
			} else {
				box = th.Muted.Render("[ ] ")
			}
		}
		b = append(b, cur+th.Faint.Render(fmt.Sprintf("%d. ", i+1))+box+st.Render(lbl))
	}
	if q.Multi {
		i := a.doneRow(a.cur)
		st, cur := th.Ok, "  "
		if i == a.idx[a.cur] {
			st, cur = th.Ok.Bold(true), th.Accent.Render("❯ ")
		}
		b = append(b, "", cur+"   "+st.Render("Готово →"))
	}
	hint := "↑↓ выбрать · Enter ответить · 1–9 сразу"
	if q.Multi {
		hint = "↑↓ · пробел/Enter отметить · «Готово» — дальше"
	}
	if len(a.qs) > 1 {
		hint += " · Tab вопросы"
	}
	b = append(b, "", th.Faint.Render(hint+" · Esc пропустить"))
	maxH := max(8, m.h-8)
	if len(b) > maxH {
		b = append(b[:maxH-1], th.Faint.Render("  …"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(th.P.Accent)).
		Padding(0, 2).Width(m.w - 4).MarginLeft(1).Render(strings.Join(b, "\n"))
}
