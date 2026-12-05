package main

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// /skills — скиллы: свои и общие (вкл/выкл, удалить), каталог из интернета (skills.sh → GitHub) со скачиванием.
// Включённые скиллы — сразу /команды: «/имя текст» уходит Клоду как есть, он сам запускает скилл.
// Мозг: {"t":"conn"} → conn.skills; skill_set{name,on}; skill_del{name}; skill_find{q} → skill_found; skill_dl{src,id} → skill_saved.

type skillPick struct {
	tab      int // 0 — мои, 1 — каталог
	idx      int
	q        string // каталог: строка поиска
	typing   bool   // каталог: курсор в строке поиска
	found    []Ev
	mine     map[string]bool
	searched string
	loading  bool
	dl       string // качается src/id
	err      string
	delArm   string // второй Del подтверждает удаление
	filter   string // мои: фильтр по буквам
}

func (m *model) skillItems() []Ev {
	var out []Ev
	for _, x := range m.skills {
		e, ok := x.(map[string]any)
		if !ok {
			continue
		}
		ev := Ev(e)
		if f := m.spick; f != nil && f.filter != "" && !strings.Contains(strings.ToLower(ev.S("name")+" "+ev.S("desc")), strings.ToLower(f.filter)) {
			continue
		}
		out = append(out, ev)
	}
	// включённые сверху, потом свои, потом по имени
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.B("on") != b.B("on") {
			return a.B("on")
		}
		if a.B("own") != b.B("own") {
			return a.B("own")
		}
		return a.S("name") < b.S("name")
	})
	return out
}

// skillSlashes — включённые скиллы как команды палитры (встроенные команды важнее одноимённых скиллов).
func (m *model) skillSlashes() []slash {
	var out []slash
	for _, e := range m.skillItemsAll() {
		if !e.B("on") || builtin(e.S("name")) {
			continue
		}
		d := strings.TrimSpace(e.S("desc"))
		if d == "" {
			d = "скилл"
		}
		out = append(out, slash{e.S("name"), "<задача>", "⚡ " + trunc(d, 70)})
	}
	return out
}

func (m *model) skillItemsAll() []Ev {
	var out []Ev
	for _, x := range m.skills {
		if e, ok := x.(map[string]any); ok {
			out = append(out, Ev(e))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].S("name") < out[j].S("name") })
	return out
}

func builtin(name string) bool {
	for _, s := range slashes {
		if s.name == name {
			return true
		}
	}
	switch name {
	case "reset", "chats", "open", "cost", "context", "upgrade", "themes", "games", "models", "effort", "attach", "whoami", "quit", "q", "skill":
		return true
	}
	return false
}

func (m *model) skillByName(name string) Ev {
	for _, e := range m.skillItemsAll() {
		if e.S("name") == name {
			return e
		}
	}
	return nil
}

func (m *model) openSkills(arg string) {
	_ = m.c.Send(map[string]any{"t": "conn"})
	sp := &skillPick{}
	if arg != "" {
		sp.tab, sp.q = 1, arg
		m.spick = sp
		m.skillSearch()
	} else {
		m.spick = sp
	}
	m.pal, m.panelOn = nil, false
	m.layout()
}

func (m *model) skillSearch() {
	sp := m.spick
	sp.loading, sp.err, sp.idx, sp.typing = true, "", 0, false
	sp.searched = strings.TrimSpace(sp.q)
	_ = m.c.Send(map[string]any{"t": "skill_find", "q": sp.searched})
}

// onSkillEvent — ответы мозга про скиллы; true, если событие наше.
func (m *model) onSkillEvent(e Ev) bool {
	switch e.T() {
	case "conn":
		m.skills = e.L("skills")
		if m.spick != nil && m.spick.tab == 0 {
			m.spick.idx = min(m.spick.idx, max(0, len(m.skillItems())-1))
		}
	case "skill_found":
		if sp := m.spick; sp != nil && e.S("q") == sp.searched {
			sp.loading, sp.found, sp.err = false, nil, e.S("error")
			for _, x := range e.L("items") {
				if mm, ok := x.(map[string]any); ok {
					sp.found = append(sp.found, Ev(mm))
				}
			}
			sp.mine = map[string]bool{}
			for _, x := range e.L("mine") {
				sp.mine[fmt.Sprint(x)] = true
			}
			if len(sp.found) == 0 && sp.err == "" {
				sp.err = "ничего не нашлось — попробуй по-английски, другими словами"
			}
		}
	case "skill_saved":
		if sp := m.spick; sp != nil {
			sp.dl = ""
		}
		if !e.B("ok") {
			m.flash("скилл: " + e.S("error"))
		} else if e.B("dl") {
			msg := fmt.Sprintf("скачал скилл «%s» и включил — команда /%s", e.S("name"), e.S("name"))
			if n := int(e.F("skipped")); n > 0 {
				msg += fmt.Sprintf(" (пропустил %d файл(ов) — не текст или слишком большие)", n)
			}
			m.flash(msg)
		}
	case "lib", "skill":
		// экран «Библиотека» ClawdApp — clawd его не показывает
	default:
		return false
	}
	return true
}

