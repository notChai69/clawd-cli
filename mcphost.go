package main

// MCP-серверы на этом ПК (Blender, Roblox Studio, свои) — как McpHost.cs в ClawdApp, но в clawd.
// Если ClawdApp закрыт, мозг шлёт вызовы программ с ПК (op "mcp") в окно clawd, и clawd сам держит серверы.
// Настройки те же, что у ClawdApp: %APPDATA%\ClawdBuddy\mcp.json
//   {"servers": {"имя": {command,args,env,cwd | url,headers; on, title, needs:{process,port,hint}}}}

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type mcpSrv struct {
	name    string
	cfg     map[string]any
	mu      sync.Mutex // запуск/остановка
	wmu     sync.Mutex // запись в stdin
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	status  string // off / starting / ok / error
	errText string
	instr   string
	info    string
	tools   []any
	seq     int64
	pmu     sync.Mutex
	pend    map[int64]chan mcpReply
	session string
	logs    []string
}

type mcpReply struct {
	res any
	err error
}

var (
	mcpMu   sync.Mutex
	mcpAll  = map[string]*mcpSrv{}
	mcpMod  time.Time
	mcpHTTP = &http.Client{}
)

func mcpCfgFile() string {
	d := os.Getenv("APPDATA")
	if d == "" {
		d, _ = os.UserConfigDir()
	}
	return filepath.Join(d, "ClawdBuddy", "mcp.json")
}

func mcpReadCfg() map[string]any {
	c := map[string]any{}
	if b, err := os.ReadFile(mcpCfgFile()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func mcpWriteCfg(c map[string]any) error {
	f := mcpCfgFile()
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	if b, err := os.ReadFile(f); err == nil {
		_ = os.WriteFile(f+".bak", b, 0o600)
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(f, b, 0o600)
}

func mcpServers(c map[string]any) map[string]any {
	if s, ok := c["servers"].(map[string]any); ok {
		return s
	}
	s := map[string]any{}
	c["servers"] = s
	return s
}

// mcpLoad — перечитать mcp.json, если он поменялся (ClawdApp мог добавить сервер).
func mcpLoad() {
	st, err := os.Stat(mcpCfgFile())
	mcpMu.Lock()
	defer mcpMu.Unlock()
	if err != nil || st.ModTime().Equal(mcpMod) {
		return
	}
	mcpMod = st.ModTime()
	servers := mcpServers(mcpReadCfg())
	for name, v := range servers {
		cfg, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if old, ok := mcpAll[name]; ok {
			if js(old.cfg) == js(cfg) {
				continue
			}
			old.kill(true)
		}
		mcpAll[name] = &mcpSrv{name: name, cfg: cfg, status: "off", pend: map[int64]chan mcpReply{}}
	}
	for name, s := range mcpAll {
		if _, ok := servers[name]; !ok {
			s.kill(true)
			delete(mcpAll, name)
		}
	}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func mcpGet(name string) (*mcpSrv, error) {
	mcpLoad()
	mcpMu.Lock()
	defer mcpMu.Unlock()
	if s, ok := mcpAll[name]; ok {
		return s, nil
	}
	names := make([]string, 0, len(mcpAll))
	for n := range mcpAll {
		names = append(names, n)
	}
	sort.Strings(names)
	return nil, fmt.Errorf("на ПК нет MCP «%s». Есть: %s", name, strings.Join(names, ", "))
}

func (s *mcpSrv) on() bool    { b, ok := s.cfg["on"].(bool); return !ok || b }
func (s *mcpSrv) isHTTP() bool { u, _ := s.cfg["url"].(string); return u != "" }
func (s *mcpSrv) title() string {
	if t, _ := s.cfg["title"].(string); t != "" {
		return t
	}
	return s.name
}
func (s *mcpSrv) needs() map[string]any { n, _ := s.cfg["needs"].(map[string]any); return n }
func (s *mcpSrv) hint() string          { h, _ := s.needs()["hint"].(string); return h }

func (s *mcpSrv) note(t string) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if len(t) > 400 {
		t = t[:400]
	}
	s.logs = append(s.logs, time.Now().Format("15:04:05 ")+t)
	if len(s.logs) > 200 {
		s.logs = s.logs[len(s.logs)-200:]
	}
}

// appState — открыта ли программа, нужная серверу: "" (ничего не нужно) / open / closed / waiting.
func (s *mcpSrv) appState() string {
	n := s.needs()
	if n == nil {
		return ""
	}
	if p, _ := n["process"].(string); p != "" && !procRunning(strings.TrimSuffix(p, ".exe")) {
		return "closed"
	}
	if port, ok := n["port"].(float64); ok && port > 0 {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", int(port)), 250*time.Millisecond)
		if err != nil {
			return "waiting"
		}
		c.Close()
	}
	return "open"
}

func (s *mcpSrv) alive() bool {
	return s.status == "ok" && (s.isHTTP() || (s.cmd != nil && s.cmd.ProcessState == nil))
}

func (s *mcpSrv) ensure() {
	if s.alive() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.alive() {
		return
	}
	s.kill(false)
	s.status, s.errText = "starting", ""
	err := func() error {
		if !s.isHTTP() {
			if err := s.spawn(); err != nil {
				return err
			}
		}
		r, err := s.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"roots": map[string]any{}},
			"clientInfo": map[string]any{"name": "clawd", "version": version}}, 90)
		if err != nil {
			return err
		}
		rm, _ := r.(map[string]any)
		s.instr, _ = rm["instructions"].(string)
		if si, ok := rm["serverInfo"].(map[string]any); ok {
			s.info = strings.TrimSpace(fmt.Sprint(si["name"], " ", si["version"]))
		}
		_ = s.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
		return s.loadTools()
	}()
	if err != nil {
		s.status, s.errText = "error", err.Error()
		s.note("ошибка: " + err.Error())
		s.kill(false)
		return
	}
	s.status = "ok"
	s.note(fmt.Sprintf("готов: %d инструментов", len(s.tools)))
}

