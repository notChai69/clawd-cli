package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
)

var version = "1.0.35"

type opts struct {
	print, cont, resume, noLogo bool
	resumeID, format, prompt    string
	files                       []string
}

func usage() {
	th := theme()
	fmt.Println(renderLogo(th))
	fmt.Println()
	h := func(s string) { fmt.Println(th.Accent.Bold(true).Render(s)) }
	c := func(cmd, d string) {
		fmt.Printf("  %s %s\n", th.Text.Render(fmt.Sprintf("%-30s", cmd)), th.Muted.Render(d))
	}
	h("Использование")
	c("clawd", "интерактивный чат (новый чат)")
	c(`clawd "вопрос"`, "чат, сразу с первым сообщением")
	c(`clawd -p "вопрос"`, "ответить и выйти (можно через | stdin)")
	c("clawd -c, --continue", "продолжить текущий чат")
	c("clawd -r, --resume [id]", "выбрать чат из списка / открыть по id")
	c("--dangerously-skip-permissions", "Клод действует без вопросов «разрешить?» (только это окно)")
	fmt.Println()
	h("Команды")
	c("login", "войти через Telegram-бота")
	c("logout", "выйти и отключить это устройство")
	c("status, whoami", "аккаунт, сервер, устройства")
	c("chats", "список чатов")
	c("chats open <id>", "открыть чат")
	c("chats rm <id>", "удалить чат")
	c("chats rename <id> <название>", "переименовать чат")
	c("usage", "контекст и расход текущего чата")
	c("limits", "лимиты и аккаунты текущего движка")
	c("account ИМЯ", "сменить аккаунт текущего движка")
	c("stop", "остановить текущий ответ")
	c("config", "настройки (theme, server)")
	c("doctor", "проверить связь и вход")
	c("update", "обновить clawd")
	c("version", "версия")
	fmt.Println()
	h("Флаги")
	c("-p, --print", "без интерфейса: напечатать ответ")
	c("--output-format text|json|stream-json", "формат для -p")
	c("-f, --file <путь>", "приложить файл (можно несколько)")
	c("--theme <имя>", strings.Join(themeOrder, " | "))
	fmt.Println()
	h("В чате")
	c("Enter / Alt+Enter", "отправить / новая строка")
	c("Esc", "остановить ответ")
	c("/", "команды: /new /resume /stop /compact /usage /theme /help …")
	c("Ctrl+C дважды", "выход")
}

