package main

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// Мини-игры для /game. Каждая — своё поле фиксированного размера, чтобы топ был честным.

type game interface {
	step()        // один такт
	key(k string) // клавиша
	view(th Theme) []string
	score() int
	over() bool
	speed() time.Duration // 0 — без тактов (ходы только по клавишам)
	hint() string
}

type gameInfo struct {
	id, name, icon, desc string
	mk                   func(scale int) game
}

var gameList = []gameInfo{
	{"snake", "Змейка", "🐍", "ешь яблоки, не врезайся", func(s int) game { return newSnake(s) }},
	{"dino", "Динозаврик", "🦖", "прыгай через кактусы", func(int) game { return newDino() }},
	{"flappy", "Птичка", "🐤", "пролетай между трубами", func(int) game { return newFlappy() }},
	{"tetris", "Тетрис", "🧱", "собирай линии", func(s int) game { return newTetris(s) }},
	{"2048", "2048", "🔢", "складывай плитки до 2048", func(int) game { return new2048() }},
}

// Клавиши: стрелки, WASD и они же в русской раскладке.
func dirKey(k string) string {
	switch k {
	case "up", "w", "ц", "k":
		return "up"
	case "down", "s", "ы", "j":
		return "down"
	case "left", "a", "ф", "h":
		return "left"
	case "right", "d", "в", "l":
		return "right"
	case " ", "space":
		return "space"
	}
	return k
}

type pt struct{ x, y int }

// ---------- Змейка ----------

type snake struct {
	W, H, s   int
	body      []pt
	dir, next pt
	food      pt
	dead      bool
	sc, grace int
}

func newSnake(scale int) *snake {
	g := &snake{W: 20, H: 14, s: scale, dir: pt{1, 0}, next: pt{1, 0}}
	g.body = []pt{{6, 7}, {5, 7}, {4, 7}}
	g.place()
	return g
}

func (g *snake) place() {
	for {
		f := pt{rand.Intn(g.W), rand.Intn(g.H)}
		free := true
		for _, b := range g.body {
			if b == f {
				free = false
			}
		}
		if free {
			g.food = f
			return
		}
	}
}

func (g *snake) step() {
	if g.dead {
		return
	}
	g.dir = g.next
	h := pt{g.body[0].x + g.dir.x, g.body[0].y + g.dir.y}
	hit := h.x < 0 || h.y < 0 || h.x >= g.W || h.y >= g.H
	for _, b := range g.body[:len(g.body)-1] {
		hit = hit || b == h
	}
	if hit {
		if g.grace == 0 { // один такт прощения — успеть свернуть у стены
			g.grace = 1
			return
		}
		g.dead = true
		return
	}
	g.grace = 0
	g.body = append([]pt{h}, g.body...)
	if h == g.food {
		g.sc++
		g.place()
	} else {
		g.body = g.body[:len(g.body)-1]
	}
}

func (g *snake) key(k string) {
	d := map[string]pt{"up": {0, -1}, "down": {0, 1}, "left": {-1, 0}, "right": {1, 0}}[dirKey(k)]
	if d == (pt{}) || (d.x == -g.dir.x && d.y == -g.dir.y) {
		return
	}
	g.next = d
}

func (g *snake) view(th Theme) []string {
	s := g.s
	c := newCanvas(g.W*s, g.H*s)
	bg, bg2 := rgb(th.P.Panel), mix(rgb(th.P.Panel), rgb(th.P.Border), .5)
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			if (x+y)%2 == 0 {
				c.rect(x*s, y*s, s, s, bg2)
			} else {
				c.rect(x*s, y*s, s, s, bg)
			}
		}
	}
	c.rect(g.food.x*s, g.food.y*s, s, s, rgb(th.P.Err))
	head, tail := rgb(th.P.Accent), rgb(th.P.Ok)
	for i := len(g.body) - 1; i >= 0; i-- {
		col := mix(head, tail, float64(i)/float64(max(1, len(g.body)-1)))
		if g.dead && i == 0 {
			col = rgb(th.P.Warn)
		}
		c.rect(g.body[i].x*s, g.body[i].y*s, s, s, col)
	}
	return c.render(bg)
}