func (s *mcpSrv) loadTools() error {
	var tools []any
	cursor := ""
	for i := 0; i < 20; i++ {
		p := map[string]any{}
		if cursor != "" {
			p["cursor"] = cursor
		}
		r, err := s.rpc("tools/list", p, 60)
		if err != nil {
			return err
		}
		rm, _ := r.(map[string]any)
		if l, ok := rm["tools"].([]any); ok {
			tools = append(tools, l...)
		}
		cursor, _ = rm["nextCursor"].(string)
		if cursor == "" {
			break
		}
	}
	s.tools = tools
	return nil
}


func expandAll(x string) string { return os.ExpandEnv(expandWin(x)) }

func (s *mcpSrv) spawn() error {
	cmdName := expandAll(fmt.Sprint(s.cfg["command"]))
	var args []string
	if l, ok := s.cfg["args"].([]any); ok {
		for _, a := range l {
			args = append(args, expandAll(fmt.Sprint(a)))
		}
	}
	// npx/uvx/.cmd/.bat — только через cmd, как в Claude Desktop и ClawdApp
	path := cmdName
	if !strings.ContainsAny(cmdName, `\/`) {
		if p, err := exec.LookPath(cmdName); err == nil {
			path = p
		} else if home, _ := os.UserHomeDir(); home != "" {
			for _, ext := range []string{".exe", ".cmd", ".bat", ""} {
				if f := filepath.Join(home, ".local", "bin", cmdName+ext); fileExists(f) {
					path = f
					break
				}
			}
		}
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".cmd" || ext == ".bat" {
		args = append([]string{"/d", "/s", "/c", path}, args...)
		path = "cmd.exe"
	}
	c := exec.Command(path, args...)
	hideWindow(c)
	if cwd := expandAll(fmt.Sprint(s.cfg["cwd"])); s.cfg["cwd"] != nil && dirExists(cwd) {
		c.Dir = cwd
	} else {
		c.Dir, _ = os.UserHomeDir()
	}
	env := append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	if e, ok := s.cfg["env"].(map[string]any); ok {
		for k, v := range e {
			env = append(env, k+"="+expandAll(fmt.Sprint(v)))
		}
	}
	c.Env = env
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	errp, err := c.StderrPipe()
	if err != nil {
		return err
	}
	s.note("→ " + path + " " + strings.Join(args, " "))
	if err := c.Start(); err != nil {
		return fmt.Errorf("не запустился: %v", err)
	}
	jobAdd(c.Process.Pid) // закроют окно clawd — сервер умрёт вместе с ним
	s.cmd, s.stdin = c, in
	go func() {
		sc := bufio.NewScanner(errp)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			if t := sc.Text(); t != "" {
				s.note(t)
			}
		}
	}()
	go func() {
		r := bufio.NewReaderSize(out, 1<<20)
		for {
			line, err := r.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				var m any
				if json.Unmarshal(line, &m) != nil {
					s.note("не JSON: " + string(line[:min(len(line), 200)]))
				} else {
					s.incoming(m)
				}
			}
			if err != nil {
				break
			}
		}
		_ = c.Wait()
		s.failAll(errors.New("сервер закрылся"))
		if s.cmd == c && s.status == "ok" {
			s.status, s.errText = "error", "процесс завершился"
			s.note("процесс завершился")
		}
	}()
	return nil
}

