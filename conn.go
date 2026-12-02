package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Ev — сообщение от мозга ({"t": "...", ...}).
type Ev map[string]any

func (e Ev) T() string          { return str(e, "t") }
func (e Ev) S(k string) string  { return str(e, k) }
func (e Ev) F(k string) float64 { f, _ := e[k].(float64); return f }
func (e Ev) B(k string) bool    { b, _ := e[k].(bool); return b }
func (e Ev) L(k string) []any   { l, _ := e[k].([]any); return l }

// Conn — подключение к мозгу ClawdApp, с переподключением.
type Conn struct {
	key    string
	mu     sync.Mutex
	ws     *websocket.Conn
	Events chan Ev
	closed bool
}

// winID — id этого окна clawd: переподключения попадают к тому же Клоду, другие окна — к своим.
var winID = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

var skipPerms bool // --dangerously-skip-permissions

var ErrAuth = errors.New("ключ не принят — войди заново: clawd login")

func dial(key string) (*websocket.Conn, error) {
	u, err := url.Parse(serverURL())
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("role", "cli")
	q.Set("win", winID) // своё окно — свой Клод на сервере
	if skipPerms {
		q.Set("yolo", "1")
	}
	if id := linkID(); id != "" {
		q.Set("pc", id) // этот ПК в ChaiLink — Клод работает с ним
	}
	u.RawQuery = q.Encode()
	h := http.Header{}
	h.Set("X-K", key)
	h.Set("User-Agent", "clawd-cli/"+version)
	d := websocket.Dialer{HandshakeTimeout: 15 * time.Second, Proxy: http.ProxyFromEnvironment}
	ws, resp, err := d.Dial(u.String(), h)
	if err != nil {
		if resp != nil && resp.StatusCode == 403 {
			return nil, ErrAuth
		}
		return nil, err
	}
	ws.SetReadLimit(64 << 20)
	return ws, nil
}

func Connect(key string) (*Conn, error) {
	ws, err := dial(key)
	if err != nil {
		return nil, err
	}
	c := &Conn{key: key, ws: ws, Events: make(chan Ev, 256)}
	go c.loop()
	return c, nil
}

func (c *Conn) loop() {
	for {
		c.mu.Lock()
		ws := c.ws
		c.mu.Unlock()
		for {
			typ, data, err := ws.ReadMessage()
			if err != nil {
				break
			}
			if typ != websocket.TextMessage {
				continue // звук ответа (mp3) терминалу не нужен
			}
			var e Ev
			if json.Unmarshal(data, &e) == nil {
				c.Events <- e
			}
		}
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			close(c.Events)
			return
		}
		c.mu.Unlock()
		c.Events <- Ev{"t": "_conn", "up": false}
		auth := 0
		for i := 0; ; i++ {
			time.Sleep(time.Duration(min(i+1, 5)) * time.Second)
			nws, err := dial(c.key)
			if errors.Is(err, ErrAuth) { // старый прокси отвечал 403 и на перезапуск сервера — не сдаёмся с первого раза
				if auth++; auth >= 6 {
					c.Events <- Ev{"t": "_fatal", "text": err.Error()}
					return
				}
				continue
			}
			if err == nil {
				c.mu.Lock()
				c.ws = nws
				c.mu.Unlock()
				c.Events <- Ev{"t": "_conn", "up": true}
				break
			}
		}
	}
}

func (c *Conn) Send(m map[string]any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ws == nil {
		return fmt.Errorf("нет связи")
	}
	_ = c.ws.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return c.ws.WriteJSON(m)
}

func (c *Conn) Close() {
	c.mu.Lock()
	c.closed = true
	if c.ws != nil {
		_ = c.ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		_ = c.ws.Close()
	}
	c.mu.Unlock()
}

// wait — ждать событие нужного типа (для одноразовых команд).
func (c *Conn) wait(timeout time.Duration, types ...string) (Ev, error) {
	tm := time.After(timeout)
	for {
		select {
		case e, ok := <-c.Events:
			if !ok {
				return nil, errors.New("соединение закрыто")
			}
			if e.T() == "_fatal" {
				return nil, errors.New(e.S("text"))
			}
			for _, t := range types {
				if e.T() == t {
					return e, nil
				}
			}
		case <-tm:
			return nil, errors.New("мозг не ответил вовремя")
		}
	}
}

func mustConnect() (*Conn, error) {
	a := loadAuth()
	if a == nil {
		return nil, errors.New("ты ещё не вошёл — запусти: clawd login")
	}
	c, err := Connect(a.Token)
	for i := 0; i < 4 && errors.Is(err, ErrAuth); i++ { // сервер мог перезапускаться — переспросить, прежде чем гнать на вход
		time.Sleep(2 * time.Second)
		c, err = Connect(a.Token)
	}
	if err != nil {
		if errors.Is(err, ErrAuth) {
			return nil, err
		}
		return nil, fmt.Errorf("не достучался до мозга (%s): %w", serverURL(), err)
	}
	return c, nil
}