func (g *snake) score() int { return g.sc }
func (g *snake) over() bool { return g.dead }
func (g *snake) speed() time.Duration {
	return time.Duration(max(55, 130-g.sc*3)) * time.Millisecond
}
func (g *snake) hint() string { return "стрелки/WASD — повернуть" }

// ---------- Динозаврик ----------

type obst struct {
	x, y, w, h int
	bird       bool
}

type dino struct {
	W, H, ground int
	y, vy        float64
	duckT, buf   int // сколько тиков ещё сидим; буфер прыжка
	dead         bool
	obs          []obst
	t, sc        int
	vx           float64
	off          float64
	next         int
	stars        []pt
}

const (
	dinoJump = 2.55 // скорость отрыва
	dinoGrav = 0.30
	dinoX    = 4
)

func newDino() *dino {
	g := &dino{W: 60, H: 16, ground: 13, vx: 0.9, next: 30}
	g.y = float64(g.ground)
	for i := 0; i < 5; i++ {
		g.stars = append(g.stars, pt{rand.Intn(g.W), rand.Intn(5)})
	}
	return g
}

var dinoRun = [][]string{{
	"   ####",
	"   #o##",
	"#  ### ",
	"###### ",
	" ####  ",
	" #  #  ",
}, {
	"   ####",
	"   #o##",
	"#  ### ",
	"###### ",
	" ####  ",
	"  ## # ",
}}

var dinoDuck = []string{
	"      ###",
	"#######o#",
	" #  #    ",
}

var birdFr = [][]string{{
	" #   ",
	"#####",
}, {
	"#####",
	" #   ",
}}

func (g *dino) onGround() bool { return g.y >= float64(g.ground) && g.vy >= 0 }
func (g *dino) ducking() bool  { return g.duckT > 0 && g.onGround() }

// хитбокс чуть меньше картинки — честнее ощущается
func (g *dino) box() (x, y, w, h int) {
	if g.ducking() {
		return dinoX + 1, g.ground - 2, 7, 2
	}
	return dinoX + 1, int(g.y) - 5, 5, 5
}

func (g *dino) jump() {
	g.vy, g.buf, g.duckT = -dinoJump, 0, 0
	g.y -= 0.01
}

func (g *dino) step() {
	if g.dead {
		return
	}
	g.t++
	g.sc = g.t / 3
	g.vx = min(0.9+float64(g.t)/2400, 2.0)
	if g.duckT > 0 {
		g.duckT--
	}
	if !g.onGround() {
		g.vy += dinoGrav
		g.y += g.vy
		if g.y >= float64(g.ground) {
			g.y, g.vy = float64(g.ground), 0
		}
	}
	if g.buf > 0 {
		g.buf--
		if g.onGround() {
			g.jump()
		}
	}
	// препятствия
	g.off += g.vx
	mv := int(g.off)
	g.off -= float64(mv)
	for i := range g.obs {
		g.obs[i].x -= mv
	}
	for len(g.obs) > 0 && g.obs[0].x+g.obs[0].w < 0 {
		g.obs = g.obs[1:]
	}
	g.next -= mv
	if g.next <= 0 {
		if g.t > 450 && rand.Intn(4) == 0 {
			hy := []int{g.ground - 3, g.ground - 6}[rand.Intn(2)] // низко — прыгать, высоко — пригнуться
			g.obs = append(g.obs, obst{x: g.W, y: hy, w: 5, h: 2, bird: true})
		} else {
			w, h := 2, 3+rand.Intn(3)
			if rand.Intn(4) == 0 {
				w, h = 3+rand.Intn(2), 3 // кучка — ниже
			}
			g.obs = append(g.obs, obst{x: g.W, y: g.ground - h, w: w, h: h})
		}
		air := 2 * dinoJump / dinoGrav * g.vx // сколько пролетаем за прыжок
		g.next = int(air) + 6 + rand.Intn(int(air)+14)
	}
	if g.t%8 == 0 {
		for i := range g.stars {
			if g.stars[i].x--; g.stars[i].x < 0 {
				g.stars[i] = pt{g.W - 1, rand.Intn(5)}
			}
		}
	}
	x, y, w, h := g.box()
	for _, o := range g.obs {
		ox, ow := o.x, o.w
		if o.bird {
			ox, ow = o.x+1, o.w-2
		}
		if x < ox+ow && x+w > ox && y < o.y+o.h && y+h > o.y {
			g.dead = true
		}
	}
}