func (s *mcpSrv) failAll(err error) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	for id, ch := range s.pend {
		ch <- mcpReply{err: err}
		delete(s.pend, id)
	}
}

func (s *mcpSrv) incoming(m any) {
	if arr, ok := m.([]any); ok {
		for _, x := range arr {
			s.incoming(x)
		}
		return
	}
	mm, ok := m.(map[string]any)
	if !ok {
		return
	}
	id, hasID := mm["id"]
	method, _ := mm["method"].(string)
	if method == "" && hasID {
		f, _ := id.(float64)
		s.pmu.Lock()
		ch, ok := s.pend[int64(f)]
		delete(s.pend, int64(f))
		s.pmu.Unlock()
		if ok {
			if e, ok := mm["error"].(map[string]any); ok {
				msg, _ := e["message"].(string)
				if msg == "" {
					msg = js(e)
				}
				ch <- mcpReply{err: errors.New(msg)}
			} else {
				ch <- mcpReply{res: mm["result"]}
			}
		}
		return
	}
	switch method {
	case "notifications/tools/list_changed":
		go func() { _ = s.loadTools() }()
		return
	case "notifications/message":
		s.note("лог: " + js(mm["params"]))
		return
	}
	if !hasID {
		return
	}
	res := map[string]any{"jsonrpc": "2.0", "id": id}
	switch method {
	case "ping":
		res["result"] = map[string]any{}
	case "roots/list":
		res["result"] = map[string]any{"roots": []any{}}
	default:
		res["error"] = map[string]any{"code": -32601, "message": "не поддерживается"}
	}
	go func() { _ = s.write(res) }()
}