func die(err error) {
	fmt.Fprintln(os.Stderr, theme().Err.Render("✗ ")+err.Error())
	os.Exit(1)
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "login":
			if err := cmdLogin(); err != nil {
				die(err)
			}
			return
		case "logout":
			if err := cmdLogout(); err != nil {
				die(err)
			}
			return
		case "status", "whoami":
			if err := cmdStatus(); err != nil {
				die(err)
			}
			return
		case "chats", "chat", "sessions":
			if err := cmdChats(args[1:]); err != nil {
				die(err)
			}
			return
		case "usage", "cost":
			if err := cmdUsage(); err != nil {
				die(err)
			}
			return
		case "account":
			if err := cmdLimits(strings.Join(args[1:], " ")); err != nil {
				die(err)
			}
			return
		case "limits":
			if err := cmdLimits(""); err != nil {
				die(err)
			}
			return
		case "stop":
			if err := cmdSimple(map[string]any{"t": "stop"}, "Остановил."); err != nil {
				die(err)
			}
			return
		case "config":
			if err := cmdConfig(args[1:]); err != nil {
				die(err)
			}
			return
		case "doctor":
			cmdDoctor()
			return
		case "update", "upgrade":
			if err := cmdUpdate(); err != nil {
				die(err)
			}
			return
		case "version", "-v", "--version":
			fmt.Println("clawd " + version)
			return
		case "help", "-h", "--help":
			usage()
			return
		}
	}

	var o opts
	o.format = "text"
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			die(fmt.Errorf("флагу %s нужно значение", a))
			return ""
		}
		switch {
		case a == "-p" || a == "--print":
			o.print = true
		case a == "-c" || a == "--continue":
			o.cont = true
		case a == "-r" || a == "--resume":
			o.resume = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && len(args[i+1]) <= 16 && !strings.Contains(args[i+1], " ") {
				o.resumeID = next()
			}
		case a == "--output-format":
			o.format = next()
		case strings.HasPrefix(a, "--output-format="):
			o.format = strings.TrimPrefix(a, "--output-format=")
		case a == "-f" || a == "--file":
			o.files = append(o.files, next())
		case a == "--theme":
			t := next()
			c := loadConfig()
			c.Theme = t
			_ = saveConfig(c)
		case a == "--no-logo":
			o.noLogo = true
		case a == "--dangerously-skip-permissions" || a == "--yolo":
			skipPerms = true
		case a == "--":
			rest = append(rest, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			die(fmt.Errorf("не знаю флаг %s — смотри clawd --help", a))
		default:
			rest = append(rest, a)
		}
	}
	o.prompt = strings.Join(rest, " ")

	if !term.IsTerminal(int(os.Stdin.Fd())) {
		if b, err := io.ReadAll(os.Stdin); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			if o.prompt != "" {
				o.prompt += "\n\n" + string(b)
			} else {
				o.prompt = string(b)
			}
			o.print = true
		}
	}
	if o.print {
		if err := runPrint(o); err != nil {
			die(err)
		}
		return
	}
	if loadAuth() == nil {
		fmt.Println(theme().Muted.Render("Сначала вход — это один раз."))
		if err := cmdLogin(); err != nil {
			die(err)
		}
	}
	c, err := mustConnect()
	if err != nil {
		die(err)
	}
	defer c.Close()
	m := newModel(c, o)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	linkNotify = func(t string) { p.Send(evMsg(Ev{"t": "_link", "text": t})) }
	linkUp = func(id string) { p.Send(evMsg(Ev{"t": "_linkup", "pc": id})) }
	go func() {
		for e := range c.Events {
			p.Send(evMsg(e))
		}
		p.Send(evMsg(Ev{"t": "_closed"}))
	}()
	if _, err := p.Run(); err != nil {
		die(err)
	}
}

// --- одноразовые команды ---

func withConn(f func(c *Conn, me Ev) error) error {
	c, err := mustConnect()
	if err != nil {
		return err
	}
	defer c.Close()
	me, err := c.wait(15*time.Second, "me")
	if err != nil {
		return err
	}
	return f(c, me)
}

func cmdSimple(m map[string]any, ok string) error {
	return withConn(func(c *Conn, _ Ev) error {
		if err := c.Send(m); err != nil {
			return err
		}
		time.Sleep(400 * time.Millisecond)
		fmt.Println(theme().Ok.Render("✓ ") + ok)
		return nil
	})
}

func ago(ts float64) string {
	if ts <= 0 {
		return ""
	}
	d := time.Since(time.Unix(int64(ts), 0))
	switch {
	case d < time.Minute:
		return "только что"
	case d < time.Hour:
		return fmt.Sprintf("%d мин назад", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d ч назад", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d дн назад", int(d.Hours()/24))
	}
	return time.Unix(int64(ts), 0).Format("02.01.2006")
}

func fetchChats(c *Conn) (Ev, error) {
	if err := c.Send(map[string]any{"t": "history", "n": 1}); err != nil {
		return nil, err
	}
	return c.wait(15*time.Second, "chats")
}

