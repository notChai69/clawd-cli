package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const defaultServer = "wss://link.chai69.lol/link/buddy/ws"

type Config struct {
	Theme  string `json:"theme,omitempty"`
	Server string `json:"server,omitempty"`
}

func cfgFile() string { return filepath.Join(dataDir(), "config.json") }

func loadConfig() Config {
	var c Config
	if b, err := os.ReadFile(cfgFile()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveConfig(c Config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(cfgFile(), b, 0o600)
}

func serverURL() string {
	if s := os.Getenv("CLAWD_SERVER"); s != "" {
		return s
	}
	if s := loadConfig().Server; s != "" {
		return s
	}
	return defaultServer
}

// Palette — цвета темы. Glamour получает свой стиль из тех же цветов.
type Palette struct {
	Name, Accent, Accent2, Mascot, Text, Muted, Faint, Border, Ok, Warn, Err, User, Code, Panel string
}

var palettes = map[string]Palette{
	// По мотивам OpenCode: тёмный, спокойный, акцент — сирень (без оранжевого, кроме самого Клавди).
	"clawd": {Name: "clawd", Accent: "#B69CFF", Accent2: "#7DD3FC", Mascot: "#D97757", Text: "#E6E6EB", Muted: "#8B8B99",
		Faint: "#4A4A55", Border: "#2E2E38", Ok: "#7EE0A1", Warn: "#F2D27A", Err: "#FF7A90", User: "#7DD3FC", Code: "#C9B8FF", Panel: "#1C1A2A"},
	"tokyonight": {Name: "tokyonight", Accent: "#7AA2F7", Accent2: "#BB9AF7", Mascot: "#D97757", Text: "#C0CAF5", Muted: "#737AA2",
		Faint: "#3B4261", Border: "#292E42", Ok: "#9ECE6A", Warn: "#E0AF68", Err: "#F7768E", User: "#7DCFFF", Code: "#BB9AF7", Panel: "#1F2335"},
	"rose": {Name: "rose", Accent: "#F5A3D0", Accent2: "#C4A7E7", Mascot: "#D97757", Text: "#E0DEF4", Muted: "#908CAA",
		Faint: "#403D52", Border: "#26233A", Ok: "#9CCFD8", Warn: "#F6C177", Err: "#EB6F92", User: "#9CCFD8", Code: "#F5A3D0", Panel: "#232136"},
	"mono": {Name: "mono", Accent: "#FFFFFF", Accent2: "#BBBBBB", Mascot: "#D97757", Text: "#E5E5E5", Muted: "#8A8A8A",
		Faint: "#444444", Border: "#2A2A2A", Ok: "#BFE3BF", Warn: "#E3DDB0", Err: "#E3B0B0", User: "#8FD3FF", Code: "#DDDDDD", Panel: "#262626"},
}

var themeOrder = []string{"clawd", "tokyonight", "rose", "mono"}

type Theme struct {
	P                                                          Palette
	Accent, Accent2, Mascot, Text, Muted, Faint, Ok, Warn, Err Style
	Bold, Link, User                                           Style
}

type Style = lipgloss.Style

func makeTheme(name string) Theme {
	p, ok := palettes[name]
	if !ok {
		p = palettes["clawd"]
	}
	c := func(h string) Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(h)) }
	return Theme{P: p,
		Accent: c(p.Accent), Accent2: c(p.Accent2), Mascot: c(p.Mascot), Text: c(p.Text), Muted: c(p.Muted), Faint: c(p.Faint),
		Ok: c(p.Ok), Warn: c(p.Warn), Err: c(p.Err), User: c(p.User),
		Bold: c(p.Text).Bold(true), Link: c(p.Accent2).Underline(true),
	}
}

func theme() Theme { return makeTheme(loadConfig().Theme) }

// Клавди и надпись CLAWD блоками.
var mascot = []string{
	" ▐▛███▜▌ ",
	"▝▜█████▛▘",
	"  ▘▘ ▝▝  ",
}

var wordmark = []string{
	"▄▀▀▀▀ █     ▄▀▀▀▄ █   █ █▀▀▀▄",
	"█     █     █▄▄▄█ █ █ █ █   █",
	"▀▄▄▄▄ █▄▄▄▄ █   █ ▀▄▀▄▀ █▄▄▄▀",
}

// gradient — надпись переливом от a к b по столбцам.
func gradient(s, a, b string, bold bool) string {
	r := []rune(s)
	pa, pb := hexRGB(a), hexRGB(b)
	var out strings.Builder
	for i, ch := range r {
		if ch == ' ' {
			out.WriteRune(ch)
			continue
		}
		t := float64(i) / float64(max(1, len(r)-1))
		c := fmt.Sprintf("#%02X%02X%02X", lerp(pa[0], pb[0], t), lerp(pa[1], pb[1], t), lerp(pa[2], pb[2], t))
		out.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Bold(bold).Render(string(ch)))
	}
	return out.String()
}

func lerp(a, b int, t float64) int { return a + int(float64(b-a)*t) }

func hexRGB(h string) [3]int {
	var r, g, b int
	fmt.Sscanf(strings.TrimPrefix(h, "#"), "%02x%02x%02x", &r, &g, &b)
	return [3]int{r, g, b}
}

func renderLogo(th Theme) string {
	var b strings.Builder
	for i := range mascot {
		b.WriteString("  " + th.Mascot.Render(mascot[i]) + "  " + gradient(wordmark[i], th.P.Accent, th.P.Accent2, true))
		if i == 2 {
			b.WriteString("   " + th.Muted.Render("терминал для нашей экосистемы · v"+version))
		}
		if i < len(mascot)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}
