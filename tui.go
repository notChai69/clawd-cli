package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"clawd/textarea"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type evMsg Ev

type pasteFlushMsg struct{}

// updMsg — нашлась новая версия (проверка при запуске) или обновление поставилось.
type updMsg struct {
	m    *manifest
	done bool
	err  error
}

func checkUpd() tea.Msg {
	if os.Getenv("CLAWD_NO_UPDATE_CHECK") != "" {
		return nil
	}
	m, err := latest(8 * time.Second)
	if err != nil || !newer(m.Version, version) {
		return nil
	}
	return updMsg{m: m}
}

type tickMsg time.Time

type Msg struct {
	Who   string // me | clawd | info | error
	Text  string
	Steps []string
	Plan  []any
	Meta  map[string]any
	Via   string
	Files []string
	TS    time.Time
	Parts []Part // лента хода: слова и действия по порядку

	cacheW int
	cache  string
}

type Part struct {
	Step bool
	S    string
}

func (x *Msg) addText(t string) {
	if n := len(x.Parts); n > 0 && !x.Parts[n-1].Step {
		x.Parts[n-1].S += t
	} else {
		x.Parts = append(x.Parts, Part{S: t})
	}
}

func (x *Msg) addStep(s string) {
	if n := len(x.Parts); n > 0 && !x.Parts[n-1].Step && strings.TrimSpace(x.Parts[n-1].S) == "" {
		x.Parts = x.Parts[:n-1]
	}
	x.Parts = append(x.Parts, Part{Step: true, S: s})
}

// newSeg — новое сообщение модели в том же ходе: следующий текст отдельным куском.
func (x *Msg) newSeg() {
	if n := len(x.Parts); n > 0 && !x.Parts[n-1].Step && strings.TrimSpace(x.Parts[n-1].S) != "" {
		x.Parts = append(x.Parts, Part{})
	}
}

func partsFrom(l []any) []Part {
	var out []Part
	for _, it := range l {
		if h, ok := it.(map[string]any); ok {
			out = append(out, Part{Step: h["k"] == "step", S: fmt.Sprint(h["s"])})
		}
	}
	return out
}

type slash struct{ name, args, desc string }

var slashes = []slash{
	{"new", "", "новый чат"},
	{"resume", "", "открыть другой чат"},
	{"rename", "<название>", "переименовать текущий чат"},
	{"stop", "", "остановить ответ (Esc)"},
	{"compact", "", "сжать чат, освободить контекст"},
	{"usage", "", "контекст и расход чата"},
	{"limits", "", "лимиты и аккаунты текущего движка"},
	{"account", "ИМЯ", "сменить аккаунт текущего движка"},
	{"update", "", "обновить clawd"},
	{"model", "[модель]", "модель и глубина раздумий"},
	{"skills", "[поиск]", "скиллы: вкл/выкл, скачать из каталога"},
	{"theme", "[имя]", "тема — выбор стрелками с предпросмотром"},
	{"game", "[игра]", "мини-игры и топ игроков — пока Клод работает"},
	{"copy", "", "скопировать последний ответ"},
	{"file", "<путь>", "приложить файл к следующему сообщению"},
	{"status", "", "аккаунт и права"},
	{"clear", "", "очистить экран"},
	{"help", "", "клавиши и команды"},
	{"exit", "", "выйти"},
}

type model struct {
	lastKey    time.Time // вставка в Windows-консоли приходит пачкой обычных нажатий — ловим по скорости
	pasteFlush bool
	c          *Conn
	o          opts
	th         Theme
	md         *glamour.TermRenderer
	mdW        int
	vp         viewport.Model
	ta         textarea.Model
	w, h       int

	msgs       []Msg
	live       *Msg
	busy       bool
	up         bool
	me         Ev
	usage      Ev
	panelOn    bool
	pickQ      string   // поиск в выборе чатов
	queue      []string // написано, пока он отвечал: уйдёт после done; повторный Enter — прервать и отправить
	stopAt     time.Time
	contText   string // упёрлись в лимит: «продолжу, когда лимит сбросится» (сервер продолжит сам)
	contWait   bool   // ждём сброса (Esc — отменить)
	flush      bool   // после done сразу отправить очередь
	frozen     string // текст ответа, уже показанный до нашей реплики посреди хода
	stopping   bool   // нажали Esc: хвост старого ответа не показываем до done
	panelTitle string
	panelSec   [][2]string // заголовок, текст
	limits     Ev
	chats      Ev
	echo       string // своё сообщение, ждём его эхо от мозга
	files      []string

	frame    int
	started  time.Time
	ctrlC    time.Time
	booted   bool
	fresh    bool
	newVer   *manifest // вышла новая версия — показываем в шапке
	contPick bool      // -c: открыть последний чат терминала, когда придёт список
	skipH    int       // сколько ответов history пропустить (после своего reset)
	follow   bool      // держать прокрутку внизу

	sel    selState    // выделение мышью
	inDrag bool        // тянем выделение внутри поля ввода
	screen string      // последний кадр (для копирования выделенного)
	inY    int         // строка экрана, где начинается текст поля ввода (для кликов)
	ask    *askState   // вопрос Клода на экране
	asks   []*askState // следующие вопросы
	game   *gameUI     // /game поверх чата
	recon  bool        // только что переподключились
	downAt time.Time   // когда пропала связь
	reconN int         // сколько раз подряд переподключались (одна строка вместо спама)
	tpick  *themePick  // /theme — выбор темы
	mpick  *modelPick  // /model
	spick  *skillPick  // /skills
	skills []any       // скиллы из conn: включённые = /команды

	pal     []slash // подсказки команд
	palIdx  int
	picker  bool
	pickIdx int

	hist    []string
	histIdx int
	draft   string // что было в поле до листания истории
	undo    []undoSnap
	redo    []undoSnap
	undoT   time.Time
	selAt   time.Time // когда последний раз выделяли мышью (Ctrl+C сразу после — копировать)
	toast   string
	toastAt time.Time
}

func newModel(c *Conn, o opts) *model {
	th := theme()
	ta := textarea.New()
	ta.Placeholder = "/ — команды, или просто спроси Clawd…"
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.MaxHeight = 12
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = th.Faint
	ta.FocusedStyle.Text = th.Text
	ta.SelStyle = lipgloss.NewStyle().Background(lipgloss.Color(th.P.Accent)).Foreground(lipgloss.Color(th.P.Panel))
	ta.BlurredStyle = ta.FocusedStyle
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j", "shift+enter")
	ta.Focus()
	vp := viewport.New(80, 20)
	vp.MouseWheelDelta = 3
	return &model{c: c, o: o, th: th, ta: ta, vp: vp, up: true, follow: true, files: append([]string{}, o.files...), histIdx: -1, hist: loadHist()}
}

func tick() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd { return tea.Batch(textarea.Blink, tick(), checkUpd) }

// --- markdown ---

func sp(s string) *string { return &s }
func up(u uint) *uint     { return &u }

func (m *model) renderer(w int) *glamour.TermRenderer {
	if m.md != nil && m.mdW == w {
		return m.md
	}
	cfg := styles.DarkStyleConfig
	p := m.th.P
	cfg.Document.Margin = up(0)
	cfg.Document.BlockPrefix = ""
	cfg.Document.BlockSuffix = ""
	cfg.Document.Color = sp(p.Text)
	cfg.Heading.Color = sp(p.Accent)
	cfg.H1.Color = sp(p.Accent)
	cfg.H1.BackgroundColor = nil
	cfg.H1.Prefix = "# "
	cfg.H1.Suffix = ""
	cfg.Link.Color = sp(p.Accent2)
	cfg.LinkText.Color = sp(p.Accent2)
	cfg.Code.Color = sp(p.Code)
	cfg.Code.BackgroundColor = sp(p.Border)
	cfg.Strong.Color = sp(p.Text)
	noItalic := false
	cfg.Emph.Italic = &noItalic // курсив в терминале выглядит плохо — вместо него приглушённый цвет
	cfg.Emph.Color = sp(p.Muted)
	cfg.BlockQuote.Color = sp(p.Muted)
	cfg.Item.BlockPrefix = "• "
	cfg.CodeBlock.Margin = up(0)
	cfg.CodeBlock.Theme = "dracula"
	cfg.CodeBlock.Chroma = nil
	r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(w), glamour.WithEmoji())
	if err != nil {
		r, _ = glamour.NewTermRenderer(glamour.WithStandardStyle("dark"), glamour.WithWordWrap(w))
	}
	m.md, m.mdW = r, w
	return r
}