func cmdChats(args []string) error {
	th := theme()
	return withConn(func(c *Conn, _ Ev) error {
		if len(args) >= 2 && (args[0] == "rm" || args[0] == "del" || args[0] == "delete") {
			_ = c.Send(map[string]any{"t": "chat_del", "id": args[1]})
			if _, err := c.wait(10*time.Second, "chats"); err != nil {
				return err
			}
			fmt.Println(th.Ok.Render("✓ ") + "Удалил чат " + args[1])
			return nil
		}
		if len(args) >= 2 && (args[0] == "open" || args[0] == "use") {
			_ = c.Send(map[string]any{"t": "chat_open", "id": args[1]})
			if _, err := c.wait(10*time.Second, "chats"); err != nil {
				return err
			}
			fmt.Println(th.Ok.Render("✓ ") + "Текущий чат: " + args[1])
			return nil
		}
		if len(args) >= 3 && (args[0] == "rename" || args[0] == "mv") {
			_ = c.Send(map[string]any{"t": "chat_rename", "id": args[1], "title": strings.Join(args[2:], " ")})
			if _, err := c.wait(10*time.Second, "chats"); err != nil {
				return err
			}
			fmt.Println(th.Ok.Render("✓ ") + "Переименовал.")
			return nil
		}
		e, err := fetchChats(c)
		if err != nil {
			return err
		}
		cur := e.S("cur")
		items := e.L("items")
		if len(items) == 0 {
			fmt.Println(th.Muted.Render("Чатов пока нет."))
			return nil
		}
		for _, it := range items {
			m := Ev(it.(map[string]any))
			mark := "  "
			if m.S("id") == cur {
				mark = th.Accent.Render("● ")
			}
			pin := ""
			if m.B("pin") {
				pin = th.Warn.Render(" ★")
			}
			title := m.S("title")
			if title == "" {
				title = "Без названия"
			}
			fmt.Printf("%s%s  %s%s  %s\n", mark, th.Faint.Render(m.S("id")), th.Text.Render(title), pin, th.Muted.Render(ago(m.F("ts"))))
		}
		fmt.Println()
		fmt.Println(th.Muted.Render("Открыть: clawd -r <id>"))
		return nil
	})
}

func fmtTokens(n float64) string {
	switch {
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", n/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fk", n/1e3)
	}
	return fmt.Sprintf("%.0f", n)
}

func bar(th Theme, pct float64, w int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	f := int(pct / 100 * float64(w))
	st := th.Accent
	if pct >= 85 {
		st = th.Err
	} else if pct >= 60 {
		st = th.Warn
	}
	return st.Render(strings.Repeat("━", f)) + th.Faint.Render(strings.Repeat("━", w-f))
}

func usageLines(th Theme, e Ev) []string {
	var out []string
	row := func(k, v string) {
		out = append(out, fmt.Sprintf("  %s %s", th.Muted.Render(fmt.Sprintf("%-10s", k)), v))
	}
	row("Движок", e.S("engine")+th.Muted.Render(" · "+e.S("model")))
	if w := e.F("window"); w > 0 {
		pct := e.F("ctx") / w * 100
		row("Контекст", bar(th, pct, 24)+" "+fmt.Sprintf("%s / %s (%.0f%%)", fmtTokens(e.F("ctx")), fmtTokens(w), pct))
	}
	row("Ходов", fmt.Sprintf("%.0f", e.F("turns")))
	if e.F("input") > 0 || e.F("out") > 0 {
		row("Токены", fmt.Sprintf("вход %s · выход %s", fmtTokens(e.F("input")), fmtTokens(e.F("out"))))
	}
	if e.F("cost") > 0 {
		row("Стоимость", fmt.Sprintf("$%.2f (по ценам API)", e.F("cost")))
	}
	return out
}

func cmdUsage() error {
	th := theme()
	return withConn(func(c *Conn, _ Ev) error {
		_ = c.Send(map[string]any{"t": "usage"})
		e, err := c.wait(15*time.Second, "usage")
		if err != nil {
			return err
		}
		fmt.Println(strings.Join(usageLines(th, e), "\n"))
		return nil
	})
}

