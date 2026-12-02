package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// /theme — выбор темы стрелками с живым предпросмотром.

func init() {
	more := map[string]Palette{
		"catppuccin": {Name: "catppuccin", Accent: "#CBA6F7", Accent2: "#89DCEB", Mascot: "#D97757", Text: "#CDD6F4", Muted: "#9399B2",
			Faint: "#45475A", Border: "#313244", Ok: "#A6E3A1", Warn: "#F9E2AF", Err: "#F38BA8", User: "#89B4FA", Code: "#F5C2E7", Panel: "#1E1E2E"},
		"dracula": {Name: "dracula", Accent: "#BD93F9", Accent2: "#FF79C6", Mascot: "#D97757", Text: "#F8F8F2", Muted: "#8F93B0",
			Faint: "#44475A", Border: "#343746", Ok: "#50FA7B", Warn: "#F1FA8C", Err: "#FF5555", User: "#8BE9FD", Code: "#FF79C6", Panel: "#282A36"},
		"nord": {Name: "nord", Accent: "#88C0D0", Accent2: "#81A1C1", Mascot: "#D97757", Text: "#ECEFF4", Muted: "#8A93A6",
			Faint: "#4C566A", Border: "#3B4252", Ok: "#A3BE8C", Warn: "#EBCB8B", Err: "#BF616A", User: "#8FBCBB", Code: "#B48EAD", Panel: "#2E3440"},
		"ocean": {Name: "ocean", Accent: "#5EEAD4", Accent2: "#60A5FA", Mascot: "#D97757", Text: "#E2E8F0", Muted: "#8193AD",
			Faint: "#3B4A63", Border: "#243047", Ok: "#86EFAC", Warn: "#FDE68A", Err: "#FCA5A5", User: "#60A5FA", Code: "#A5B4FC", Panel: "#172033"},
		"matrix": {Name: "matrix", Accent: "#4AF626", Accent2: "#9DFF8A", Mascot: "#D97757", Text: "#C8FFC0", Muted: "#5FA85A",
			Faint: "#2F5A2C", Border: "#1E3A1C", Ok: "#4AF626", Warn: "#D7FF5F", Err: "#FF5F5F", User: "#9DFF8A", Code: "#7CFF6B", Panel: "#0D1A0C"},
		"sakura": {Name: "sakura", Accent: "#FF9EC7", Accent2: "#B9A5FF", Mascot: "#D97757", Text: "#F3E8EE", Muted: "#A88FA0",
			Faint: "#4E3B48", Border: "#33252F", Ok: "#9EE6C1", Warn: "#FFD59E", Err: "#FF6B8B", User: "#B9A5FF", Code: "#FFB8D9", Panel: "#241A21"},
	}
	for k, v := range more {
		palettes[k] = v
	}
	themeOrder = []string{"clawd", "tokyonight", "catppuccin", "dracula", "rose", "sakura", "nord", "ocean", "matrix", "mono"}
}

var themeDesc = map[string]string{
	"clawd":      "сирень и небесный — по умолчанию",
	"tokyonight": "ночной Токио, синий неон",
	"catppuccin": "мягкая пастель, мокко",
	"dracula":    "фиолетовый с розовым, контрастно",
	"rose":       "Rosé Pine — розовый, приглушённо",
	"sakura":     "сакура — розовый с лавандой",
	"nord":       "холодный север, спокойные тона",
	"ocean":      "бирюза и глубокий синий",
	"matrix":     "зелёный терминал хакера",
	"mono":       "без цвета, только серые",
}

type themePick struct {
	idx  int
	orig string
}

func (m *model) applyTheme(name string, save bool) {
	if save {
		c := loadConfig()
		c.Theme = name
		_ = saveConfig(c)
	}
	m.th, m.md = makeTheme(name), nil
	m.ta.FocusedStyle.Placeholder, m.ta.FocusedStyle.Text = m.th.Faint, m.th.Text
	m.ta.SelStyle = lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Accent)).Foreground(lipgloss.Color(m.th.P.Panel))
	m.ta.BlurredStyle = m.ta.FocusedStyle
	for i := range m.msgs {
		m.msgs[i].cache = ""
	}
	m.refresh()
}

func (m *model) openThemes() {
	cur := m.th.P.Name
	m.tpick = &themePick{orig: cur}
	for i, t := range themeOrder {
		if t == cur {
			m.tpick.idx = i
		}
	}
	m.pal, m.panelOn = nil, false
	m.layout()
}