func (m *model) markdown(s string, w int) string {
	out, err := m.renderer(w).Render(s)
	if err != nil {
		return s
	}
	lines := strings.Split(out, "\n")
	for len(lines) > 0 && strings.TrimSpace(stripANSI(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(stripANSI(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

var trailRe = regexp.MustCompile(`(?:[ \t]|\x1b\[[0-9;]*m)+$`)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// --- layout ---

func (m *model) inputHeight() int {
	return min(m.ta.VisualLines(), max(3, min(12, m.h/3))) // дальше поле листается внутри
}

func (m *model) layout() {
	m.ta.SetWidth(max(10, m.w-6))
	m.ta.SetHeight(m.inputHeight())
	m.ta.Fit()
	extra := 0
	if len(m.files) > 0 {
		extra = 1
	}
	inputH := m.inputHeight() + 2 + extra
	vh := m.h - inputH - 1 - 1 - 4 // ввод + статус + отступ + шапка
	if m.ask != nil {
		vh -= lipgloss.Height(m.askView())
	} else if m.tpick != nil {
		vh -= lipgloss.Height(m.themeView())
	} else if m.mpick != nil {
		vh -= lipgloss.Height(m.modelView())
	} else if m.spick != nil {
		vh -= lipgloss.Height(m.skillView())
	} else if len(m.pal) > 0 {
		vh -= m.overlayHeight()
	} else if m.panelOn {
		vh -= lipgloss.Height(m.panelView())
	}
	if len(m.queue) > 0 {
		vh -= lipgloss.Height(m.queueView())
	}
	if m.contText != "" {
		vh -= lipgloss.Height(m.contView())
	}
	if vh < 3 {
		vh = 3
	}
	m.vp.Width, m.vp.Height = m.w, vh
	if m.game != nil {
		side, pw, ph := m.gameDock(vh)
		if side != m.game.side || pw != m.game.pw {
			defer m.refresh() // ширина чата поменялась — перерисовать сообщения
		}
		m.game.side, m.game.pw, m.game.ph = side, pw, ph
		if side {
			m.vp.Width = m.chatW()
		} else {
			m.vp.Height = max(3, vh-ph)
		}
	}
}

// fullVH — высота чата без окошка игры.
func (m *model) fullVH() int {
	g := m.game
	m.game = nil
	defer func() { m.game = g }()
	vw, vh := m.vp.Width, m.vp.Height
	m.layout()
	h := m.vp.Height
	m.vp.Width, m.vp.Height = vw, vh
	return h
}

func (m *model) overlayHeight() int {
	if m.picker {
		return min(len(m.chatItems()), 10) + 3
	}
	return min(len(m.pal), 8) + 2
}

// --- рендер сообщений ---

func (m *model) bodyW() int { return max(20, m.w-6) }

func (m *model) block(color, head, body string) string {
	bar := lipgloss.NewStyle().Border(lipgloss.ThickBorder(), false, false, false, true).
		BorderForeground(lipgloss.Color(color)).PaddingLeft(2).Width(m.w - 2)
	s := head
	if body != "" {
		s += "\n" + body
	}
	return lipgloss.NewStyle().PaddingLeft(1).Render(bar.Render(s))
}

func (m *model) stepsView(steps []string, live bool) string {
	if len(steps) == 0 {
		return ""
	}
	show := steps
	hidden := 0
	if len(show) > 6 {
		hidden = len(show) - 6
		show = show[len(show)-6:]
	}
	var b []string
	if hidden > 0 {
		b = append(b, m.th.Faint.Render(fmt.Sprintf("  … ещё %d шаг(ов)", hidden)))
	}
	for i, s := range show {
		icon, st := m.th.Ok.Render("✓"), m.th.Muted
		if live && i == len(show)-1 {
			icon, st = m.th.Accent.Render(spinFrames[m.frame%len(spinFrames)]), m.th.Text
		}
		b = append(b, "  "+icon+" "+st.Render(trunc(s, m.bodyW()-6)))
	}
	return strings.Join(b, "\n")
}

func (m *model) planView(plan []any) string {
	if len(plan) == 0 {
		return ""
	}
	var b []string
	for _, it := range plan {
		p := Ev(it.(map[string]any))
		switch p.S("status") {
		case "completed":
			b = append(b, "  "+m.th.Ok.Render("☑ ")+m.th.Faint.Strikethrough(true).Render(p.S("text")))
		case "in_progress":
			b = append(b, "  "+m.th.Accent.Render("◐ ")+m.th.Text.Bold(true).Render(p.S("text")))
		default:
			b = append(b, "  "+m.th.Muted.Render("☐ ")+m.th.Muted.Render(p.S("text")))
		}
	}
	return strings.Join(b, "\n")
}

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

// timeline — слова и шаги вперемешку, как в Claude Code.
func (m *model) timeline(x *Msg, live bool) string {
	var out []string
	var steps []string
	flush := func(last bool) {
		if len(steps) > 0 {
			out = append(out, m.stepsView(steps, live && last))
			steps = nil
		}
	}
	for i, p := range x.Parts {
		last := i == len(x.Parts)-1
		if p.Step {
			steps = append(steps, p.S)
			if last {
				flush(true)
			}
			continue
		}
		flush(false)
		if strings.TrimSpace(p.S) == "" {
			continue
		}
		md := m.markdown(p.S, m.bodyW())
		if live && last {
			md = trailRe.ReplaceAllString(md, "\x1b[0m") + " " + m.th.Accent.Render("▌")
		}
		out = append(out, md)
	}
	return join(out...)
}

// userBlock — свои сообщения: подложка и свой цвет полосы, чтобы не путать с ответами в любой теме.
func (m *model) userBlock(head, body string) string {
	bg := lipgloss.Color(m.th.P.Panel)
	inner := lipgloss.NewStyle().Background(bg).Padding(0, 2).Width(m.w - 3)
	lines := strings.Split(head+"\n"+body, "\n")
	for i, l := range lines { // фон под цветным текстом: каждую строку отдельно
		lines[i] = strings.ReplaceAll(l, "\x1b[0m", "\x1b[0m"+bgSeq(m.th.P.Panel))
	}
	bar := lipgloss.NewStyle().Border(lipgloss.ThickBorder(), false, false, false, true).BorderForeground(lipgloss.Color(m.th.P.User))
	return lipgloss.NewStyle().PaddingLeft(1).Render(bar.Render(inner.Render(strings.Join(lines, "\n"))))
}

// bgSeq — escape фона в том же цветовом профиле, что выберет lipgloss.
func bgSeq(h string) string {
	r := lipgloss.NewStyle().Background(lipgloss.Color(h)).Render("x")
	if i := strings.Index(r, "x"); i > 0 {
		return r[:i]
	}
	return ""
}

func (m *model) renderMsg(x *Msg) string {
	if x.cacheW == m.w && x.cache != "" {
		return x.cache
	}
	var s string
	switch x.Who {
	case "me":
		head := m.th.User.Bold(true).Render("Ты")
		if x.Via != "" && x.Via != "cli" && x.Via != "text" {
			head += m.th.Faint.Render(" · " + map[string]string{"voice": "голосом", "web": "из браузера", "func": "нода"}[x.Via])
		}
		if !x.TS.IsZero() {
			head += m.th.Faint.Render("  " + x.TS.In(msk).Format("15:04"))
		}
		body := m.th.Text.Width(m.bodyW() - 2).Render(x.Text)
		for _, f := range x.Files {
			body += "\n" + m.th.Accent2.Render("📎 "+f)
		}
		s = m.userBlock(head, body)
	case "clawd":
		head := m.th.Accent.Bold(true).Render("Clawd")
		if x.Meta != nil {
			if sec, ok := x.Meta["sec"].(float64); ok {
				head += m.th.Faint.Render(fmt.Sprintf("  %.1f с", sec))
			}
			if out, ok := x.Meta["out"].(float64); ok && out > 0 {
				head += m.th.Faint.Render(" · " + fmtTokens(out) + " ток.")
			}
		}
		if len(x.Parts) > 0 {
			s = m.block(m.th.P.Accent, head, join(m.planView(x.Plan), m.timeline(x, false)))
		} else {
			s = m.block(m.th.P.Accent, head, join(m.stepsView(x.Steps, false), m.planView(x.Plan), m.markdown(x.Text, m.bodyW())))
		}
	case "error":
		s = m.block(m.th.P.Err, m.th.Err.Bold(true).Render("Ошибка"), m.th.Text.Width(m.bodyW()).Render(x.Text))
	default:
		s = lipgloss.NewStyle().PaddingLeft(3).Width(m.w).Render(m.th.Muted.Render(x.Text))
	}
	x.cache, x.cacheW = s, m.w
	return s
}

var spinFrames = []string{"✶", "✸", "✹", "✺", "✹", "✷"}

var thinkWords = []string{"Думаю", "Соображаю", "Колдую", "Шуршу", "Прикидываю", "Ковыряюсь", "Клешнями щёлкаю"}

// shimmer — по слову бежит блик (как в Claude Code).
func (m *model) shimmer(s string) string {
	r := []rune(s)
	pos := float64(m.frame%(len(r)+10)) - 5
	var b strings.Builder
	for i, ch := range r {
		d := math.Abs(float64(i) - pos)
		switch {
		case d < 1.5:
			b.WriteString(m.th.Text.Bold(true).Render(string(ch)))
		case d < 3:
			b.WriteString(m.th.Accent.Render(string(ch)))
		default:
			b.WriteString(m.th.Muted.Render(string(ch)))
		}
	}
	return b.String()
}

func (m *model) liveView() string {
	x := m.live
	el := time.Since(m.started).Seconds()
	word := thinkWords[int(m.started.Unix())%len(thinkWords)]
	head := m.th.Accent.Render(spinFrames[m.frame%len(spinFrames)]) + " " + m.shimmer(word+"…") +
		m.th.Faint.Render(fmt.Sprintf("  %.0f с · esc — стоп · можно писать", el))
	body := ""
	if x != nil {
		body = join(m.planView(x.Plan), m.timeline(x, true))
	}
	return m.block(m.th.P.Accent, head, body)
}

// header — шапка, закреплена сверху.
func (m *model) header() string {
	var ls [3]string
	for i := range ls {
		ls[i] = "  " + m.th.Mascot.Render(mascot[i]) + "   " + gradient(wordmark[i], m.th.P.Accent, m.th.P.Accent2, true)
	}
	r1 := m.th.Bold.Render(trunc(m.chatTitle(), max(10, m.w-50)))
	var r2 []string
	if m.usage != nil && m.usage.S("model") != "" {
		r2 = append(r2, strings.TrimPrefix(m.usage.S("model"), "claude-"))
	}
	if m.me != nil {
		if m.me.B("owner") {
			r2 = append(r2, "владелец")
		} else if hasFull(m.me) {
			r2 = append(r2, "полный доступ")
		}
	}
	r2 = append(r2, "v"+version)
	rr2 := m.th.Muted.Render(strings.Join(r2, " · "))
	if m.newVer != nil {
		rr2 = m.th.Warn.Render("↑ "+m.newVer.Version+" /update") + m.th.Muted.Render(" · ") + rr2
	}
	pad := func(l, r string) string {
		if av := m.w - lipgloss.Width(l) - 3; lipgloss.Width(r) > av {
			r = ansi.Truncate(r, max(0, av), "")
		}
		return l + strings.Repeat(" ", max(1, m.w-lipgloss.Width(l)-lipgloss.Width(r)-2)) + r
	}
	sep := m.th.Faint.Render(" " + strings.Repeat("─", max(1, m.w-2)))
	r3 := m.th.Faint.Render("нет связи…")
	if m.up {
		r3 = m.th.Faint.Render("/ — команды · esc — стоп")
	}
	return pad(ls[0], r1) + "\n" + pad(ls[1], rr2) + "\n" + pad(ls[2], r3) + "\n" + sep
}

func hasFull(me Ev) bool {
	for _, p := range me.L("perms") {
		if p == "full" {
			return true
		}
	}
	return false
}

func (m *model) welcome() string {
	var b []string
	b = append(b, "")
	name := ""
	if m.me != nil {
		if m.me.B("owner") {
			name = "Чай"
		}
	}
	hi := "Привет!"
	if name != "" {
		hi = "Привет, " + name + "!"
	}
	b = append(b, "  "+m.th.Bold.Render(hi)+m.th.Muted.Render(" Свой Клод на это окно — с компом, домом и всем остальным, ClawdApp не нужен."))
	b = append(b, "")
	tips := [][2]string{{"/resume", "открыть прошлый чат"}, {"/file путь", "приложить файл"}, {"alt+enter", "новая строка"}, {"esc", "остановить ответ"}}
	for _, t := range tips {
		b = append(b, "  "+m.th.Accent.Render(fmt.Sprintf("%-12s", t[0]))+m.th.Muted.Render(t[1]))
	}
	return strings.Join(b, "\n")
}

func (m *model) refresh() {
	if cw := m.chatW(); cw != m.w { // игра справа — сообщения уже
		w := m.w
		m.w = cw
		defer func() { m.w = w }()
	}
	var parts []string
	if len(m.msgs) == 0 && m.live == nil && !m.busy {
		parts = append(parts, m.welcome())
	}
	for i := range m.msgs {
		parts = append(parts, m.renderMsg(&m.msgs[i]))
	}
	if m.busy || m.live != nil {
		parts = append(parts, m.liveView())
	}
	m.vp.SetContent(strings.Join(parts, "\n\n") + "\n")
	if m.follow {
		m.vp.GotoBottom()
	}
}

// --- статус ---

func (m *model) chatItems() []any {
	if m.chats == nil {
		return nil
	}
	return m.chats.L("items")
}

func (m *model) chatTitle() string {
	if m.chats == nil {
		return "Новый чат"
	}
	cur := m.chats.S("cur")
	for _, it := range m.chatItems() {
		c := Ev(it.(map[string]any))
		if c.S("id") == cur && c.S("title") != "" {
			return c.S("title")
		}
	}
	return "Новый чат"
}

func (m *model) statusBar() string {
	pill := lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Accent)).Foreground(lipgloss.Color("#111111")).Bold(true).Padding(0, 1).Render("CLAWD")
	left := pill + " " + m.th.Text.Render(trunc(m.chatTitle(), max(10, m.w/3)))
	if skipPerms && !m.me.B("owner") {
		left += " " + m.th.Warn.Render("⚡ без вопросов")
	}
	var right []string
	if m.usage != nil {
		model := m.usage.S("model")
		model = strings.TrimPrefix(model, "claude-")
		if model != "" {
			right = append(right, m.th.Muted.Render(model))
		}
		if w := m.usage.F("window"); w > 0 {
			pct := m.usage.F("ctx") / w * 100
			right = append(right, bar(m.th, pct, 8)+m.th.Muted.Render(fmt.Sprintf(" %.0f%%", pct)))
		}
	}
	if m.up {
		right = append(right, m.th.Ok.Render("●"))
	} else {
		right = append(right, m.th.Err.Render("● нет связи"))
	}
	r := strings.Join(right, m.th.Faint.Render("  │  "))
	if m.toast != "" && time.Since(m.toastAt) < 3*time.Second {
		r = m.th.Warn.Render(m.toast) + "   " + r
	}
	gap := m.w - lipgloss.Width(left) - lipgloss.Width(r) - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + r
}

func (m *model) paletteView() string {
	var b []string
	start := 0
	if m.palIdx >= 8 {
		start = m.palIdx - 7
	}
	for i := start; i < len(m.pal) && i < start+8; i++ {
		s := m.pal[i]
		name := "/" + s.name
		if s.args != "" {
			name += " " + s.args
		}
		line := fmt.Sprintf(" %-22s %s", name, s.desc)
		if i == m.palIdx {
			b = append(b, lipgloss.NewStyle().Background(lipgloss.Color(m.th.P.Border)).Foreground(lipgloss.Color(m.th.P.Accent)).Width(m.w-6).Render(line))
		} else {
			b = append(b, m.th.Text.Render(fmt.Sprintf(" %-22s ", name))+m.th.Muted.Render(s.desc))
		}
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Border)).Width(m.w - 4).MarginLeft(1).Render(strings.Join(b, "\n"))
}

func (m *model) pickItems() []any {
	q := strings.ToLower(strings.TrimSpace(m.pickQ))
	var out []any
	for _, it := range m.chatItems() {
		t := Ev(it.(map[string]any)).S("title")
		if t != "" && (q == "" || strings.Contains(strings.ToLower(t), q)) {
			out = append(out, it)
		}
	}
	return out
}

// pickerView — выбор чата на весь экран (clawd -r, /resume), с поиском.
func (m *model) pickerView() string {
	items, all := m.pickItems(), 0
	for _, it := range m.chatItems() {
		if Ev(it.(map[string]any)).S("title") != "" {
			all++
		}
	}
	if m.pickIdx >= len(items) {
		m.pickIdx = max(0, len(items)-1)
	}
	var b []string
	b = append(b, "", "  "+m.th.Mascot.Render("▐▛███▜▌")+"  "+m.th.Accent.Bold(true).Render("Продолжить чат")+
		m.th.Faint.Render(fmt.Sprintf("   чатов терминала: %d", all)), "")
	q := m.th.Faint.Render("начни печатать для поиска…")
	if m.pickQ != "" {
		q = m.th.Text.Render(m.pickQ) + m.th.Accent.Render("▌")
	}
	b = append(b, "  "+m.th.Accent.Render("⌕ ")+q, "")
	listH := max(3, m.h-len(b)-4)
	start := 0
	if m.pickIdx >= listH {
		start = m.pickIdx - listH + 1
	}
	cur := ""
	if m.chats != nil {
		cur = m.chats.S("cur")
	}
	tw := max(10, m.w-24)
	for i := start; i < len(items) && i < start+listH; i++ {
		c := Ev(items[i].(map[string]any))
		t := c.S("title")
		if t == "" {
			t = "Без названия"
		}
		mark := "  "
		if c.B("pin") {
			mark = "⚑ "
		}
		if c.S("id") == cur {
			mark = "● "
		}
		title := trunc(t, tw)
		pad := strings.Repeat(" ", max(1, tw-lipgloss.Width(title)))
		when := fmt.Sprintf("%12s", ago(c.F("ts")))
		if i == m.pickIdx {
			b = append(b, "  "+m.th.Accent.Render("▌")+m.th.Accent.Render(mark)+m.th.Bold.Render(title)+pad+m.th.Muted.Render(when))
		} else {
			b = append(b, "   "+m.th.Faint.Render(mark)+m.th.Text.Render(title)+pad+m.th.Faint.Render(when))
		}
	}
	switch {
	case m.chats == nil:
		b = append(b, "   "+m.th.Muted.Render("загружаю…"))
	case len(items) == 0:
		b = append(b, "   "+m.th.Muted.Render("ничего не нашлось"))
	}
	for len(b) < m.h-2 {
		b = append(b, "")
	}
	b = append(b[:max(0, m.h-2)], "  "+m.th.Faint.Render("↑↓ выбрать · enter открыть · esc "+map[bool]string{true: "очистить поиск", false: "новый чат"}[m.pickQ != ""]))
	return strings.Join(b, "\n")
}

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.picker {
		return m.pickerView() + "\n" + m.statusBar()
	}
	var parts []string
	if m.game != nil {
		parts = append(parts, m.header(), m.gameView(m.vp.Height))
	} else {
		parts = append(parts, m.header(), m.vp.View())
	}
	if m.ask != nil {
		parts = append(parts, m.askView())
	} else if m.tpick != nil {
		parts = append(parts, m.themeView())
	} else if m.mpick != nil {
		parts = append(parts, m.modelView())
	} else if m.spick != nil {
		parts = append(parts, m.skillView())
	} else if len(m.pal) > 0 {
		parts = append(parts, m.paletteView())
	} else if m.panelOn {
		parts = append(parts, m.panelView())
	}
	if len(m.queue) > 0 {
		parts = append(parts, m.queueView())
	}
	if m.contText != "" {
		parts = append(parts, m.contView())
	}
	bc := m.th.P.Border
	if m.busy {
		bc = m.th.P.Faint
	}
	if m.ta.Focused() && !m.busy {
		bc = m.th.P.Accent
	}
	if m.ask != nil { // идёт вопрос: поле живое только на строке «Другое»
		bc = m.th.P.Faint
		if m.ask.onOther() {
			bc = m.th.P.Accent
		}
	}
	inner := m.ta.View()
	if len(m.files) > 0 {
		var fs []string
		for _, f := range m.files {
			fs = append(fs, "📎 "+filepath.Base(f))
		}
		inner = m.th.Accent2.Render(strings.Join(fs, "  ")) + "\n" + inner
	}
	m.inY = lipgloss.Height(strings.Join(parts, "\n")) + 1 + len(strings.Split(inner, "\n")) - m.ta.Height()
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(bc)).Padding(0, 1).Width(m.w - 4).MarginLeft(1).Render(inner)
	parts = append(parts, box, m.statusBar())
	m.screen = strings.Join(parts, "\n")
	return m.paintSel(m.screen)
}

