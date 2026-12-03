package main

// Запасной канал ChaiLink: если ClawdApp на этом ПК не на связи, clawd сам подключается к серверу ChaiLink
// под тем же id ПК — и Клод может работать с компом (команды, файлы, скриншот, буфер обмена).
// Пока ClawdApp на связи, сервер держит clawd «в запасе» и ничего ему не шлёт.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var (
	linkNotify func(string) // всплывашка в окне clawd
	linkOnce   sync.Once
)

// linkID — id этого ПК в ChaiLink: от ChaiLink/ClawdApp, если они тут стоят, иначе свой (clawd сам — агент ПК).
// own=true — свой id: ПК принадлежит тому, кто вошёл в clawd. Пусто — не Windows или выключено CLAWD_NO_LINK.
func linkID() string { id, _ := linkIDOwn(); return id }

func linkIDOwn() (string, bool) {
	if runtime.GOOS != "windows" || os.Getenv("CLAWD_NO_LINK") != "" {
		return "", false
	}
	la := os.Getenv("LOCALAPPDATA")
	if b, err := os.ReadFile(filepath.Join(la, "ChaiLink", "id")); err == nil && len(strings.TrimSpace(string(b))) >= 8 {
		return strings.TrimSpace(string(b)), false
	}
	f := filepath.Join(la, "Clawd", "link-id")
	if b, err := os.ReadFile(f); err == nil && len(strings.TrimSpace(string(b))) >= 8 {
		return strings.TrimSpace(string(b)), true
	}
	r := make([]byte, 16)
	if _, err := rand.Read(r); err != nil {
		return "", false
	}
	id := hex.EncodeToString(r)
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	if os.WriteFile(f, []byte(id), 0o600) != nil {
		return "", false
	}
	return id, true
}

// linkProof — sha256 ключа входа: по нему ChaiLink узнаёт, чей это ПК (как у ClawdApp).
func linkProof() string {
	a := loadAuth()
	if a == nil || a.Token == "" {
		return ""
	}
	h := sha256.Sum256([]byte(a.Token))
	return hex.EncodeToString(h[:])
}

var linkUp func(id string) // ПК на связи — сказать мозгу

func linkRun(url, key string) {
	id, own := linkIDOwn()
	if id == "" || url == "" || key == "" {
		return
	}
	linkOnce.Do(func() {
		// одно окно clawd на ПК держит канал к компу, остальные ждут: закроют то окно — следующее подхватит за пару секунд
		go func() {
			for {
				ln, err := net.Listen("tcp", "127.0.0.1:47619")
				if err == nil {
					defer ln.Close()
					linkLoop(url, key, id, own)
					return
				}
				time.Sleep(3 * time.Second)
			}
		}()
	})
}

