package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// /model — модель и глубина раздумий. Мозг принимает {"t":"prefs", model/engine/effort}.

type modelOpt struct{ id, name, desc string }

// Сверху вниз: самая сильная семья → слабее, внутри семьи новее выше. Fable — только Чаю и совладельцам.
var allModelOpts = []modelOpt{
	{"claude-fable-5-2", "Fable 5.2", "самая сильная, дорогая"},
	{"claude-fable-5-1", "Fable 5.1", "прошлая Fable"},
	{"claude-fable-5", "Fable 5", "первая Fable"},
	{"claude-opus-5-5", "Opus 5.5", "самый умный Opus — по умолчанию"},
	{"claude-opus-5", "Opus 5", ""},
	{"claude-opus-4-8", "Opus 4.8", ""},
	{"claude-opus-4-7", "Opus 4.7", ""},
	{"claude-opus-4-6", "Opus 4.6", ""},
	{"claude-sonnet-5-5", "Sonnet 5.5", "быстрее, почти так же умно"},
	{"claude-sonnet-5", "Sonnet 5", ""},
	{"claude-sonnet-4-6", "Sonnet 4.6", ""},
	{"claude-haiku-5-5", "Haiku 5.5", "очень быстрый, для простого"},
	{"claude-haiku-4-5", "Haiku 4.5", ""},
	{"codex", "Codex", "движок OpenAI вместо Claude"},
}

var modelOpts = allModelOpts

// syncModelOpts — Fable видят только владелец и совладельцы (me.owner).
func (m *model) syncModelOpts() {
	modelOpts = modelOpts[:0:0]
	for _, o := range allModelOpts {
		if strings.HasPrefix(o.id, "claude-fable") && !m.me.B("owner") {
			continue
		}
		modelOpts = append(modelOpts, o)
	}
}

func family(id string) string {
	if f := strings.Split(strings.TrimPrefix(id, "claude-"), "-"); len(f) > 0 {
		return f[0]
	}
	return id
}

var effortOpts = []string{"", "low", "medium", "high", "xhigh", "max"}
var effortName = map[string]string{"": "авто", "low": "низкая", "medium": "средняя", "high": "высокая", "xhigh": "очень высокая", "max": "максимум"}

type modelPick struct{ idx, eff int }

func (m *model) curModel() (string, string) {
	if m.usage == nil {
		return "", ""
	}
	if m.usage.S("engine") == "codex" {
		return "codex", ""
	}
	return m.usage.S("model"), m.usage.S("effort")
}

func modelIdx(id string) int {
	id = strings.TrimSuffix(strings.ToLower(id), "[1m]")
	for i, o := range modelOpts {
		if o.id == id {
			return i
		}
	}
	for i, o := range modelOpts { // «opus», «claude-opus-4-5-2025…» → первая (новейшая) из семьи
		if id != "" && (id == family(o.id) || strings.HasPrefix(id, o.id+"-")) {
			return i
		}
	}
	return -1
}

func (m *model) openModels(arg string) {
	m.syncModelOpts()
	cur, eff := m.curModel()
	if arg != "" {
		a := strings.ToLower(arg)
		for i, e := range effortOpts {
			if e != "" && (a == e || a == effortName[e]) {
				m.setModel("", e, i)
				return
			}
		}
		a = strings.ReplaceAll(a, " ", "-")
		for _, o := range modelOpts {
			if strings.HasPrefix(strings.ToLower(strings.ReplaceAll(o.name, " ", "-")), a) || strings.HasPrefix(o.id, a) || strings.HasPrefix(o.id, "claude-"+strings.ReplaceAll(a, ".", "-")) {
				m.setModel(o.id, "", -1)
				return
			}
		}
		m.flash("не знаю такую модель — /model без слов откроет выбор")
		return
	}
	mp := &modelPick{idx: max(0, modelIdx(cur))}
	for i, e := range effortOpts {
		if e == eff {
			mp.eff = i
		}
	}
	m.mpick = mp
	m.pal, m.panelOn = nil, false
	m.layout()
}