// --- действия ---

// reconNote — «связь восстановлена» без спама: короткие обрывы (<5 с) молча,
// повторы подряд правят одну строку (×N), а не добавляют новые.
func (m *model) reconNote() {
	if m.downAt.IsZero() {
		return // первое подключение
	}
	d := time.Since(m.downAt)
	m.downAt = time.Time{}
	if d < 5*time.Second {
		return
	}
	if n := len(m.msgs); n > 0 && m.msgs[n-1].Who == "info" && strings.HasPrefix(m.msgs[n-1].Text, "связь восстановлена") {
		m.reconN++
		m.msgs[n-1].Text = fmt.Sprintf("связь восстановлена ×%d (последний обрыв %s)", m.reconN, d.Round(time.Second))
		m.msgs[n-1].cache = ""
		return
	}
	m.reconN = 1
	m.info(fmt.Sprintf("связь восстановлена (не было %s)", d.Round(time.Second)))
}

func (m *model) info(s string)  { m.msgs = append(m.msgs, Msg{Who: "info", Text: s}) }
func (m *model) fail(s string)  { m.msgs = append(m.msgs, Msg{Who: "error", Text: s}) }
func (m *model) flash(s string) { m.toast, m.toastAt = s, time.Now() }

func (m *model) send(text string) {
	m.panelOn = false
	text = strings.TrimSpace(text)
	if text == "" && len(m.files) == 0 {
		return
	}
	if m.busy || m.stopping {
		if text != "" {
			m.queue = append(m.queue, text)
		}
		if len(m.queue) > 1 || text == "" {
			m.interrupt() // повторная отправка — прервать и отправить сейчас
		}
		m.layout()
		return
	}
	mid := false
	files, err := readFiles(m.files)
	if err != nil {
		m.fail(err.Error())
		return
	}
	if m.fresh {
		m.fresh = false
		m.skipH++
		_ = m.c.Send(map[string]any{"t": "reset"})
	}
	msg := map[string]any{"t": "text", "text": text, "via": "cli", "speak": false}
	var names []string
	if len(files) > 0 {
		msg["files"] = files
		for _, f := range m.files {
			names = append(names, filepath.Base(f))
		}
	}
	if err := m.c.Send(msg); err != nil {
		m.fail("не отправилось: " + err.Error())
		return
	}
	m.addHist(text)
	m.msgs = append(m.msgs, Msg{Who: "me", Text: text, Via: "cli", Files: names, TS: time.Now()})
	m.echo = text
	m.files = nil
	if mid && m.live != nil {
		// что он успел до нашей реплики — отдельным блоком выше, дальше ответ идёт ниже неё
		if m.live.Text != "" || len(m.live.Steps) > 0 {
			x := *m.live
			x.TS = time.Now()
			m.msgs = append(m.msgs[:len(m.msgs)-1], x, m.msgs[len(m.msgs)-1])
			m.frozen += m.live.Text
		}
		m.live = &Msg{Who: "clawd"}
		m.follow = true
		return
	}
	m.busy, m.live, m.started, m.follow = true, &Msg{Who: "clawd"}, time.Now(), true
}