func limitLines(th Theme, e Ev) []string {
	if e.S("error") != "" {
		return []string{e.S("error")}
	}
	if e.S("engine") == "" {
		return usageBars(th, e)
	}
	out := []string{"  " + e.S("engine") + " · использовано"}
	if name := e.S("switched"); name != "" {
		out = append(out, "  Выбран аккаунт "+name)
	}
	for _, value := range e.L("items") {
		obj, ok := value.(map[string]any)
		if !ok {
			continue
		}
		account := Ev(obj)
		mark := "  "
		if account.B("active") {
			mark = "▶ "
		}
		out = append(out, mark+account.S("name"))
		if len(account.L("bars")) == 0 || !account.B("ok") || account.B("stale") {
			out = append(out, "  Актуальные лимиты недоступны")
			continue
		}
		out = append(out, usageBars(th, account)...)
	}
	if len(e.L("items")) == 0 {
		out = append(out, "  Аккаунты недоступны")
	}
	if best := e.S("best"); best != "" {
		out = append(out, "  Наибольший подтверждённый запас: "+best+" · /account "+best)
	}
	return append(out, "  /account ИМЯ — сменить общий аккаунт")
}

func usageBars(th Theme, e Ev) []string {
	var out []string
	for _, b := range e.L("bars") {
		obj, ok := b.(map[string]any)
		if !ok {
			continue
		}
		m := Ev(obj)
		reset := ""
		if r := m.S("reset"); r != "" {
			if t, err := time.Parse(time.RFC3339, r); err == nil {
				reset = th.Muted.Render(" · сброс " + t.In(msk).Format("02.01 15:04") + " МСК")
			}
		}
		out = append(out, fmt.Sprintf("  %s %s %3.0f%%%s", th.Text.Render(fmt.Sprintf("%-18s", m.S("label"))), bar(th, m.F("pct"), 20), m.F("pct"), reset))
	}
	if len(out) == 0 {
		out = append(out, th.Muted.Render("  Лимиты недоступны (это видно только владельцу)."))
	}
	return out
}

var msk = time.FixedZone("MSK", 3*3600)

func cmdLimits(name string) error {
	th := theme()
	return withConn(func(c *Conn, me Ev) error {
		request := map[string]any{"t": "limits"}
		if name != "" {
			request = map[string]any{"t": "cli_account", "name": name}
		}
		if err := c.Send(request); err != nil {
			return err
		}
		e, err := c.wait(70*time.Second, "limits", "error")
		if err != nil {
			return err
		}
		if msg := e.S("error"); msg != "" {
			return errors.New(msg)
		}
		fmt.Println(strings.Join(limitLines(th, e), "\n"))
		return nil
	})
}

func cmdConfig(args []string) error {
	th := theme()
	c := loadConfig()
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" {
		t := c.Theme
		if t == "" {
			t = "clawd"
		}
		fmt.Printf("  %s %s %s\n", th.Muted.Render("theme "), t, th.Faint.Render("("+strings.Join(themeOrder, ", ")+")"))
		fmt.Printf("  %s %s\n", th.Muted.Render("server"), serverURL())
		fmt.Printf("  %s %s\n", th.Muted.Render("файл  "), cfgFile())
		return nil
	}
	if args[0] == "set" && len(args) >= 3 {
		switch args[1] {
		case "theme":
			if _, ok := palettes[args[2]]; !ok {
				return fmt.Errorf("нет такой темы, есть: %s", strings.Join(themeOrder, ", "))
			}
			c.Theme = args[2]
		case "server":
			c.Server = args[2]
		default:
			return fmt.Errorf("не знаю настройку %s", args[1])
		}
		if err := saveConfig(c); err != nil {
			return err
		}
		fmt.Println(theme().Ok.Render("✓ ") + args[1] + " = " + args[2])
		return nil
	}
	if args[0] == "get" && len(args) >= 2 {
		switch args[1] {
		case "theme":
			fmt.Println(c.Theme)
		case "server":
			fmt.Println(serverURL())
		}
		return nil
	}
	return errors.New("clawd config [list | get <ключ> | set <ключ> <значение>]")
}

