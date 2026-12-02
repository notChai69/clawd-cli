package main

import (
	"fmt"
	"strings"
)

// Пиксельный холст для мини-игр: два пикселя по вертикали в одной клетке терминала (▀ цвет сверху + фон снизу) —
// пиксели получаются квадратными.

type canvas struct {
	w, h int
	p    []uint32 // 0 — пусто (фон), иначе 0x1RRGGBB
}

func newCanvas(w, h int) *canvas { return &canvas{w: w, h: h + h%2, p: make([]uint32, w*(h+h%2))} }

func rgb(hex string) uint32 {
	c := hexRGB(hex)
	return 1<<24 | uint32(c[0])<<16 | uint32(c[1])<<8 | uint32(c[2])
}

// mix — цвет между a и b (t от 0 до 1).
func mix(a, b uint32, t float64) uint32 {
	ch := func(x uint32, s uint) float64 { return float64(x >> s & 0xFF) }
	l := func(s uint) uint32 { return uint32(ch(a, s) + (ch(b, s)-ch(a, s))*t) }
	return 1<<24 | l(16)<<16 | l(8)<<8 | l(0)
}

func (c *canvas) set(x, y int, col uint32) {
	if x >= 0 && y >= 0 && x < c.w && y < c.h {
		c.p[y*c.w+x] = col
	}
}

func (c *canvas) rect(x, y, w, h int, col uint32) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			c.set(i, j, col)
		}
	}
}

// sprite — рисунок из строк, «#» — пиксель цвета col, «o» — цвета alt.
func (c *canvas) sprite(x, y int, rows []string, col, alt uint32) {
	for j, r := range rows {
		for i, ch := range r {
			switch ch {
			case '#':
				c.set(x+i, y+j, col)
			case 'o':
				c.set(x+i, y+j, alt)
			}
		}
	}
}

func (c *canvas) render(bg uint32) []string {
	out := make([]string, 0, c.h/2)
	esc := func(fg bool, v uint32) string {
		k := 38
		if !fg {
			k = 48
		}
		return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", k, v>>16&0xFF, v>>8&0xFF, v&0xFF)
	}
	for y := 0; y < c.h; y += 2 {
		var b strings.Builder
		var lf, lb uint32
		for x := 0; x < c.w; x++ {
			t, u := c.p[y*c.w+x], c.p[(y+1)*c.w+x]
			if t == 0 {
				t = bg
			}
			if u == 0 {
				u = bg
			}
			if t != lf {
				b.WriteString(esc(true, t))
				lf = t
			}
			if u != lb {
				b.WriteString(esc(false, u))
				lb = u
			}
			b.WriteString("▀")
		}
		b.WriteString("\x1b[0m")
		out = append(out, b.String())
	}
	return out
}