func (m *model) command(line string) tea.Cmd {
	f := strings.Fields(strings.TrimPrefix(line, "/"))
	if len(f) == 0 {
		return nil
	}
	arg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "/"), f[0]))
	switch f[0] {
	case "new", "reset":
		if m.busy {
			m.flash("сначала дождись ответа или esc")
			return nil
		}
		m.fresh = true
		m.msgs, m.live = nil, nil
	case "resume", "chats", "open":
		m.picker, m.pickIdx, m.pickQ = true, 0, ""
		if m.chats == nil {
			if !m.fresh {
				m.skipH++
			}
			_ = m.c.Send(map[string]any{"t": "history", "n": 1})
		}
	case "rename":
		if arg == "" {
			m.flash("/rename <название>")
			return nil
		}
		_ = m.c.Send(map[string]any{"t": "chat_rename", "id": m.chats.S("cur"), "title": arg})
	case "stop":
		_ = m.c.Send(map[string]any{"t": "stop"})
	case "compact":
		_ = m.c.Send(map[string]any{"t": "compact"})
		m.busy, m.live, m.started = true, &Msg{Who: "clawd"}, time.Now()
	case "update", "upgrade":
		m.info("Проверяю и качаю обновление…")
		return func() tea.Msg {
			nm, err := latest(20 * time.Second)
			if err != nil {
				return updMsg{err: err}
			}
			if !newer(nm.Version, version) {
				return updMsg{err: errors.New("у тебя уже последняя версия " + version)}
			}
			if err := applyUpdate(nm); err != nil {
				return updMsg{err: err}
			}
			return updMsg{m: nm, done: true}
		}
	case "account":
		req := map[string]any{"t": "limits"}
		if arg != "" {
			req = map[string]any{"t": "cli_account", "name": arg}
		}
		if err := m.c.Send(req); err != nil {
			m.fail(err.Error())
			return nil
		}
		m.limits = nil
		m.openPanel("Использование", m.usageSecs())
	case "usage", "cost", "context", "limits":
		_ = m.c.Send(map[string]any{"t": "usage"})
		_ = m.c.Send(map[string]any{"t": "limits"})
		m.openPanel("Использование", m.usageSecs())
	case "theme", "themes", "тема":
		if arg == "" {
			m.openThemes()
			return nil
		}
		if _, ok := palettes[arg]; !ok {
			m.flash("нет такой темы — /theme без имени откроет выбор")
			return nil
		}
		m.applyTheme(arg, true)
		m.flash("тема " + arg)
	case "skills", "skill", "скиллы":
		m.openSkills(arg)
	case "game", "games", "игра", "игры":
		return m.openGame(arg)
	case "model", "models", "модель", "effort":
		_ = m.c.Send(map[string]any{"t": "usage"})
		m.openModels(arg)
	case "copy":
		for i := len(m.msgs) - 1; i >= 0; i-- {
			if m.msgs[i].Who == "clawd" {
				if err := clipboard.WriteAll(m.msgs[i].Text); err != nil {
					m.flash("буфер обмена недоступен")
				} else {
					m.flash("ответ скопирован")
				}
				return nil
			}
		}
		m.flash("нечего копировать")
	case "file", "attach":
		p := strings.Trim(arg, `"' `)
		if p == "" {
			m.flash("/file <путь>")
			return nil
		}
		if strings.HasPrefix(p, "~") {
			h, _ := os.UserHomeDir()
			p = filepath.Join(h, p[1:])
		}
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			m.flash("нет такого файла")
			return nil
		}
		m.files = append(m.files, p)
	case "status", "whoami":
		if m.me != nil {
			var ps []string
			for _, p := range m.me.L("perms") {
				ps = append(ps, fmt.Sprint(p))
			}
			role := "гость"
			if m.me.B("owner") {
				role = "владелец"
			}
			m.openPanel("Статус", [][2]string{{"", fmt.Sprintf("  %s %s\n  %s %s\n  %s %s\n  %s %s",
				m.th.Muted.Render("Роль      "), role, m.th.Muted.Render("Права     "), strings.Join(ps, ", "),
				m.th.Muted.Render("Сервер    "), serverURL(), m.th.Muted.Render("Версия    "), "clawd "+version)}})
		}
	case "clear":
		m.msgs = nil
	case "help", "?":
		keys := []string{"  Enter — отправить · Alt+Enter / Ctrl+J — новая строка", "  Esc — остановить ответ / закрыть панель · Ctrl+C дважды — выход",
			"  PgUp/PgDn, колесо — прокрутка · ↑ в пустом поле — прошлое сообщение"}
		var cmds []string
		for _, s := range slashes {
			cmds = append(cmds, "  "+m.th.Accent.Render(fmt.Sprintf("/%-9s", s.name))+" "+m.th.Muted.Render(strings.TrimSpace(s.args+" "+s.desc)))
		}
		var sks []string
		for _, s := range m.skillSlashes() {
			sks = append(sks, "/"+s.name)
		}
		sk := m.th.Faint.Render("  нет включённых — /skills")
		if len(sks) > 0 {
			sk = m.th.Accent2.Width(m.w - 10).Render("  " + strings.Join(sks, " · "))
		}
		m.openPanel("Справка", [][2]string{{"Клавиши", strings.Join(keys, "\n")}, {"Скиллы (/имя задача)", sk}, {"Команды", strings.Join(cmds, "\n")}})
	case "exit", "quit", "q":
		return tea.Quit
	default:
		if sk := m.skillByName(f[0]); sk != nil {
			if !sk.B("on") {
				m.flash("скилл " + f[0] + " выключен — включи в /skills")
				return nil
			}
			m.send(line) // Клод сам разворачивает «/скилл задача»
			return nil
		}
		m.flash("нет команды /" + f[0] + " — /skills: скиллы")
	}
	return nil
}