func (s *mcpSrv) write(msg map[string]any) error {
	if s.isHTTP() {
		return s.post(msg)
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.stdin == nil {
		return errors.New("сервер не запущен")
	}
	b, _ := json.Marshal(msg)
	_, err := s.stdin.Write(append(b, '\n'))
	return err
}

func (s *mcpSrv) rpc(method string, params map[string]any, timeout int) (any, error) {
	s.pmu.Lock()
	s.seq++
	id := s.seq
	ch := make(chan mcpReply, 1)
	s.pend[id] = ch
	s.pmu.Unlock()
	defer func() { s.pmu.Lock(); delete(s.pend, id); s.pmu.Unlock() }()
	if err := s.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	timeout = max(5, min(timeout, 900))
	select {
	case r := <-ch:
		return r.res, r.err
	case <-time.After(time.Duration(timeout) * time.Second):
		return nil, fmt.Errorf("%s: нет ответа за %d с", method, timeout)
	}
}

// post — Streamable HTTP: ответ либо JSON, либо поток SSE до нашего id.
func (s *mcpSrv) post(msg map[string]any) error {
	b, _ := json.Marshal(msg)
	req, err := http.NewRequest("POST", expandAll(fmt.Sprint(s.cfg["url"])), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.session != "" {
		req.Header.Set("Mcp-Session-Id", s.session)
	}
	if h, ok := s.cfg["headers"].(map[string]any); ok {
		for k, v := range h {
			req.Header.Set(k, expandAll(fmt.Sprint(v)))
		}
	}
	r, err := mcpHTTP.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
		s.session = sid
	}
	if r.StatusCode == 202 {
		return nil
	}
	if r.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 300))
		return fmt.Errorf("HTTP %d: %s", r.StatusCode, body)
	}
	if strings.Contains(r.Header.Get("Content-Type"), "event-stream") {
		sc := bufio.NewScanner(r.Body)
		sc.Buffer(make([]byte, 64<<10), 64<<20)
		var data strings.Builder
		id, _ := msg["id"].(int64)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				data.WriteString(strings.TrimSpace(line[5:]))
			} else if line == "" && data.Len() > 0 {
				var m any
				if json.Unmarshal([]byte(data.String()), &m) == nil {
					s.incoming(m)
				}
				data.Reset()
				if id != 0 {
					s.pmu.Lock()
					_, waiting := s.pend[id]
					s.pmu.Unlock()
					if !waiting {
						break
					}
				}
			}
		}
		return nil
	}
	body, _ := io.ReadAll(r.Body)
	if len(bytes.TrimSpace(body)) > 0 {
		var m any
		if json.Unmarshal(body, &m) == nil {
			s.incoming(m)
		}
	}
	return nil
}

func (s *mcpSrv) kill(clear bool) {
	if s.cmd != nil && s.cmd.Process != nil {
		killTree(s.cmd.Process.Pid)
		_ = s.cmd.Process.Kill()
	}
	s.cmd, s.stdin, s.session = nil, nil, ""
	s.failAll(errors.New("сервер остановлен"))
	if clear {
		s.tools = nil
	}
}

func (s *mcpSrv) one(full bool) map[string]any {
	kind := "stdio"
	if s.isHTTP() {
		kind = "http"
	}
	var envKeys []string
	if e, ok := s.cfg["env"].(map[string]any); ok {
		for k := range e {
			envKeys = append(envKeys, k)
		}
	}
	o := map[string]any{"name": s.name, "on": s.on(), "status": s.status, "error": s.errText, "kind": kind, "title": s.title(),
		"hint": s.hint(), "needs": s.cfg["needs"], "command": s.cfg["command"], "args": s.cfg["args"], "url": s.cfg["url"],
		"env": envKeys, "info": s.info, "count": len(s.tools), "app": s.appState(), "via": "clawd"}
	if full {
		var ts []map[string]any
		for _, t := range s.tools {
			tm, _ := t.(map[string]any)
			ts = append(ts, map[string]any{"name": tm["name"], "description": tm["description"]})
		}
		o["tools"] = ts
	}
	return o
}

