package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// Вопрос Клода (разрешение, ask) в режиме clawd -p: спрашиваем в консоли, если она есть; без консоли — сразу отказ с причиной,
// чтобы Клод не висел до таймаута (раньше -p молча игнорировал ask, и remote_run ждал 5 минут).
func printAsk(c *Conn, e Ev) {
	a := parseAsk(e)
	if a == nil {
		return
	}
	skip := func(why string) {
		_ = c.Send(map[string]any{"t": "appres", "id": a.id, "ok": true, "data": map[string]any{"skipped": true, "why": why}})
	}
	ttyName := "/dev/tty"
	if runtime.GOOS == "windows" {
		ttyName = "CONIN$"
	}
	in, err := os.Open(ttyName)
	if err != nil {
		skip("clawd -p запущен без консоли и не может спросить разрешение. Запусти с --yolo или спроси в обычном окне clawd.")
		fmt.Fprintln(os.Stderr, "✗ Клод спросил разрешение, но консоли нет — отказано (нужен --yolo)")
		return
	}
	defer in.Close()
	rd := bufio.NewReader(in)
	var ans []any
	for _, q := range a.qs {
		fmt.Fprintln(os.Stderr, "\n? "+q.Q)
		for i, o := range q.Opts {
			line := fmt.Sprintf("  %d) %s", i+1, o.Label)
			if o.Desc != "" {
				line += " — " + o.Desc
			}
			fmt.Fprintln(os.Stderr, line)
		}
		hint := "номер"
		if q.Multi {
			hint = "номера через запятую"
		}
		if q.Other {
			hint += " или свой ответ"
		}
		fmt.Fprint(os.Stderr, "> ("+hint+", пусто — пропустить): ")
		s, err := rd.ReadString('\n')
		s = strings.TrimSpace(s)
		if err != nil && s == "" || s == "" {
			skip("не ответил")
			return
		}
		var sel []string
		text := ""
		for _, p := range strings.Split(s, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err == nil && n >= 1 && n <= len(q.Opts) {
				sel = append(sel, q.Opts[n-1].Label)
				if !q.Multi {
					break
				}
			} else {
				sel, text = nil, s
				break
			}
		}
		ans = append(ans, map[string]any{"question": q.Q, "selected": sel, "text": text})
	}
	_ = c.Send(map[string]any{"t": "appres", "id": a.id, "ok": true, "data": map[string]any{"answers": ans}})
}