func (m *model) updatePalette() {
	v := m.ta.Value()
	m.pal = nil
	if strings.HasPrefix(v, "/") && strings.Contains(v, " ") && !strings.Contains(v, "\n") {
		m.pal = argSuggest(v)
		if m.palIdx >= len(m.pal) {
			m.palIdx = 0
		}
		return
	}
	if !strings.HasPrefix(v, "/") || strings.Contains(v, " ") || strings.Contains(v, "\n") {
		return
	}
	q := strings.TrimPrefix(v, "/")
	for _, s := range slashes {
		if strings.HasPrefix(s.name, q) {
			m.pal = append(m.pal, s)
		}
	}
	for _, s := range m.skillSlashes() {
		if strings.HasPrefix(s.name, q) || (len(q) >= 2 && strings.Contains(s.name, q)) {
			m.pal = append(m.pal, s)
		}
	}
	if m.palIdx >= len(m.pal) {
		m.palIdx = 0
	}
}

// --- события мозга ---

func (m *model) onEvent(e Ev) tea.Cmd {
	if m.onSkillEvent(e) {
		m.layout()
		return nil
	}
	if m.stopping {
		switch e.T() {
		case "done":
			m.stopping = false
			m.flushQueue()
			return nil
		case "state", "delta", "delta_reset", "step", "plan", "reply":
			return nil
		}
	}
	switch e.T() {
	case "linkkey":
		go linkRun(e.S("url"), e.S("key"))
		return nil
	case "_link":
		m.flash(e.S("text"))
		return nil
	case "_linkup":
		_ = m.c.Send(map[string]any{"t": "pc", "pc": e.S("pc")})
		return nil
	case "app": // ClawdApp закрыт — мозг просит программы ПК (Blender и пр.) у окна clawd
		if e.S("op") == "mcp" {
			go mcpServe(m.c, e)
		}
		return nil
	case "me":
		m.me = e
		go mcpAnnounce(m.c)
		_ = m.c.Send(map[string]any{"t": "conn"}) // скиллы → /команды в палитре
		if !m.booted {
			m.booted = true
			if linkID() != "" {
				_ = m.c.Send(map[string]any{"t": "linkkey"}) // запасной канал ChaiLink, если ClawdApp не на связи
			}
			switch {
			case m.o.resumeID != "":
				_ = m.c.Send(map[string]any{"t": "chat_open", "id": m.o.resumeID})
			case m.o.resume:
				m.picker, m.fresh = true, true // чат за спиной не грузим — только выбор
				_ = m.c.Send(map[string]any{"t": "history", "n": 1})
			case m.o.cont:
				m.contPick, m.fresh = true, true // у окна свой новый Клод — последний чат откроем по списку
				_ = m.c.Send(map[string]any{"t": "history", "n": 1})
			default:
				m.fresh = true // новый чат создадим с первым сообщением, чтобы не сбивать ClawdApp просто запуском
			}
			_ = m.c.Send(map[string]any{"t": "usage"})
			if p := strings.TrimSpace(m.o.prompt); p != "" {
				m.o.prompt = ""
				go func() { time.Sleep(600 * time.Millisecond) }()
				m.send(p)
			}
		}
	case "state":
		if m.recon && e.S("s") == "idle" && m.busy { // переподключились, а сервер уже не отвечает (перезапуск) — не висеть в «работает»
			m.busy, m.live, m.stopping = false, nil, false
			m.flushQueue()
		}
		m.recon = false
		if e.S("s") == "thinking" && !m.busy {
			m.busy, m.started = true, time.Now()
			if m.live == nil {
				m.live = &Msg{Who: "clawd"}
			}
		}
	case "history":
		if m.fresh {
			return nil // старый чат ClawdApp не показываем — у нас новый
		}
		if m.skipH > 0 {
			m.skipH--
			return nil // пустая история после нашего reset — своё сообщение уже на экране
		}
		m.msgs = nil
		for _, it := range e.L("items") {
			h := Ev(it.(map[string]any))
			x := Msg{Text: h.S("text"), Via: h.S("via"), TS: time.Unix(int64(h.F("ts")), 0)}
			switch h.S("who") {
			case "me":
				x.Who = "me"
			case "clawd":
				x.Who = "clawd"
				for _, s := range h.L("steps") {
					x.Steps = append(x.Steps, fmt.Sprint(s))
				}
				x.Plan = h.L("plan")
				x.Meta, _ = h["meta"].(map[string]any)
				x.Parts = partsFrom(h.L("parts"))
			default:
				x.Who = "info"
			}
			for _, f := range h.L("files") {
				x.Files = append(x.Files, fmt.Sprint(f))
			}
			m.msgs = append(m.msgs, x)
		}
		if e.B("busy") {
			m.busy = true
			if m.live == nil {
				m.live, m.started = &Msg{Who: "clawd"}, time.Now()
			}
		}
		m.follow = true
	case "chats":
		m.chats = e
		if m.contPick {
			m.contPick = false
			best, bts := "", 0.0
			for _, it := range e.L("items") {
				x := Ev(it.(map[string]any))
				if x.S("id") != e.S("cur") && x.S("title") != "" && x.F("ts") > bts {
					best, bts = x.S("id"), x.F("ts")
				}
			}
			if best != "" {
				m.fresh = false
				_ = m.c.Send(map[string]any{"t": "chat_open", "id": best})
			}
		}
		if m.picker && m.pickIdx >= len(m.chatItems()) {
			m.pickIdx = 0
		}
	case "top":
		if m.game != nil {
			m.game.tops[e.S("game")] = e
		}
		return nil
	case "ask":
		m.startAsk(e)
	case "ask_end":
		m.endAsk(e.S("id"))
	case "usage":
		m.usage = e
		if m.panelOn && m.panelTitle == "Использование" {
			m.panelSec = m.usageSecs()
			m.layout()
		}
	case "limits":
		m.limits = e
		if m.panelOn && m.panelTitle == "Использование" {
			m.panelSec = m.usageSecs()
			m.layout()
		}
	case "user":
		if m.echo != "" && strings.TrimSpace(e.S("text")) == m.echo {
			m.echo = ""
			return nil
		}
		x := Msg{Who: "me", Text: e.S("text"), Via: e.S("via"), TS: time.Now()}
		for _, f := range e.L("files") {
			x.Files = append(x.Files, fmt.Sprint(f))
		}
		m.msgs = append(m.msgs, x)
		m.busy, m.started = true, time.Now()
		if m.live == nil {
			m.live = &Msg{Who: "clawd"}
		}
	case "delta_reset":
		if m.live != nil {
			m.live.Text = ""
			m.live.newSeg()
		}
	case "delta":
		if m.live == nil {
			m.live, m.busy, m.started = &Msg{Who: "clawd"}, true, time.Now()
		}
		m.live.Text += e.S("text")
		m.live.addText(e.S("text"))
	case "step":
		if m.live == nil {
			m.live, m.busy, m.started = &Msg{Who: "clawd"}, true, time.Now()
		}
		m.live.Steps = append(m.live.Steps, e.S("text"))
		m.live.addStep(e.S("text"))
	case "plan":
		if m.live != nil {
			m.live.Plan = e.L("plan")
			if m.live.Plan == nil {
				m.live.Plan = e.L("items")
			}
		}
	case "reply":
		x := Msg{Who: "clawd", Text: e.S("text"), Plan: e.L("plan"), TS: time.Now()}
		for _, s := range e.L("steps") {
			x.Steps = append(x.Steps, fmt.Sprint(s))
		}
		x.Meta, _ = e["meta"].(map[string]any)
		x.Parts = partsFrom(e.L("parts"))
		if len(x.Parts) == 0 && m.live != nil && len(m.live.Parts) > 1 {
			x.Parts = m.live.Parts
		}
		had := m.frozen != ""
		if had {
			x.Text = strings.TrimSpace(strings.TrimPrefix(x.Text, m.frozen))
			if m.live != nil {
				x.Steps = m.live.Steps
			}
			m.frozen = ""
		}
		if x.Text != "" || (len(x.Steps) > 0 && !had) {
			m.msgs = append(m.msgs, x)
		}
		m.live = nil
	case "done":
		if m.game != nil {
			m.game.doneAt = time.Now()
			m.flash("Клод ответил")
		}
		m.busy, m.live, m.frozen = false, nil, ""
		m.flushQueue()
	case "limit_wait":
		m.contText, m.contWait = e.S("text"), e.F("until") > 0
		m.layout()
	case "info":
		m.info(e.S("text"))
	case "error":
		m.fail(e.S("text"))
	case "noai":
		m.info("ИИ выключен в ClawdApp — включи кнопку AI в приложении")
	case "_conn":
		was := m.up
		m.up = e.B("up")
		m.recon = m.up
		if !m.up && was {
			m.downAt = time.Now()
		}
		if m.up {
			m.reconNote()
			if m.chats != nil && m.chats.S("cur") != "" && !m.fresh {
				m.skipH = 0
				_ = m.c.Send(map[string]any{"t": "chat_open", "id": m.chats.S("cur")}) // окно на сервере могли сложить — вернуть свой чат
			} else {
				_ = m.c.Send(map[string]any{"t": "history", "n": 200})
			}
		}
	case "_fatal":
		m.fail(e.S("text"))
		m.up = false
	case "_closed":
		return tea.Quit
	}
	return nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.md = nil
		m.layout()
		m.refresh()
		return m, nil
	case gameTickMsg:
		return m, m.onGameTick(msg)
	case tickMsg:
		m.frame++
		if m.stopping && time.Since(m.stopAt) > 12*time.Second { // мозг так и не прислал done — не держать очередь вечно
			m.stopping = false
			m.flushQueue()
			m.refresh()
		}
		if m.busy || (m.toast != "" && time.Since(m.toastAt) < 4*time.Second) {
			m.refresh()
		}
		return m, tick()
	case updMsg:
		switch {
		case msg.err != nil:
			m.info("Обновить не вышло: " + msg.err.Error() + " — попробуй `clawd update`")
		case msg.done:
			m.newVer = nil
			m.info("✓ Обновил до " + msg.m.Version + " — перезапусти clawd, чтобы включилась")
		default:
			m.newVer = msg.m
			t := "Вышла новая версия **" + msg.m.Version + "** (у тебя " + version + ")"
			if msg.m.Notes != "" {
				t += ": " + msg.m.Notes
			}
			m.info(t + ". Напиши `/update` — обновлю.")
		}
		m.refresh()
		return m, nil
	case evMsg:
		cmd := m.onEvent(Ev(msg))
		m.layout()
		m.refresh()
		return m, cmd
	case tea.MouseMsg:
		r := msg.Y - m.inY
		if m.inDrag { // выделяем текст в поле ввода — только его, не экран
			switch msg.Action {
			case tea.MouseActionMotion:
				m.ta.SelDragTo(msg.X-3, r)
			case tea.MouseActionRelease:
				m.inDrag = false
				if m.ta.HasSel() {
					copyText(m.ta.SelText())
					m.flash("скопировал — Del удалит, печать заменит")
					m.selAt = time.Now()
				}
			}
			return m, nil
		}
		inInput := r >= 0 && r < m.ta.Height() && m.ask == nil && !m.picker
		if !inInput && m.mouseSel(msg) {
			return m, nil
		}
		if msg.Action == tea.MouseActionPress {
			m.sel.on = false
			m.ta.ClearSel()
		}
		if inInput {
			switch {
			case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
				m.ta.ClickAt(msg.X-3, r)
				m.ta.SelStart()
				m.inDrag = true
			case msg.Button == tea.MouseButtonWheelUp:
				for i := 0; i < 3; i++ {
					m.ta.CursorUp()
				}
			case msg.Button == tea.MouseButtonWheelDown:
				for i := 0; i < 3; i++ {
					m.ta.CursorDown()
				}
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.vp, cmd = m.vp.Update(msg)
		m.follow = m.vp.AtBottom()
		return m, cmd
	case pasteFlushMsg:
		if time.Since(m.lastKey) < 30*time.Millisecond {
			return m, tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return pasteFlushMsg{} })
		}
		m.pasteFlush = false
		m.updatePalette()
		m.layout()
		m.refresh()
		return m, nil
	case tea.KeyMsg:
		k := msg.String()
		if msg.Type == tea.KeyRunes && !printable(msg.Runes) {
			return m, nil // одиночный Ctrl/Shift/Alt в Windows-консоли приходит пустой «буквой» — не печать
		}
		if k == "ctrl+c" && (m.sel.on || time.Since(m.selAt) < 5*time.Second) {
			// Ctrl+C сразу после выделения мышью — это «копировать», а не стереть/остановить
			if m.sel.on {
				if t := m.selText(); t != "" {
					copyText(t)
				}
			}
			m.sel.on = false
			m.selAt = time.Time{}
			m.flash("скопировал")
			m.refresh()
			return m, nil
		}
		m.sel.on = false
		now := time.Now()
		burst := now.Sub(m.lastKey) < 12*time.Millisecond
		m.lastKey = now
		if burst && m.ask == nil && m.tpick == nil && m.spick == nil && m.mpick == nil && !msg.Alt &&
			(msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace || msg.Type == tea.KeyEnter || msg.Type == tea.KeyTab) {
			// Вставка (Ctrl+V / ПКМ): клавиши летят быстрее человека — пишем в поле разом, Enter = новая строка, не отправка.
			switch msg.Type {
			case tea.KeyEnter:
				m.ta.InsertString("\n")
			case tea.KeyTab:
				m.ta.InsertString("    ")
			case tea.KeySpace:
				m.ta.InsertString(" ")
			default:
				m.ta.InsertString(string(msg.Runes))
			}
			if !m.pasteFlush {
				m.pasteFlush = true
				return m, tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return pasteFlushMsg{} })
			}
			return m, nil
		}
		if m.ask == nil && m.tpick == nil {
			switch k {
			case "ctrl+z":
				m.doUndo()
				m.updatePalette()
				m.layout()
				return m, nil
			case "ctrl+y", "ctrl+shift+z":
				m.doRedo()
				m.updatePalette()
				m.layout()
				return m, nil
			}
			pre := m.snap()
			defer func() {
				if m.ta.Value() != pre.v {
					m.pushUndo(pre)
				}
			}()
		}
		if m.ask != nil && !m.picker {
			cmd := m.askKey(msg)
			m.layout()
			m.refresh()
			return m, cmd
		}
		if m.tpick != nil && !m.picker {
			return m, m.themeKey(msg)
		}
		if m.mpick != nil && !m.picker {
			return m, m.modelKey(msg)
		}
		if m.spick != nil && !m.picker {
			return m, m.skillKey(msg)
		}
		if m.game != nil && m.game.typing && k == "tab" && len(m.pal) == 0 && !m.picker { // обратно к игре
			m.game.typing = false
			m.ta.Blur()
			m.layout()
			return m, nil
		}
		if m.game != nil && !m.game.typing && !m.picker {
			cmd := m.gameKey(msg)
			m.layout()
			return m, cmd
		}
		if !m.picker && m.taSelKey(msg) {
			m.updatePalette()
			m.layout()
			return m, nil
		}
		if m.picker {
			items := m.pickItems()
			switch k {
			case "up", "ctrl+p":
				if m.pickIdx > 0 {
					m.pickIdx--
				}
			case "down", "ctrl+n", "tab":
				if m.pickIdx < len(items)-1 {
					m.pickIdx++
				}
			case "pgup":
				m.pickIdx = max(0, m.pickIdx-10)
			case "pgdown":
				m.pickIdx = max(0, min(len(items)-1, m.pickIdx+10))
			case "home":
				m.pickIdx = 0
			case "end":
				m.pickIdx = max(0, len(items)-1)
			case "enter":
				if m.pickIdx < len(items) {
					m.fresh = false
					m.msgs, m.live = nil, nil
					id := Ev(items[m.pickIdx].(map[string]any)).S("id")
					_ = m.c.Send(map[string]any{"t": "chat_open", "id": id})
				}
				m.picker = false
			case "esc":
				if m.pickQ != "" {
					m.pickQ, m.pickIdx = "", 0
				} else {
					m.picker = false
				}
			case "ctrl+c":
				m.picker = false
			case "backspace":
				if r := []rune(m.pickQ); len(r) > 0 {
					m.pickQ, m.pickIdx = string(r[:len(r)-1]), 0
				}
			default:
				if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
					m.pickQ += string(msg.Runes)
					if msg.Type == tea.KeySpace {
						m.pickQ += " "
					}
					m.pickIdx = 0
				}
			}
			m.layout()
			m.refresh()
			return m, nil
		}
		switch k {
		case "ctrl+c":
			if m.ta.Value() != "" {
				m.ta.Reset()
				m.updatePalette()
				m.layout()
				return m, nil
			}
			if m.busy {
				m.stopNow()
				m.refresh()
				m.flash("остановил — ещё раз Ctrl+C для выхода")
				m.ctrlC = time.Now()
				return m, nil
			}
			if time.Since(m.ctrlC) < 1500*time.Millisecond {
				return m, tea.Quit
			}
			m.ctrlC = time.Now()
			m.flash("ещё раз Ctrl+C — выход")
			m.refresh()
			return m, nil
		case "esc":
			if len(m.pal) > 0 {
				m.pal = nil
				m.layout()
				return m, nil
			}
			if m.panelOn {
				m.panelOn = false
				m.layout()
				m.refresh()
				return m, nil
			}
			if len(m.queue) > 0 && m.ta.Value() == "" {
				m.ta.SetValue(strings.Join(m.queue, "\n")) // очередь — обратно в поле, поправить
				m.ta.CursorEnd()
				m.queue = nil
			}
			if m.busy {
				m.stopNow()
			} else if m.contWait {
				_ = m.c.Send(map[string]any{"t": "cont_cancel"})
				m.contText, m.contWait = "", false
				m.info("авто-продолжение отменено")
			}
			m.layout()
			m.refresh()
			return m, nil
		case "pgup", "pgdown", "ctrl+u", "ctrl+d":
			var cmd tea.Cmd
			switch k {
			case "pgup", "ctrl+u":
				m.vp.HalfViewUp()
			default:
				m.vp.HalfViewDown()
			}
			m.follow = m.vp.AtBottom()
			return m, cmd
		case "ctrl+l":
			m.refresh()
			return m, tea.ClearScreen
		case "tab":
			if len(m.pal) > 0 {
				m.ta.SetValue("/" + m.pal[m.palIdx].name + " ")
				m.ta.CursorEnd()
				m.updatePalette()
				m.layout()
				return m, nil
			}
		case "up", "down":
			if len(m.pal) > 0 {
				if k == "up" && m.palIdx > 0 {
					m.palIdx--
				}
				if k == "down" && m.palIdx < len(m.pal)-1 {
					m.palIdx++
				}
				return m, nil
			}
			row, _ := m.ta.Pos()
			edge := (k == "up" && row == 0) || (k == "down" && row >= m.ta.LineCount()-1)
			if edge && len(m.hist) > 0 && (m.histIdx >= 0 || (k == "up" && (m.ta.Value() == "" || m.ta.LineCount() <= 1))) {
				if k == "up" {
					if m.histIdx < 0 {
						m.draft = m.ta.Value()
						m.histIdx = len(m.hist) - 1
					} else if m.histIdx > 0 {
						m.histIdx--
					}
				} else {
					if m.histIdx >= 0 && m.histIdx < len(m.hist)-1 {
						m.histIdx++
					} else {
						m.histIdx = -1
						m.ta.SetValue(m.draft)
						m.ta.CursorEnd()
						m.draft = ""
						return m, nil
					}
				}
				m.ta.SetValue(m.hist[m.histIdx])
				m.ta.CursorEnd()
				return m, nil
			}
		case "enter":
			v := m.ta.Value()
			if len(m.pal) > 0 && (!strings.Contains(v, " ") || strings.Contains(m.pal[m.palIdx].name, " ")) {
				s := m.pal[m.palIdx]
				if s.args != "" && !strings.HasPrefix(s.args, "[") { // обязательный аргумент — дописать; необязательный — можно сразу
					m.ta.SetValue("/" + s.name + " ")
					m.ta.CursorEnd()
					m.updatePalette()
					m.layout()
					return m, nil
				}
				v = "/" + s.name
			}
			if strings.TrimSpace(v) == "" && len(m.queue) > 0 {
				m.interrupt()
				m.layout()
				m.refresh()
				return m, nil
			}
			m.ta.Reset()
			m.pal = nil
			var cmd tea.Cmd
			if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
				m.addHist(v)
				cmd = m.command(v)
			} else {
				m.send(strings.TrimPrefix(v, "/"))
			}
			m.layout()
			m.refresh()
			return m, cmd
		}
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	cmds = append(cmds, cmd)
	m.updatePalette()
	m.layout()
	return m, tea.Batch(cmds...)
}

