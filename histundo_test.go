package main

import (
	"testing"

	"clawd/textarea"
)

func TestUndo(t *testing.T) {
	ta := textarea.New()
	m := &model{ta: ta, histIdx: -1}
	m.ta.SetValue("hello world")
	pre := m.snap()
	m.ta.SetValue("")
	m.pushUndo(pre)
	m.doUndo()
	if m.ta.Value() != "hello world" {
		t.Fatal(m.ta.Value())
	}
	m.doRedo()
	if m.ta.Value() != "" {
		t.Fatal("redo", m.ta.Value())
	}
}