// mcpOp — то же, что McpHost.Op в ClawdApp: list / tools / call / set / toggle / restart / remove / log.
func mcpOp(a map[string]any) (any, error) {
	do := aStr(a, "do", "list")
	name := aStr(a, "server", aStr(a, "name", ""))
	switch do {
	case "list":
		mcpLoad()
		mcpMu.Lock()
		var out []any
		names := make([]string, 0, len(mcpAll))
		for n := range mcpAll {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, mcpAll[n].one(a["full"] == true))
		}
		mcpMu.Unlock()
		return out, nil
	case "tools":
		s, err := mcpGet(name)
		if err != nil {
			return nil, err
		}
		s.ensure()
		return map[string]any{"server": s.name, "status": s.status, "error": s.errText, "instructions": s.instr, "info": s.info, "tools": s.tools}, nil
	case "call":
		s, err := mcpGet(name)
		if err != nil {
			return nil, err
		}
		if !s.on() {
			return nil, fmt.Errorf("MCP «%s» выключен (в ClawdApp — кнопка 🔌 у поля чата)", name)
		}
		switch s.appState() {
		case "closed":
			return nil, errors.New(strings.TrimSpace(s.title() + " не открыт(а) на ПК — попроси открыть. " + s.hint()))
		case "waiting":
			return nil, errors.New(strings.TrimSpace(fmt.Sprintf("%s открыт(а), но не отвечает на порту %v. %s", s.title(), s.needs()["port"], s.hint())))
		}
		s.ensure()
		if s.status != "ok" {
			return nil, fmt.Errorf("MCP «%s» не запустился: %s", name, s.errText)
		}
		args, _ := a["arguments"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		return s.rpc("tools/call", map[string]any{"name": aStr(a, "tool", ""), "arguments": args}, aInt(a, "timeout", 300))
	case "set":
		if !regexp.MustCompile(`^[A-Za-z0-9_\-]{1,40}$`).MatchString(name) {
			return nil, errors.New("имя: латиница, цифры, _ и -, до 40 символов")
		}
		cfg, _ := a["cfg"].(map[string]any)
		if cfg == nil || (aStr(cfg, "command", "") == "" && aStr(cfg, "url", "") == "") {
			return nil, errors.New("нужна команда или адрес")
		}
		c := mcpReadCfg()
		mcpServers(c)[name] = cfg
		if err := mcpWriteCfg(c); err != nil {
			return nil, err
		}
		s, err := mcpGet(name)
		if err != nil {
			return nil, err
		}
		if s.on() {
			s.ensure()
		}
		return s.one(true), nil
	case "toggle", "restart":
		s, err := mcpGet(name)
		if err != nil {
			return nil, err
		}
		if do == "toggle" {
			on := !s.on()
			if b, ok := a["on"].(bool); ok {
				on = b
			}
			c := mcpReadCfg()
			if o, ok := mcpServers(c)[name].(map[string]any); ok {
				o["on"] = on
				_ = mcpWriteCfg(c)
			}
			s.cfg["on"] = on
			mcpMu.Lock()
			if st, err := os.Stat(mcpCfgFile()); err == nil {
				mcpMod = st.ModTime()
			}
			mcpMu.Unlock()
		}
		s.mu.Lock()
		s.kill(true)
		s.status = "off"
		s.mu.Unlock()
		if s.on() {
			s.ensure()
		}
		return s.one(true), nil
	case "remove":
		c := mcpReadCfg()
		delete(mcpServers(c), name)
		if err := mcpWriteCfg(c); err != nil {
			return nil, err
		}
		mcpLoad()
		return true, nil
	case "log":
		s, err := mcpGet(name)
		if err != nil {
			return nil, err
		}
		s.pmu.Lock()
		defer s.pmu.Unlock()
		return strings.Join(s.logs, "\n"), nil
	}
	return nil, errors.New("нет операции mcp " + do)
}

func mcpKillAll() {
	mcpMu.Lock()
	defer mcpMu.Unlock()
	for _, s := range mcpAll {
		s.kill(true)
	}
}

func dirExists(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }

// mcpServe — ответить мозгу на {"t":"app","op":"mcp"} так же, как ClawdApp.
func mcpServe(c *Conn, e Ev) {
	args, _ := e["args"].(map[string]any)
	res, err := mcpOp(args)
	if err != nil {
		_ = c.Send(map[string]any{"t": "appres", "id": e["id"], "ok": false, "error": err.Error()})
		return
	}
	_ = c.Send(map[string]any{"t": "appres", "id": e["id"], "ok": true, "data": res})
}

// mcpAnnounce — сказать мозгу, какие программы включены (мозг возьмёт, только если ClawdApp закрыт).
func mcpAnnounce(c *Conn) {
	mcpLoad()
	mcpMu.Lock()
	on := []string{}
	for n, s := range mcpAll {
		if s.on() {
			on = append(on, n)
		}
	}
	mcpMu.Unlock()
	if len(on) > 0 {
		sort.Strings(on)
		_ = c.Send(map[string]any{"t": "mcp_state", "on": on})
	}
}