func trunc(s string, n int) string {
	r := []rune(s)
	if n <= 1 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// --- нижняя панель (/usage, /status, /help) — как в Claude Code, над полем ввода ---

func (m *model) openPanel(title string, secs [][2]string) {
	m.panelOn, m.panelTitle, m.panelSec = true, title, secs
	m.pal, m.picker = nil, false
	m.layout()
	m.refresh()
}

func (m *model) usageSecs() [][2]string {
	wait := m.th.Faint.Render("  загружаю…")
	u, l := wait, wait
	if m.usage != nil {
		u = strings.Join(usageLines(m.th, m.usage), "\n")
	}
	if m.limits != nil {
		if ls := limitLines(m.th, m.limits); len(ls) > 0 {
			l = strings.Join(ls, "\n")
		} else {
			l = m.th.Faint.Render("  нет данных")
		}
	}
	return [][2]string{{"Этот чат", u}, {"Лимиты подписки", l}}
}

func (m *model) panelView() string {
	var b []string
	b = append(b, m.th.Accent.Bold(true).Render(m.panelTitle)+m.th.Faint.Render("   esc — закрыть"))
	for _, sc := range m.panelSec {
		b = append(b, "")
		if sc[0] != "" {
			b = append(b, m.th.Bold.Render(sc[0]))
		}
		b = append(b, sc[1])
	}
	maxH := max(6, m.h/2)
	lines := strings.Split(strings.Join(b, "\n"), "\n")
	if len(lines) > maxH {
		lines = append(lines[:maxH-1], m.th.Faint.Render("  …"))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(m.th.P.Faint)).
		Padding(0, 2).Width(m.w - 4).MarginLeft(1).Render(strings.Join(lines, "\n"))
}

// stopNow — Esc: остановить сразу на экране, мозгу — interrupt; что успел — остаётся с пометкой.
func (m *model) stopNow() {
	_ = m.c.Send(map[string]any{"t": "stop"})
	if m.live != nil && (m.live.Text != "" || len(m.live.Steps) > 0) {
		x := *m.live
		x.TS = time.Now()
		x.Text = strings.TrimSpace(x.Text + "\n\n■ *остановлено*")
		x.Parts = append(append([]Part{}, x.Parts...), Part{S: "■ *остановлено*"})
		m.msgs = append(m.msgs, x)
	} else {
		m.info("■ остановлено")
	}
	m.busy, m.live, m.stopping, m.stopAt = false, nil, true, time.Now()
}

func (m *model) contView() string {
	b := []string{m.th.Warn.Render("⏸ ") + m.th.Text.Render(m.contText)}
	if m.contWait {
		b = append(b, m.th.Faint.Render("   Esc — cancel · или просто напиши сообщение"))
	}
	return lipgloss.NewStyle().PaddingLeft(3).Width(m.w).Render(strings.Join(b, "\n"))
}

func (m *model) queueView() string {
	var b []string
	for _, q := range m.queue {
		r := []rune(strings.ReplaceAll(q, "\n", " "))
		if len(r) > m.w-14 {
			r = append(r[:max(1, m.w-15)], '…')
		}
		b = append(b, m.th.Warn.Render("⏳ ")+m.th.Text.Render(string(r)))
	}
	hint := "отправлю, когда Clawd доделает · Enter — прервать и отправить сейчас · Esc — вернуть в поле"
	if m.flush {
		hint = "прерываю — сейчас отправлю"
	}
	b = append(b, m.th.Faint.Render("   "+hint))
	return lipgloss.NewStyle().PaddingLeft(3).Width(m.w).Render(strings.Join(b, "\n"))
}

// interrupt — остановить текущий ответ; очередь уйдёт сразу после done.
func (m *model) interrupt() {
	if m.flush {
		return
	}
	m.flush = true
	if m.busy {
		m.stopNow()
	}
}

func (m *model) flushQueue() {
	m.flush = false
	if len(m.queue) == 0 || m.busy || m.stopping {
		return
	}
	text := strings.Join(m.queue, "\n\n")
	m.queue = nil
	m.send(text)
	m.layout()
}