func (g *dino) key(k string) {
	switch dirKey(k) {
	case "up", "space", "enter":
		if g.onGround() {
			g.jump() // сразу, не ждём тика
		} else {
			g.buf = 5 // нажал чуть раньше — прыгнет при касании
		}
	case "down":
		if g.onGround() {
			g.duckT = 16 // ~0.5 с; автоповтор клавиши продлевает
		} else {
			g.vy = max(g.vy, 2.2) // в воздухе — камнем вниз
			g.duckT = 6
		}
	}
}

func (g *dino) view(th Theme) []string {
	c := newCanvas(g.W, g.H)
	bg := rgb(th.P.Panel)
	for _, s := range g.stars {
		c.set(s.x, s.y, rgb(th.P.Faint))
	}
	for x := 0; x < g.W; x++ {
		c.set(x, g.ground, rgb(th.P.Muted))
		if (x+int(float64(g.t)*g.vx))%9 == 0 {
			c.set(x, g.ground+2, rgb(th.P.Faint))
		}
	}
	green := rgb(th.P.Ok)
	for _, o := range g.obs {
		if o.bird {
			c.sprite(o.x, o.y, birdFr[(g.t/6)%2], rgb(th.P.Warn), 0)
			continue
		}
		c.rect(o.x, o.y, o.w, o.h, green)
		if o.w == 2 && o.h >= 4 {
			c.set(o.x-1, o.y+1, green)
			c.set(o.x+2, o.y+2, green)
		}
	}
	col := rgb(th.P.Accent)
	if g.dead {
		col = rgb(th.P.Err)
	}
	if g.ducking() {
		c.sprite(dinoX, g.ground-3, dinoDuck, col, bg)
	} else {
		fr := dinoRun[(g.t/4)%2]
		if !g.onGround() {
			fr = dinoRun[0]
		}
		c.sprite(dinoX, int(g.y)-6, fr, col, bg)
	}
	return c.render(bg)
}

func (g *dino) score() int           { return g.sc }
func (g *dino) over() bool           { return g.dead }
func (g *dino) speed() time.Duration { return 33 * time.Millisecond }
func (g *dino) hint() string {
	return "пробел/↑ — прыжок · ↓ — присесть"
}

// ---------- Птичка ----------

type pipe struct {
	x, gap int
	done   bool
}

type flappy struct {
	W, H     int
	y, vy    float64
	pipes    []pipe
	started  bool
	dead     bool
	sc, t    int
	nextPipe int
}

func newFlappy() *flappy {
	return &flappy{W: 48, H: 30, y: 13, nextPipe: 30}
}

func (g *flappy) step() {
	if g.dead {
		return
	}
	g.t++
	if !g.started {
		g.y = 13 + float64((g.t/8)%2)
		return
	}
	g.vy += 0.28
	if g.vy > 2 {
		g.vy = 2
	}
	g.y += g.vy
	if g.t%2 == 0 {
		for i := range g.pipes {
			g.pipes[i].x--
		}
		g.nextPipe--
		if g.nextPipe <= 0 {
			gap := 10 - min(3, g.sc/10)
			g.pipes = append(g.pipes, pipe{x: g.W, gap: 3 + rand.Intn(g.H-gap-6)})
			g.nextPipe = 20
		}
	}
	for len(g.pipes) > 0 && g.pipes[0].x < -6 {
		g.pipes = g.pipes[1:]
	}
	gapH := 10 - min(3, g.sc/10)
	by := int(g.y)
	if by < 0 || by+3 > g.H {
		g.dead = true
	}
	for i, p := range g.pipes {
		if 8+4 > p.x && 8 < p.x+6 && (by < p.gap || by+3 > p.gap+gapH) {
			g.dead = true
		}
		if !p.done && p.x+6 <= 8 { // труба осталась позади
			g.pipes[i].done = true
			g.sc++
		}
	}
}