func (m *model) setModel(id, eff string, effIdx int) {
	d := map[string]any{"t": "prefs"}
	msg := ""
	if id != "" {
		if !m.me.B("owner") {
			m.flash("модель тебе выдаёт Чай — можно менять только глубину")
			return
		}
		if id == "codex" {
			d["engine"] = "codex"
		} else {
			d["engine"], d["model"] = "claude", id
		}
		msg = "модель " + modelOpts[max(0, modelIdx(id))].name
	}
	if effIdx >= 0 {
		d["effort"] = eff
		if msg != "" {
			msg += " · "
		}
		msg += "глубина " + effortName[eff]
	}
	_ = m.c.Send(d)
	_ = m.c.Send(map[string]any{"t": "usage"})
	m.flash(msg + " — со следующего сообщения")
}

func (m *model) modelKey(msg tea.KeyMsg) tea.Cmd {
	mp := m.mpick
	switch k := msg.String(); dirKey(k) {
	case "up":
		mp.idx = (mp.idx + len(modelOpts) - 1) % len(modelOpts)
	case "down", "tab":
		mp.idx = (mp.idx + 1) % len(modelOpts)
	case "left":
		mp.eff = max(0, mp.eff-1)
	case "right":
		mp.eff = min(len(effortOpts)-1, mp.eff+1)
	case "enter", "space":
		cur, eff := m.curModel()
		id := modelOpts[mp.idx].id
		if id == cur || modelIdx(cur) == mp.idx || !m.me.B("owner") {
			id = ""
		}
		ei := mp.eff
		if effortOpts[ei] == eff {
			ei = -1
		}
		if id == "" && ei < 0 {
			m.flash("ничего не поменялось")
		} else {
			m.setModel(id, effortOpts[mp.eff], ei)
		}
		m.mpick = nil
	case "esc", "ctrl+c", "q":
		m.mpick = nil
	default:
		if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(modelOpts) {
			mp.idx = int(k[0] - '1')
		}
	}
	m.layout()
	return nil
}

func (m *model) modelView() string {
	mp := m.mpick
	cur, _ := m.curModel()
	owner := m.me.B("owner")
	var b []string
	b = append(b, m.th.Accent.Bold(true).Render("🧠 Модель")+m.th.Faint.Render("   ↑↓ — модель · ←→ — глубина · Enter — выбрать · Esc — отмена"), "")
	for i, o := range modelOpts {
		if i > 0 && family(o.id) != family(modelOpts[i-1].id) {
			b = append(b, m.th.Faint.Render("  ·"))
		}
		mark := "  "
		if modelIdx(cur) == i {
			mark = m.th.Ok.Render("✓ ")
		}
		name := lipgloss.NewStyle().Width(12).Render(o.name)
		switch {
		case !owner && modelIdx(cur) != i:
			b = append(b, "  "+m.th.Faint.Render(name+"  "+o.desc))
		case i == mp.idx:
			b = append(b, m.th.Accent.Render("❯ ")+m.th.Text.Bold(true).Render(name)+mark+m.th.Text.Render(o.desc))
		default:
			b = append(b, "  "+m.th.Muted.Render(name)+mark+m.th.Faint.Render(o.desc))
		}
	}
	if !owner {
		b = append(b, m.th.Faint.Render("  модель выдаёт Чай — тут меняется только глубина"))
	}
	var effs []string
	for i, e := range effortOpts {
		n := effortName[e]
		if i == mp.eff {
			effs = append(effs, lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Accent)).Foreground(lipgloss.Color(m.th.P.Panel)).Bold(true).Padding(0, 1).Render(n))
		} else {
			effs = append(effs, m.th.Muted.Padding(0, 1).Render(n))
		}
	}
	gl := m.th.Faint.Render("глубина  ")
	if modelOpts[mp.idx].id == "codex" {
		gl = m.th.Faint.Render("глубина (для Claude)  ")
	}
	b = append(b, "", gl+strings.Join(effs, ""))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Accent)).
		Padding(0, 2).Width(m.w - 4).MarginLeft(1).Render(strings.Join(b, "\n"))
}