func linkLoop(url, key, id string, own bool) {
	host, _ := os.Hostname()
	active := false
	for i := 0; ; i++ {
		ws, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err == nil {
			ws.SetReadLimit(64 << 20)
			var wmu sync.Mutex
			send := func(v any) {
				wmu.Lock()
				defer wmu.Unlock()
				_ = ws.WriteJSON(v)
			}
			ver := "clawd CLI " + version
			if !own {
				ver += " (ClawdApp не на связи)"
			}
			send(map[string]any{"type": "hello", "key": key, "id": id, "machine": host, "user": os.Getenv("USERNAME"),
				"os": "Windows", "admin": false, "version": ver, "standby": !own, "clawd": linkProof()})
			i = 0
			for {
				_, data, err := ws.ReadMessage()
				if err != nil {
					break
				}
				var m map[string]any
				if json.Unmarshal(data, &m) != nil {
					continue
				}
				switch m["type"] {
				case "denied":
					ws.Close()
					return
				case "welcome", "active":
					if !active && linkNotify != nil {
						if own {
							linkNotify("комп на связи — Клод может работать с ним через clawd")
						} else {
							linkNotify("ClawdApp не на связи — Клод работает с компом через clawd")
						}
					}
					if !active && linkUp != nil {
						linkUp(id)
					}
					active = true
				case "reserve":
					active = false
				case "call":
					go func(m map[string]any) {
						res, err := linkAction(fmt.Sprint(m["action"]), asMap(m["args"]))
						if err != nil {
							send(map[string]any{"type": "result", "id": m["id"], "ok": false, "error": err.Error()})
							return
						}
						res["type"], res["id"], res["ok"] = "result", m["id"], true
						send(res)
					}(m)
				}
			}
			ws.Close()
		}
		time.Sleep(time.Duration(min(i+1, 6)*5) * time.Second)
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func aStr(a map[string]any, k, def string) string {
	if s, ok := a[k].(string); ok && s != "" {
		return s
	}
	return def
}

func aInt(a map[string]any, k string, def int) int {
	if f, ok := a[k].(float64); ok {
		return int(f)
	}
	return def
}

var envRe = regexp.MustCompile(`%([A-Za-z0-9_()]+)%`)

func expandWin(p string) string {
	return envRe.ReplaceAllStringFunc(p, func(s string) string {
		if v := os.Getenv(s[1 : len(s)-1]); v != "" {
			return v
		}
		return s
	})
}

// ps — PowerShell без окна; вывод UTF-8.
func ps(script string, timeout int) (string, int) {
	wrapped := "$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;" + script
	u := make([]byte, 0, len(wrapped)*2)
	for _, r := range wrapped { // -EncodedCommand ждёт UTF-16LE
		if r > 0xFFFF {
			r -= 0x10000
			hi, lo := 0xD800+(r>>10), 0xDC00+(r&0x3FF)
			u = append(u, byte(hi), byte(hi>>8), byte(lo), byte(lo>>8))
			continue
		}
		u = append(u, byte(r), byte(r>>8))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(u))
	return runHidden(ctx, cmd)
}

func runHidden(ctx context.Context, cmd *exec.Cmd) (string, int) {
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &out, &out, nil
	hideWindow(cmd)
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String() + "\n[прервано по таймауту]", -1
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		return out.String() + "\n" + err.Error(), -1
	}
	return out.String(), code
}

const linkOnlyApp = "это умеет только ClawdApp, а сейчас вместо неё на связи clawd CLI (работают remote_run, файлы, " +
	"скриншот без меток, буфер обмена, zip). Можно перезапустить ClawdApp через remote_run."

func linkAction(action string, a map[string]any) (map[string]any, error) {
	switch action {
	case "ping", "status":
		return map[string]any{}, nil
	case "run":
		t := max(5, min(aInt(a, "timeout", 60), 900))
		cmdText := aStr(a, "command", "")
		if aStr(a, "shell", "powershell") == "cmd" {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t)*time.Second)
			defer cancel()
			out, code := runHidden(ctx, exec.CommandContext(ctx, "cmd.exe", "/c", cmdText))
			return map[string]any{"code": code, "output": out}, nil
		}
		out, code := ps(cmdText, t)
		return map[string]any{"code": code, "output": out}, nil
	case "info":
		out, _ := ps(`$o=Get-CimInstance Win32_OperatingSystem;$c=Get-CimInstance Win32_Processor|select -First 1
"Windows: $($o.Caption) $($o.Version)";"ЦП: $($c.Name)"
"ОЗУ: {0:N1} из {1:N1} ГБ свободно" -f ($o.FreePhysicalMemory/1MB),($o.TotalVisibleMemorySize/1MB)
"Работает: $([int]((Get-Date)-$o.LastBootUpTime).TotalHours) ч"
Get-PSDrive -PSProvider FileSystem|?{$_.Used}|%{"Диск $($_.Name): {0:N0} ГБ свободно из {1:N0}" -f ($_.Free/1GB),(($_.Used+$_.Free)/1GB)}
"ClawdApp: " + $(if(Get-Process ClawdApp -EA 0){"запущена, но не на связи"}else{"не запущена"})
"Топ по памяти:";Get-Process|sort WS -Desc|select -First 8|%{"  $($_.ProcessName) {0:N0} МБ" -f ($_.WS/1MB)}`, 60)
		return map[string]any{"text": "(через clawd CLI)\n" + out}, nil
	case "file_read":
		p := expandWin(aStr(a, "path", ""))
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("нет такого файла или папки: %s", p)
		}
		if st.IsDir() {
			ents, _ := os.ReadDir(p)
			items := []map[string]any{}
			for _, e := range ents {
				var sz int64
				if i, err := e.Info(); err == nil && !e.IsDir() {
					sz = i.Size()
				}
				items = append(items, map[string]any{"name": e.Name(), "dir": e.IsDir(), "size": sz})
			}
			return map[string]any{"path": p, "items": items}, nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		off := int64(aInt(a, "offset", 0))
		n := int64(aInt(a, "length", 8<<20))
		_, _ = f.Seek(off, io.SeekStart)
		buf := make([]byte, max(0, min(n, st.Size()-off)))
		k, _ := io.ReadFull(f, buf)
		return map[string]any{"name": filepath.Base(p), "size": st.Size(), "offset": off,
			"data": base64.StdEncoding.EncodeToString(buf[:k])}, nil
	case "file_write":
		p := expandWin(aStr(a, "path", ""))
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			p = filepath.Join(p, aStr(a, "name", "file"))
		}
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		data, err := base64.StdEncoding.DecodeString(aStr(a, "data", ""))
		if err != nil {
			return nil, err
		}
		off := int64(aInt(a, "offset", 0))
		fl := os.O_WRONLY | os.O_CREATE
		if off == 0 {
			fl |= os.O_TRUNC
		}
		f, err := os.OpenFile(p, fl, 0o644)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err := f.WriteAt(data, off); err != nil {
			return nil, err
		}
		return map[string]any{"saved": p}, nil
	case "clipboard":
		if aStr(a, "op", "get") == "set" {
			b := base64.StdEncoding.EncodeToString([]byte(aStr(a, "text", "")))
			ps("Set-Clipboard -Value ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('"+b+"')))", 20)
			return map[string]any{"text": "положил в буфер"}, nil
		}
		out, _ := ps("Get-Clipboard -Raw", 20)
		out = strings.TrimRight(out, "\r\n")
		return map[string]any{"text": out, "empty": out == ""}, nil
	case "zip":
		src := expandWin(aStr(a, "path", ""))
		dst := filepath.Join(os.TempDir(), "chailink_out.zip")
		out, code := ps(fmt.Sprintf("Remove-Item -LiteralPath '%s' -EA 0; Compress-Archive -LiteralPath '%s' -DestinationPath '%s' -Force",
			psq(dst), psq(src), psq(dst)), 170)
		if code != 0 {
			return nil, errors.New(strings.TrimSpace(out))
		}
		return map[string]any{"path": dst}, nil
	case "unzip":
		src, dst := expandWin(aStr(a, "path", "")), expandWin(aStr(a, "dest", ""))
		out, code := ps(fmt.Sprintf("Expand-Archive -LiteralPath '%s' -DestinationPath '%s' -Force; Remove-Item -LiteralPath '%s' -EA 0",
			psq(src), psq(dst), psq(src)), 170)
		if code != 0 {
			return nil, errors.New(strings.TrimSpace(out))
		}
		return map[string]any{"text": "распаковал в " + dst}, nil
	case "see":
		tmp := filepath.Join(os.TempDir(), "clawd_see.jpg")
		out, code := ps(`Add-Type -AssemblyName System.Windows.Forms,System.Drawing
Add-Type 'using System.Runtime.InteropServices;public class D{[DllImport("user32.dll")]public static extern bool SetProcessDPIAware();}';[D]::SetProcessDPIAware()|Out-Null
$b=[Windows.Forms.SystemInformation]::VirtualScreen;$i=New-Object Drawing.Bitmap $b.Width,$b.Height
$g=[Drawing.Graphics]::FromImage($i);$g.CopyFromScreen($b.Left,$b.Top,0,0,$i.Size)
$k=[Math]::Min(1.0,1600/$b.Width);$w=[int]($b.Width*$k);$h=[int]($b.Height*$k)
$s=New-Object Drawing.Bitmap $w,$h;$q=[Drawing.Graphics]::FromImage($s);$q.InterpolationMode='HighQualityBicubic';$q.DrawImage($i,0,0,$w,$h)
$e=[Drawing.Imaging.ImageCodecInfo]::GetImageEncoders()|?{$_.MimeType -eq 'image/jpeg'};$p=New-Object Drawing.Imaging.EncoderParameters 1
$p.Param[0]=New-Object Drawing.Imaging.EncoderParameter ([Drawing.Imaging.Encoder]::Quality),[long]80
$s.Save('`+psq(tmp)+`',$e,$p);"$($b.Width)x$($b.Height)"`, 40)
		if code != 0 {
			return nil, errors.New("скриншот не вышел: " + strings.TrimSpace(out))
		}
		data, err := os.ReadFile(tmp)
		if err != nil {
			return nil, err
		}
		return map[string]any{"text": "весь экран " + strings.TrimSpace(out) + " (через clawd CLI — без меток, remote_do недоступен)",
			"jpeg": base64.StdEncoding.EncodeToString(data)}, nil
	}
	return nil, errors.New(action + ": " + linkOnlyApp)
}

func psq(s string) string { return strings.ReplaceAll(s, "'", "''") }