func (m *model) themeKey(msg tea.KeyMsg) tea.Cmd {
	tp := m.tpick
	switch k := msg.String(); dirKey(k) {
	case "up", "left":
		tp.idx = (tp.idx + len(themeOrder) - 1) % len(themeOrder)
		m.applyTheme(themeOrder[tp.idx], false)
	case "down", "right", "tab":
		tp.idx = (tp.idx + 1) % len(themeOrder)
		m.applyTheme(themeOrder[tp.idx], false)
	case "enter", "space":
		m.applyTheme(themeOrder[tp.idx], true)
		m.flash("тема " + themeOrder[tp.idx] + " — сохранил")
		m.tpick = nil
	case "esc", "ctrl+c", "q":
		m.applyTheme(tp.orig, false)
		m.tpick = nil
	default:
		if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
			i := int(k[0]-'0') - 1
			if k == "0" {
				i = 9
			}
			if i < len(themeOrder) {
				tp.idx = i
				m.applyTheme(themeOrder[i], false)
			}
		}
	}
	m.layout()
	return nil
}

func swatch(hex string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("██")
}

func (m *model) themeView() string {
	tp := m.tpick
	var b []string
	b = append(b, m.th.Accent.Bold(true).Render("🎨 Тема")+m.th.Faint.Render("   ↑↓ — примерить (видно сразу) · Enter — оставить · Esc — вернуть «"+tp.orig+"»"))
	b = append(b, "")
	n := len(themeOrder)
	show := min(n, max(3, m.h/2-6))
	start := max(0, min(tp.idx-show/2, n-show))
	for i := start; i < start+show; i++ {
		name := themeOrder[i]
		p := palettes[name]
		sw := swatch(p.Accent) + swatch(p.Accent2) + swatch(p.Ok) + swatch(p.Warn) + swatch(p.Err)
		mark := "  "
		if name == tp.orig {
			mark = m.th.Ok.Render("✓ ")
		}
		num := fmt.Sprintf("%d", (i+1)%10)
		line := fmt.Sprintf("%s %-11s ", num, name)
		if i == tp.idx {
			b = append(b, m.th.Accent.Render("❯ ")+lipgloss.NewStyle().Foreground(lipgloss.Color(p.Accent)).Bold(true).Render(line)+sw+"  "+mark+m.th.Text.Render(themeDesc[name]))
		} else {
			b = append(b, "  "+m.th.Muted.Render(line)+sw+"  "+mark+m.th.Faint.Render(themeDesc[name]))
		}
	}
	// маленький образец, как выглядит
	b = append(b, "", m.th.Faint.Render("образец: ")+m.th.User.Render("Ты")+m.th.Faint.Render(" · ")+m.th.Accent.Render("Clawd")+"  "+
		m.th.Text.Render("обычный текст ")+lipgloss.NewStyle().Foreground(lipgloss.Color(m.th.P.Code)).Render("`код`")+" "+m.th.Link.Render("ссылка")+"  "+m.th.Ok.Render("✓ готово")+" "+m.th.Warn.Render("⚠ внимание")+" "+m.th.Err.Render("✗ ошибка"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Accent)).
		Padding(0, 2).Width(m.w - 4).MarginLeft(1).Render(strings.Join(b, "\n"))
}

// argSuggest — подсказки аргументов в палитре: /theme <имя>, /game <игра>.
func argSuggest(v string) []slash {
	var out []slash
	f := strings.SplitN(strings.TrimPrefix(v, "/"), " ", 2)
	if len(f) != 2 || strings.Contains(f[1], " ") {
		return nil
	}
	q := strings.ToLower(f[1])
	switch f[0] {
	case "theme":
		for _, t := range themeOrder {
			if strings.HasPrefix(t, q) {
				out = append(out, slash{"theme " + t, "", themeDesc[t]})
			}
		}
	case "model", "models":
		for _, o := range modelOpts {
			k := strings.TrimPrefix(o.id, "claude-")
			if strings.HasPrefix(k, q) || strings.HasPrefix(strings.ToLower(o.name), q) {
				out = append(out, slash{"model " + strings.SplitN(k, "-", 2)[0], "", o.name + " — " + o.desc})
			}
		}
		for _, e := range effortOpts[1:] {
			if strings.HasPrefix(e, q) {
				out = append(out, slash{"model " + e, "", "глубина: " + effortName[e]})
			}
		}
	case "game", "games":
		for _, g := range gameList {
			if strings.HasPrefix(g.id, q) || strings.HasPrefix(strings.ToLower(g.name), q) {
				out = append(out, slash{"game " + g.id, "", g.icon + " " + g.name + " — " + g.desc})
			}
		}
		if strings.HasPrefix("top", q) {
			out = append(out, slash{"game top", "", "🏆 топ игроков"})
		}
	}
	return out
}