func (g *flappy) key(k string) {
	switch dirKey(k) {
	case "up", "space":
		g.started = true
		g.vy = -2.1
	}
}

func (g *flappy) view(th Theme) []string {
	c := newCanvas(g.W, g.H)
	bg := rgb(th.P.Panel)
	for x := 0; x < g.W; x += 9 {
		c.set((x+g.W-g.t/4%g.W)%g.W, 4+(x/9)%3*2, rgb(th.P.Faint))
	}
	gapH := 10 - min(3, g.sc/10)
	pc, pc2 := rgb(th.P.Ok), mix(rgb(th.P.Ok), bg, .45)
	for _, p := range g.pipes {
		c.rect(p.x, 0, 6, p.gap, pc)
		c.rect(p.x, p.gap+gapH, 6, g.H-p.gap-gapH, pc)
		c.rect(p.x+4, 0, 2, p.gap, pc2)
		c.rect(p.x+4, p.gap+gapH, 2, g.H-p.gap-gapH, pc2)
		c.rect(p.x-1, p.gap-2, 8, 2, pc)
		c.rect(p.x-1, p.gap+gapH, 8, 2, pc)
	}
	body := rgb(th.P.Warn)
	if g.dead {
		body = rgb(th.P.Err)
	}
	wing := []string{"#ooo", "####", " ## "}
	if g.vy < 0 {
		wing = []string{"#o#o", "####", " ## "}
	}
	c.sprite(8, int(g.y), wing, body, rgb(th.P.Accent))
	c.set(12, int(g.y)+1, rgb(th.P.Err))
	return c.render(bg)
}

func (g *flappy) score() int           { return g.sc }
func (g *flappy) over() bool           { return g.dead }
func (g *flappy) speed() time.Duration { return 40 * time.Millisecond }
func (g *flappy) hint() string         { return "пробел/↑ — взмах" }

// ---------- Тетрис ----------

var tetShapes = [][]pt{
	{{0, 1}, {1, 1}, {2, 1}, {3, 1}}, // I
	{{0, 0}, {1, 0}, {0, 1}, {1, 1}}, // O
	{{1, 0}, {0, 1}, {1, 1}, {2, 1}}, // T
	{{1, 0}, {2, 0}, {0, 1}, {1, 1}}, // S
	{{0, 0}, {1, 0}, {1, 1}, {2, 1}}, // Z
	{{0, 0}, {0, 1}, {1, 1}, {2, 1}}, // J
	{{2, 0}, {0, 1}, {1, 1}, {2, 1}}, // L
}

type tetris struct {
	W, H, s       int
	board         [][]int // 0 — пусто, иначе номер фигуры+1
	cur, nxt      int
	cells         []pt
	px, py        int
	dead          bool
	sc, lines, lv int
	flash         int
}

func newTetris(scale int) *tetris {
	g := &tetris{W: 10, H: 20, s: scale, nxt: rand.Intn(7), lv: 1}
	g.board = make([][]int, g.H)
	for i := range g.board {
		g.board[i] = make([]int, g.W)
	}
	g.spawn()
	return g
}

func (g *tetris) spawn() {
	g.cur, g.nxt = g.nxt, rand.Intn(7)
	g.cells = append([]pt{}, tetShapes[g.cur]...)
	g.px, g.py = 3, 0
	if !g.fits(g.cells, g.px, g.py) {
		g.dead = true
	}
}

func (g *tetris) fits(cs []pt, x, y int) bool {
	for _, c := range cs {
		cx, cy := c.x+x, c.y+y
		if cx < 0 || cx >= g.W || cy >= g.H || (cy >= 0 && g.board[cy][cx] != 0) {
			return false
		}
	}
	return true
}

func (g *tetris) lock() {
	for _, c := range g.cells {
		if c.y+g.py >= 0 {
			g.board[c.y+g.py][c.x+g.px] = g.cur + 1
		}
	}
	n := 0
	for y := g.H - 1; y >= 0; y-- {
		full := true
		for _, v := range g.board[y] {
			full = full && v != 0
		}
		if full {
			g.board = append(g.board[:y], g.board[y+1:]...)
			g.board = append([][]int{make([]int, g.W)}, g.board...)
			y++
			n++
		}
	}
	if n > 0 {
		g.sc += []int{0, 100, 300, 500, 800}[n] * g.lv
		g.lines += n
		g.lv = 1 + g.lines/10
		g.flash = 3
	}
	g.spawn()
}

