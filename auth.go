package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// User — владелец ключа устройства (как его видит мозг ClawdApp).
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
}

// Auth — ключ устройства. Хранится зашифрованным (DPAPI на Windows), как у ClawdApp.
type Auth struct {
	Token string `json:"token"`
	User  *User  `json:"user"`
	From  string `json:"-"` // откуда взят: "clawd" или "app"
}

func dataDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	p := filepath.Join(d, "ClawdCli")
	_ = os.MkdirAll(p, 0o700)
	return p
}

func authFile() string { return filepath.Join(dataDir(), "auth.bin") }

// appAuthFile — ключ приложения ClawdApp (%APPDATA%\ClawdBuddy\auth.bin): один вход на оба.
func appAuthFile() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "ClawdBuddy", "auth.bin")
}

func readAuth(path, from string) *Auth {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	plain, err := unprotect(b)
	if err != nil {
		return nil
	}
	var a Auth
	if json.Unmarshal(plain, &a) != nil || a.Token == "" {
		return nil
	}
	a.From = from
	return &a
}

func loadAuth() *Auth {
	if t := os.Getenv("CLAWD_TOKEN"); t != "" {
		return &Auth{Token: t, From: "env"}
	}
	if a := readAuth(authFile(), "clawd"); a != nil {
		return a
	}
	if runtime.GOOS == "windows" {
		return readAuth(appAuthFile(), "app")
	}
	return nil
}

func saveAuth(a *Auth) error {
	b, _ := json.Marshal(a)
	enc, err := protect(b)
	if err != nil {
		return err
	}
	tmp := authFile() + ".tmp"
	if err := os.WriteFile(tmp, enc, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, authFile())
}

func apiBase() string {
	ws := serverURL()
	api := strings.Replace(strings.Replace(ws, "wss://", "https://", 1), "ws://", "http://", 1)
	return api[:strings.LastIndex(api, "/")] + "/auth/"
}

var httpc = &http.Client{Timeout: 20 * time.Second}

func post(op string, body any, key string) (map[string]any, int, error) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", apiBase()+op, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "clawd-cli/"+version)
	if key != "" {
		req.Header.Set("X-K", key)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode, nil
}

func str(m map[string]any, k string) string {
	if v, ok := m[k]; ok && v != nil {
		switch x := v.(type) {
		case string:
			return x
		case float64:
			return fmt.Sprintf("%v", x)
		}
	}
	return ""
}

func openURL(u string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		_ = exec.Command("open", u).Start()
	default:
		_ = exec.Command("xdg-open", u).Start()
	}
}