func (m *model) skillKey(msg tea.KeyMsg) tea.Cmd {
	sp := m.spick
	k := msg.String()
	// ввод текста: строка поиска каталога или фильтр в «Мои»
	if (sp.tab == 1 && sp.typing) || (sp.tab == 0 && sp.filter != "" && msg.Type == tea.KeyRunes) {
		switch k {
		case "esc":
			if sp.tab == 1 {
				sp.typing = false
			} else {
				sp.filter = ""
			}
		case "enter":
			if sp.tab == 1 {
				m.skillSearch()
			}
		case "backspace":
			if r := []rune(sp.q); sp.tab == 1 && len(r) > 0 {
				sp.q = string(r[:len(r)-1])
			}
		case "down", "tab":
			if sp.tab == 1 {
				sp.typing = false
			}
		case "ctrl+c":
			m.spick = nil
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				if sp.tab == 1 {
					sp.q += string(msg.Runes)
					if msg.Type == tea.KeySpace {
						sp.q += " "
					}
				} else {
					sp.filter += string(msg.Runes)
					sp.idx = 0
				}
			}
		}
		m.layout()
		return nil
	}
	items := m.skillItems()
	n := len(items)
	if sp.tab == 1 {
		n = len(sp.found)
	}
	switch k {
	case "left", "right", "shift+tab", "tab":
		switch k {
		case "left":
			sp.tab = 0
		case "right":
			sp.tab = 1
		default:
			sp.tab = 1 - sp.tab
		}
		sp.idx, sp.delArm = 0, ""
		if sp.tab == 1 && sp.found == nil && !sp.loading {
			if sp.q == "" {
				m.skillSearch() // пустой поиск — официальные скиллы Anthropic
			}
			sp.typing = true
		}
	case "up", "ctrl+p":
		if sp.idx > 0 {
			sp.idx--
		} else if sp.tab == 1 {
			sp.typing = true
		}
		sp.delArm = ""
	case "down", "ctrl+n":
		if sp.idx < n-1 {
			sp.idx++
		}
		sp.delArm = ""
	case "pgup":
		sp.idx = max(0, sp.idx-8)
	case "pgdown":
		sp.idx = max(0, min(n-1, sp.idx+8))
	case "/":
		if sp.tab == 1 {
			sp.typing = true
		}
	case "backspace":
		if sp.tab == 0 && sp.filter != "" {
			r := []rune(sp.filter)
			sp.filter = string(r[:len(r)-1])
		}
	case "enter", " ", "space":
		if sp.tab == 0 && sp.idx < len(items) {
			it := items[sp.idx]
			_ = m.c.Send(map[string]any{"t": "skill_set", "name": it.S("name"), "on": !it.B("on")})
			if it.B("on") {
				m.flash("скилл " + it.S("name") + " выключен")
			} else {
				m.flash("скилл " + it.S("name") + " включён — команда /" + it.S("name"))
			}
			it["on"] = !it.B("on")
		}
		if sp.tab == 1 && sp.idx < len(sp.found) && sp.dl == "" {
			it := sp.found[sp.idx]
			key := it.S("src") + "/" + it.S("id")
			if sp.mine[key] {
				m.flash("этот скилл уже скачан — он во вкладке «Мои»")
				break
			}
			sp.dl = key
			sp.mine[key] = true
			_ = m.c.Send(map[string]any{"t": "skill_dl", "src": it.S("src"), "id": it.S("id")})
			m.flash("качаю " + it.S("name") + "…")
		}
	case "delete", "ctrl+d":
		if sp.tab == 0 && sp.idx < len(items) && items[sp.idx].B("own") {
			name := items[sp.idx].S("name")
			if sp.delArm != name {
				sp.delArm = name
				m.flash("ещё раз Del — удалить скилл " + name + " насовсем")
				break
			}
			_ = m.c.Send(map[string]any{"t": "skill_del", "name": name})
			m.flash("скилл " + name + " удалён")
			sp.delArm = ""
		}
	case "esc", "ctrl+c":
		if sp.tab == 0 && sp.filter != "" {
			sp.filter = ""
			break
		}
		m.spick = nil
	default:
		if sp.tab == 0 && msg.Type == tea.KeyRunes {
			sp.filter += string(msg.Runes)
			sp.idx = 0
		}
		if sp.tab == 1 && msg.Type == tea.KeyRunes {
			sp.typing = true
			sp.q += string(msg.Runes)
		}
	}
	m.layout()
	return nil
}