func (g *tetris) step() {
	if g.dead {
		return
	}
	if g.flash > 0 {
		g.flash--
	}
	if g.fits(g.cells, g.px, g.py+1) {
		g.py++
	} else {
		g.lock()
	}
}

func (g *tetris) rotate() {
	if g.cur == 1 {
		return
	}
	size := 3
	if g.cur == 0 {
		size = 4
	}
	r := make([]pt, len(g.cells))
	for i, c := range g.cells {
		r[i] = pt{size - 1 - c.y, c.x}
	}
	for _, dx := range []int{0, -1, 1, -2, 2} {
		if g.fits(r, g.px+dx, g.py) {
			g.cells, g.px = r, g.px+dx
			return
		}
	}
}

func (g *tetris) key(k string) {
	if g.dead {
		return
	}
	switch dirKey(k) {
	case "left":
		if g.fits(g.cells, g.px-1, g.py) {
			g.px--
		}
	case "right":
		if g.fits(g.cells, g.px+1, g.py) {
			g.px++
		}
	case "down":
		if g.fits(g.cells, g.px, g.py+1) {
			g.py++
			g.sc++
		}
	case "up", "x", "ч", "z", "я":
		g.rotate()
	case "space":
		for g.fits(g.cells, g.px, g.py+1) {
			g.py++
			g.sc += 2
		}
		g.lock()
	}
}

func (g *tetris) colors(th Theme) []uint32 {
	return []uint32{rgb(th.P.Accent2), rgb(th.P.Warn), rgb(th.P.Accent), rgb(th.P.Ok), rgb(th.P.Err), rgb(th.P.User), rgb(th.P.Code)}
}

func (g *tetris) view(th Theme) []string {
	s := g.s
	side := 6
	c := newCanvas((g.W+side)*s+1, g.H*s)
	bg := rgb(th.P.Panel)
	well := mix(bg, rgb(th.P.Border), .6)
	cols := g.colors(th)
	c.rect(0, 0, g.W*s, g.H*s, well)
	cell := func(x, y int, col uint32) {
		c.rect(x*s, y*s, s, s, col)
		if s >= 2 {
			c.set(x*s, y*s, mix(col, rgb("#FFFFFF"), .35))
		}
	}
	for y, row := range g.board {
		for x, v := range row {
			if v != 0 {
				col := cols[v-1]
				if g.flash > 0 {
					col = mix(col, rgb("#FFFFFF"), .3)
				}
				cell(x, y, col)
			}
		}
	}
	if !g.dead { // тень
		gy := g.py
		for g.fits(g.cells, g.px, gy+1) {
			gy++
		}
		for _, p := range g.cells {
			if gy+p.y >= 0 {
				c.rect((p.x+g.px)*s, (p.y+gy)*s, s, s, mix(well, cols[g.cur], .3))
			}
		}
	}
	for _, p := range g.cells {
		if g.py+p.y >= 0 {
			cell(p.x+g.px, p.y+g.py, cols[g.cur])
		}
	}
	for _, p := range tetShapes[g.nxt] { // следующая
		cell(g.W+1+p.x, 2+p.y, cols[g.nxt])
	}
	return c.render(bg)
}

func (g *tetris) score() int { return g.sc }
func (g *tetris) over() bool { return g.dead }
func (g *tetris) speed() time.Duration {
	return time.Duration(max(70, 620-g.lv*55)) * time.Millisecond
}
func (g *tetris) hint() string {
	return fmt.Sprintf("←→ — двигать · ↑ — повернуть · ↓ — вниз · пробел — уронить · ур. %d, линий %d", g.lv, g.lines)
}

// ---------- 2048 ----------

type g2048 struct {
	b    [4][4]int
	sc   int
	dead bool
	won  bool
	last pt
}

func new2048() *g2048 {
	g := &g2048{}
	g.add()
	g.add()
	return g
}

