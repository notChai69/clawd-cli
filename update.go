package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Релизы лежат на GitHub; сервер ClawdApp — запасной источник.
const repo = "notChai69/clawd-cli"

func baseName(p string) string { return filepath.Base(p) }
func b64(b []byte) string      { return base64.StdEncoding.EncodeToString(b) }

func newer(a, b string) bool { // a > b
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

type manifest struct {
	Version string            `json:"version"`
	Notes   string            `json:"notes"`
	Sha256  map[string]string `json:"sha256"`
	from    string            // откуда качать файлы
}

// assetName — файл релиза под эту систему: clawd-windows-amd64.exe, clawd-linux-arm64, clawd-darwin-arm64…
func assetName() string {
	n := "clawd-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

func fallbackBase() string { return strings.TrimSuffix(apiBase(), "auth/") + "dl/" }

func getJSON(cl *http.Client, url string, v any) error {
	r, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("%s: %d", url, r.StatusCode)
	}
	return json.NewDecoder(r.Body).Decode(v)
}

// latest — что сейчас последнее: сначала GitHub, если он недоступен — сервер.
func latest(timeout time.Duration) (*manifest, error) {
	cl := &http.Client{Timeout: timeout}
	var m manifest
	err := getJSON(cl, "https://github.com/"+repo+"/releases/latest/download/clawd-cli.json", &m)
	if err == nil && m.Version != "" {
		m.from = "gh"
		return &m, nil
	}
	var m2 manifest
	if err2 := getJSON(cl, fallbackBase()+"clawd-cli.json", &m2); err2 == nil && m2.Version != "" {
		m2.from = "srv"
		return &m2, nil
	}
	if err == nil {
		err = errors.New("пустой ответ о версии")
	}
	return nil, err
}

func (m *manifest) urls() []string {
	gh := "https://github.com/" + repo + "/releases/download/v" + m.Version + "/" + assetName()
	old := fallbackBase() + "clawd-" + m.Version
	if runtime.GOOS == "windows" {
		old += ".exe"
	} else {
		old += "-linux"
	}
	if m.from == "srv" {
		return []string{old, gh}
	}
	return []string{gh, old}
}

// applyUpdate — скачать новую версию и подменить свой exe (запущенный exe на Windows можно переименовать, но не перезаписать).
func applyUpdate(m *manifest) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	tmp := exe + ".new"
	cl := &http.Client{Timeout: 10 * time.Minute}
	var last error
	ok := false
	for _, u := range m.urls() {
		if runtime.GOOS != "windows" && runtime.GOOS != "linux" && !strings.Contains(u, "github.com") {
			continue // сервер держит только Windows и Linux
		}
		if last = download(cl, u, tmp, m.Sha256[assetName()]); last == nil {
			ok = true
			break
		}
	}
	if !ok {
		_ = os.Remove(tmp)
		return last
	}
	old := exe + ".old"
	if os.Remove(old) != nil && fileExists(old) { // старый ещё запущен в другом окне — берём свободное имя
		old = fmt.Sprintf("%s.old%d", exe, time.Now().UnixNano()%100000)
	}
	if err := os.Rename(exe, old); err != nil {
		return errors.New("не смог заменить файл: " + err.Error())
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func download(cl *http.Client, url, dst, want string) error {
	r, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("нет файла (%d): %s", r.StatusCode, url)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), r.Body)
	f.Close()
	if err != nil {
		return err
	}
	if want != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		return errors.New("файл скачался битым (не сошлась контрольная сумма)")
	}
	return nil
}

func cmdUpdate() error {
	th := theme()
	m, err := latest(20 * time.Second)
	if err != nil {
		return err
	}
	if !newer(m.Version, version) {
		fmt.Println(th.Ok.Render("✓ ") + "У тебя последняя версия " + version)
		return nil
	}
	fmt.Println(th.Muted.Render("Качаю " + version + " → " + m.Version + "…"))
	if err := applyUpdate(m); err != nil {
		return err
	}
	fmt.Println(th.Ok.Render("✓ ") + "Обновил до " + m.Version)
	if m.Notes != "" {
		fmt.Println(th.Muted.Render("  " + m.Notes))
	}
	return nil
}

func init() { // убрать старый exe после обновления
	if exe, err := os.Executable(); err == nil {
		olds, _ := filepath.Glob(exe + ".old*")
		for _, o := range olds {
			_ = os.Remove(o)
		}
	}
}