func cmdDoctor() {
	th := theme()
	ok := func(s string) { fmt.Println(th.Ok.Render("  ✓ ") + s) }
	bad := func(s string) { fmt.Println(th.Err.Render("  ✗ ") + s) }
	fmt.Println(th.Bold.Render("clawd doctor") + th.Muted.Render(" · v"+version))
	a := loadAuth()
	if a == nil {
		bad("не вошёл — clawd login")
		return
	}
	ok("ключ устройства есть (" + map[string]string{"clawd": "свой", "app": "от ClawdApp", "env": "CLAWD_TOKEN"}[a.From] + ")")
	t0 := time.Now()
	r, code, err := post("me", map[string]any{}, a.Token)
	if err != nil {
		bad("HTTPS до сервера: " + err.Error())
		return
	}
	if code != 200 {
		bad(fmt.Sprintf("сервер не принял ключ (%d) — clawd login", code))
		return
	}
	name := ""
	if u, ok := r["user"].(map[string]any); ok {
		name = str(u, "name")
	}
	ok(fmt.Sprintf("HTTPS и вход: %s (%d мс)", name, time.Since(t0).Milliseconds()))
	t0 = time.Now()
	c, err := Connect(a.Token)
	if err != nil {
		bad("WebSocket к мозгу: " + err.Error())
		return
	}
	defer c.Close()
	me, err := c.wait(10*time.Second, "me")
	if err != nil {
		bad("мозг молчит: " + err.Error())
		return
	}
	var perms []string
	for _, p := range me.L("perms") {
		perms = append(perms, fmt.Sprint(p))
	}
	sort.Strings(perms)
	role := "гость"
	if me.B("owner") {
		role = "владелец"
	}
	ok(fmt.Sprintf("мозг на связи (%d мс) · %s · права: %s", time.Since(t0).Milliseconds(), role, strings.Join(perms, ", ")))
	st, err := c.wait(5*time.Second, "state")
	if err == nil {
		ok("состояние: " + map[string]string{"idle": "свободен", "thinking": "занят ответом"}[st.S("s")])
	}
}

// --- -p ---

func readFiles(paths []string) ([]map[string]any, error) {
	var out []map[string]any
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if len(b) > 25<<20 {
			return nil, fmt.Errorf("%s больше 25 МБ", p)
		}
		out = append(out, map[string]any{"name": baseName(p), "b64": b64(b)})
	}
	return out, nil
}

func runPrint(o opts) error {
	if strings.TrimSpace(o.prompt) == "" {
		return errors.New("пустой вопрос: clawd -p \"…\"")
	}
	files, err := readFiles(o.files)
	if err != nil {
		return err
	}
	return withConn(func(c *Conn, _ Ev) error {
		if o.resumeID != "" {
			_ = c.Send(map[string]any{"t": "chat_open", "id": o.resumeID})
		} else if !o.cont {
			_ = c.Send(map[string]any{"t": "reset"})
		}
		time.Sleep(300 * time.Millisecond)
		msg := map[string]any{"t": "text", "text": o.prompt, "via": "cli", "speak": false}
		if len(files) > 0 {
			msg["files"] = files
		}
		if err := c.Send(msg); err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		started := false
		for e := range c.Events {
			switch o.format {
			case "stream-json":
				if !strings.HasPrefix(e.T(), "_") {
					_ = enc.Encode(e)
				}
			}
			switch e.T() {
			case "user":
				started = true
			case "error":
				if !started { // запрос не принят (чат открыт в другом окне и т.п.) — не висим вечно
					return errors.New(e.S("text"))
				}
				if o.format == "text" {
					fmt.Fprintln(os.Stderr, theme().Err.Render("✗ ")+e.S("text"))
				}
			case "noai":
				return errors.New("ИИ выключен в настройках ClawdApp")
			case "ask":
				go printAsk(c, e)
			case "_fatal":
				return errors.New(e.S("text"))
			case "reply":
				if !started {
					continue
				}
				switch o.format {
				case "text":
					fmt.Println(strings.TrimRight(e.S("text"), "\n"))
				case "json":
					_ = enc.Encode(map[string]any{"type": "result", "result": e.S("text"), "steps": e.L("steps"), "meta": e["meta"]})
				}
				return nil
			}
		}
		return errors.New("связь оборвалась")
	})
}