func (g *g2048) add() {
	var free []pt
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if g.b[y][x] == 0 {
				free = append(free, pt{x, y})
			}
		}
	}
	if len(free) == 0 {
		return
	}
	p := free[rand.Intn(len(free))]
	g.b[p.y][p.x] = 2
	if rand.Intn(10) == 0 {
		g.b[p.y][p.x] = 4
	}
	g.last = p
}

// slide — сдвинуть строку влево, вернуть очки.
func slide(r [4]int) ([4]int, int) {
	var out [4]int
	n, sc := 0, 0
	for _, v := range r {
		if v == 0 {
			continue
		}
		if n > 0 && out[n-1] == v && out[n-1] > 0 {
			out[n-1] = -v * 2 // минус — уже слита в этом ходу
			sc += v * 2
			continue
		}
		out[n] = v
		n++
	}
	for i := range out {
		if out[i] < 0 {
			out[i] = -out[i]
		}
	}
	return out, sc
}

func (g *g2048) move(d string) bool {
	old := g.b
	for i := 0; i < 4; i++ {
		var r [4]int
		for j := 0; j < 4; j++ {
			switch d {
			case "left":
				r[j] = g.b[i][j]
			case "right":
				r[j] = g.b[i][3-j]
			case "up":
				r[j] = g.b[j][i]
			case "down":
				r[j] = g.b[3-j][i]
			}
		}
		r, s := slide(r)
		g.sc += s
		for j := 0; j < 4; j++ {
			switch d {
			case "left":
				g.b[i][j] = r[j]
			case "right":
				g.b[i][3-j] = r[j]
			case "up":
				g.b[j][i] = r[j]
			case "down":
				g.b[3-j][i] = r[j]
			}
		}
	}
	return old != g.b
}

func (g *g2048) canMove() bool {
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			v := g.b[y][x]
			if v == 0 || (x < 3 && g.b[y][x+1] == v) || (y < 3 && g.b[y+1][x] == v) {
				return true
			}
		}
	}
	return false
}

func (g *g2048) step() {}
func (g *g2048) key(k string) {
	d := dirKey(k)
	if g.dead || (d != "up" && d != "down" && d != "left" && d != "right") {
		return
	}
	if g.move(d) {
		g.add()
	}
	for _, r := range g.b {
		for _, v := range r {
			g.won = g.won || v >= 2048
		}
	}
	g.dead = !g.canMove()
}

func (g *g2048) view(th Theme) []string {
	bg := rgb(th.P.Panel)
	empty := mix(bg, rgb(th.P.Border), .8)
	lo, hi := rgb(th.P.Accent2), rgb(th.P.Accent)
	hex := func(v uint32) string { return fmt.Sprintf("#%06X", v&0xFFFFFF) }
	var rows []string
	for y := 0; y < 4; y++ {
		var l1, l2, l3 []string
		for x := 0; x < 4; x++ {
			v := g.b[y][x]
			col, fg := empty, rgb(th.P.Faint)
			txt := ""
			if v > 0 {
				lv := 0
				for t := v; t > 2; t /= 2 {
					lv++
				}
				col = mix(mix(bg, lo, .55), hi, float64(min(lv, 10))/10)
				if v >= 2048 {
					col = rgb(th.P.Warn)
				}
				fg = rgb("#111111")
				if lv < 3 {
					fg = rgb(th.P.Text)
				}
				txt = fmt.Sprint(v)
			}
			st := lipgloss.NewStyle().Background(lipgloss.Color(hex(col))).Foreground(lipgloss.Color(hex(fg))).Bold(true).Width(8).Align(lipgloss.Center)
			l1 = append(l1, st.Render(""))
			l2 = append(l2, st.Render(txt))
			l3 = append(l3, st.Render(""))
		}
		rows = append(rows, strings.Join(l1, " "), strings.Join(l2, " "), strings.Join(l3, " "))
		if y < 3 {
			rows = append(rows, "")
		}
	}
	return rows
}

func (g *g2048) score() int           { return g.sc }
func (g *g2048) over() bool           { return g.dead }
func (g *g2048) speed() time.Duration { return 0 }
func (g *g2048) hint() string {
	if g.won {
		return "стрелки — сдвинуть · 2048 есть! играй дальше"
	}
	return "стрелки/WASD — сдвинуть плитки"
}
