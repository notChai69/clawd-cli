package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// История ввода (↑/↓, сохраняется между запусками, команды тоже) и отмена правок поля ввода (Ctrl+Z / Ctrl+Y).

type undoSnap struct {
	v        string
	row, col int
}

func histFile() string { return filepath.Join(dataDir(), "history.txt") }

func loadHist() []string {
	b, err := os.ReadFile(histFile())
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(b), "\x1e") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, ln)
		}
	}
	return out
}

func (m *model) addHist(text string) {
	text = strings.TrimRight(text, " \n")
	if strings.TrimSpace(text) == "" {
		return
	}
	if n := len(m.hist); n > 0 && m.hist[n-1] == text {
		m.histIdx = -1
		return
	}
	m.hist = append(m.hist, text)
	if len(m.hist) > 500 {
		m.hist = m.hist[len(m.hist)-500:]
	}
	m.histIdx = -1
	_ = os.WriteFile(histFile(), []byte(strings.Join(m.hist, "\x1e")), 0o600)
}

func (m *model) snap() undoSnap {
	r, c := m.ta.Pos()
	return undoSnap{m.ta.Value(), r, c}
}

func (m *model) restore(s undoSnap) {
	m.ta.SetValue(s.v)
	m.ta.SetPos(s.row, s.col)
}

// pushUndo — запомнить состояние до правки. Подряд набранные буквы — одним шагом (пока пауза < 1 с).
func (m *model) pushUndo(pre undoSnap) {
	now := m.ta.Value()
	typed := len([]rune(now)) == len([]rune(pre.v))+1 // одна буква
	if typed && time.Since(m.undoT) < time.Second && len(m.undo) > 0 && !strings.HasSuffix(now, " ") {
		m.undoT = time.Now()
		return
	}
	m.undo = append(m.undo, pre)
	if len(m.undo) > 200 {
		m.undo = m.undo[1:]
	}
	m.redo = nil
	m.undoT = time.Now()
}

func (m *model) doUndo() {
	if len(m.undo) == 0 {
		return
	}
	m.redo = append(m.redo, m.snap())
	s := m.undo[len(m.undo)-1]
	m.undo = m.undo[:len(m.undo)-1]
	m.restore(s)
	m.undoT = time.Time{}
}

func (m *model) doRedo() {
	if len(m.redo) == 0 {
		return
	}
	m.undo = append(m.undo, m.snap())
	s := m.redo[len(m.redo)-1]
	m.redo = m.redo[:len(m.redo)-1]
	m.restore(s)
	m.undoT = time.Time{}
}