func (m *model) skillView() string {
	sp := m.spick
	tab := func(i int, s string) string {
		if sp.tab == i {
			return lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Accent)).Foreground(lipgloss.Color(m.th.P.Panel)).Bold(true).Padding(0, 1).Render(s)
		}
		return m.th.Muted.Padding(0, 1).Render(s)
	}
	on := 0
	for _, e := range m.skillItemsAll() {
		if e.B("on") {
			on++
		}
	}
	var b []string
	b = append(b, m.th.Accent.Bold(true).Render("⚡ Скиллы  ")+tab(0, fmt.Sprintf("Мои · %d вкл", on))+" "+tab(1, "Каталог"))
	w := m.w - 12
	show := max(3, m.h/2-7)
	if sp.tab == 0 {
		b = append(b, m.th.Faint.Render("↑↓ — выбрать · Enter/Space — вкл/выкл · Del — удалить свой · буквы — фильтр · → — каталог · Esc — закрыть"))
		if sp.filter != "" {
			b = append(b, m.th.Muted.Render("фильтр: ")+m.th.Text.Render(sp.filter)+m.th.Accent.Render("▏"))
		}
		b = append(b, "")
		items := m.skillItems()
		if len(items) == 0 {
			if m.skills == nil {
				b = append(b, m.th.Faint.Render("  загружаю…"))
			} else {
				b = append(b, m.th.Faint.Render("  пусто — открой «Каталог» (→) и скачай, или попроси Клода написать скилл"))
			}
		}
		start := max(0, min(sp.idx-show/2, len(items)-show))
		for i := start; i < min(len(items), start+show); i++ {
			e := items[i]
			box := m.th.Faint.Render("○ ")
			if e.B("on") {
				box = m.th.Ok.Render("● ")
			}
			tag := ""
			if e.B("own") {
				tag = m.th.Accent2.Render(" свой")
				if e.S("src") != "" {
					tag = m.th.Accent2.Render(" ⇣ " + e.S("src"))
				}
			}
			name := e.S("name")
			desc := trunc(strings.TrimSpace(e.S("desc")), max(10, w-lipgloss.Width(name)-lipgloss.Width(tag)-6))
			if i == sp.idx {
				line := m.th.Accent.Render("❯ ") + box + m.th.Text.Bold(true).Render(name) + tag + "  " + m.th.Text.Render(desc)
				if sp.delArm == name {
					line += m.th.Err.Render("  ← Del ещё раз = удалить")
				}
				b = append(b, line)
			} else {
				b = append(b, "  "+box+m.th.Muted.Render(name)+tag+"  "+m.th.Faint.Render(desc))
			}
		}
		b = append(b, "", m.th.Faint.Render("включённый скилл = команда: /имя задача · Клод видит его и сам, когда подходит"))
	} else {
		b = append(b, m.th.Faint.Render("пиши — поиск, Enter — искать · ↓ к списку · Enter — скачать · ← — мои · Esc — закрыть"))
		cur := ""
		if sp.typing {
			cur = m.th.Accent.Render("▏")
		}
		q := sp.q
		if q == "" && !sp.typing {
			q = m.th.Faint.Render("официальные скиллы Anthropic — или напиши, что нужно")
		}
		box := lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(lipgloss.Color(m.th.P.Accent))
		if !sp.typing {
			box = box.BorderForeground(lipgloss.Color(m.th.P.Border))
		}
		b = append(b, box.Render("🔎 "+m.th.Text.Render(q)+cur))
		switch {
		case sp.loading:
			b = append(b, m.th.Faint.Render("  ищу на skills.sh…"))
		case sp.err != "":
			b = append(b, m.th.Warn.Render("  "+sp.err))
		}
		start := max(0, min(sp.idx-show/2, len(sp.found)-show))
		for i := start; i < min(len(sp.found), start+show); i++ {
			e := sp.found[i]
			key := e.S("src") + "/" + e.S("id")
			mark := "  "
			switch {
			case sp.dl == key:
				mark = m.th.Warn.Render("⇣ ")
			case sp.mine[key]:
				mark = m.th.Ok.Render("✓ ")
			}
			meta := e.S("src")
			if n := int(e.F("installs")); n > 0 {
				meta += fmt.Sprintf(" · %s уст.", human(n))
			}
			name := e.S("name")
			desc := trunc(strings.TrimSpace(e.S("desc")), max(10, w-4))
			if i == sp.idx && !sp.typing {
				b = append(b, m.th.Accent.Render("❯ ")+mark+m.th.Text.Bold(true).Render(name)+"  "+m.th.Faint.Render(meta))
				b = append(b, "      "+m.th.Text.Render(desc))
			} else {
				b = append(b, "  "+mark+m.th.Muted.Render(name)+"  "+m.th.Faint.Render(meta))
			}
		}
		b = append(b, "", m.th.Faint.Render("качается только текст (инструкции), без скриптов — в твою папку, и сразу включается"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Accent)).
		Padding(0, 2).Width(m.w - 4).MarginLeft(1).Render(strings.Join(b, "\n"))
}

func human(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