// cmdLogin — вход через Telegram-бота: ссылка → бот присылает 6 цифр → ввод здесь.
func cmdLogin() error {
	host, _ := os.Hostname()
	r, code, err := post("new", map[string]any{"device": "clawd · " + host}, "")
	if err != nil {
		return fmt.Errorf("сервер недоступен: %w", err)
	}
	if code != 200 || str(r, "id") == "" {
		if e := str(r, "error"); e != "" {
			return errors.New(e)
		}
		return fmt.Errorf("сервер ответил %d", code)
	}
	id, secret, bot := str(r, "id"), str(r, "secret"), str(r, "bot")
	link := fmt.Sprintf("https://t.me/%s?start=cb_%s", bot, id)
	th := theme()
	fmt.Println()
	fmt.Println(renderLogo(th))
	fmt.Println()
	fmt.Println(th.Bold.Render("  Вход в Clawd через Telegram"))
	fmt.Println(th.Muted.Render("  1. Открой ссылку и нажми «Старт» в боте:"))
	fmt.Println("     " + th.Link.Render(link))
	fmt.Println(th.Muted.Render("  2. Бот пришлёт 6 цифр — введи их здесь."))
	fmt.Println()
	openURL(link)

	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	deadline := time.Now().Add(10 * time.Minute)
	for i := 0; ; i++ {
		if time.Now().After(deadline) {
			return errors.New("время входа вышло, запусти clawd login ещё раз")
		}
		p, _, err := post("poll", map[string]any{"id": id, "secret": secret}, "")
		if err == nil {
			switch str(p, "state") {
			case "sent":
				fmt.Print("\r\033[K")
				goto code
			case "denied":
				fmt.Print("\r\033[K")
				return errors.New("этого аккаунта нет в белом списке бота — попроси Чая добавить")
			case "expired":
				fmt.Print("\r\033[K")
				return errors.New("ссылка устарела, запусти clawd login ещё раз")
			}
		}
		fmt.Printf("\r  %s %s", th.Accent.Render(frames[i%len(frames)]), th.Muted.Render("жду, пока нажмёшь «Старт» в боте…"))
		time.Sleep(1500 * time.Millisecond)
	}
code:
	in := bufio.NewReader(os.Stdin)
	for {
		fmt.Print(th.Accent.Render("  ❯ ") + "Код из бота: ")
		line, err := in.ReadString('\n')
		if err != nil {
			return errors.New("вход отменён")
		}
		res, _, err := post("code", map[string]any{"id": id, "secret": secret, "code": strings.TrimSpace(line)}, "")
		if err != nil {
			return err
		}
		if tok := str(res, "token"); tok != "" {
			a := &Auth{Token: tok}
			if u, ok := res["user"].(map[string]any); ok {
				a.User = &User{ID: str(u, "id"), Name: str(u, "name"), Username: str(u, "username")}
			}
			if err := saveAuth(a); err != nil {
				return err
			}
			name := "друг"
			if a.User != nil && a.User.Name != "" {
				name = a.User.Name
			}
			fmt.Println()
			fmt.Println(th.Ok.Render("  ✓ ") + "Готово, " + th.Bold.Render(name) + ". Запусти " + th.Accent.Render("clawd") + ".")
			return nil
		}
		switch str(res, "error") {
		case "wrong":
			fmt.Println(th.Err.Render("  ✗ Не тот код.") + th.Muted.Render(" Осталось попыток: "+str(res, "left")))
		case "expired":
			return errors.New("код устарел или попытки кончились, запусти clawd login ещё раз")
		default:
			return errors.New(str(res, "error"))
		}
	}
}

func cmdLogout() error {
	a := loadAuth()
	if a == nil {
		fmt.Println("Ты и так не вошёл.")
		return nil
	}
	if a.From == "app" {
		fmt.Println("Сейчас используется вход приложения ClawdApp — выйди из аккаунта в самом приложении.")
		return nil
	}
	_, _, _ = post("logout", map[string]any{}, a.Token)
	_ = os.Remove(authFile())
	fmt.Println(theme().Ok.Render("✓ ") + "Вышел, ключ этого устройства отключён.")
	return nil
}

func cmdStatus() error {
	th := theme()
	a := loadAuth()
	fmt.Println(renderLogo(th))
	fmt.Println()
	row := func(k, v string) { fmt.Printf("  %s %s\n", th.Muted.Render(fmt.Sprintf("%-12s", k)), v) }
	row("Версия", version)
	row("Сервер", serverURL())
	if a == nil {
		row("Аккаунт", th.Err.Render("не вошёл")+th.Muted.Render(" — clawd login"))
		return nil
	}
	r, code, err := post("me", map[string]any{}, a.Token)
	if err != nil {
		row("Аккаунт", th.Err.Render("сервер недоступен: "+err.Error()))
		return nil
	}
	if code == 403 {
		row("Аккаунт", th.Err.Render("ключ отключён")+th.Muted.Render(" — clawd login"))
		return nil
	}
	if u, ok := r["user"].(map[string]any); ok {
		row("Аккаунт", th.Bold.Render(str(u, "name"))+th.Muted.Render(" @"+str(u, "username")))
	}
	src := map[string]string{"clawd": "свой вход clawd", "app": "вход приложения ClawdApp", "env": "CLAWD_TOKEN"}[a.From]
	row("Ключ", src)
	if devs, ok := r["devices"].([]any); ok {
		row("Устройства", fmt.Sprintf("%d", len(devs)))
		for _, d := range devs {
			m, _ := d.(map[string]any)
			cur := ""
			if b, _ := m["current"].(bool); b {
				cur = th.Ok.Render(" ← это")
			}
			fmt.Printf("  %s %s%s\n", strings.Repeat(" ", 12), th.Muted.Render("· ")+str(m, "device"), cur)
		}
	}
	return nil
}
