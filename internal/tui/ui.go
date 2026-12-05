package tui

import (
	"fmt"
	"strings"
	"time"
)

type Screen interface {
	Render(u *UI) Frame
	HandleKey(u *UI, k Key) (done bool)
}

type Ticker interface {
	Tick(u *UI)
}

type Frame struct {
	Lines      []string
	ShowCursor bool
	CursorRow  int
	CursorCol  int
}

type Chrome struct {
	Title  string
	Help   string
	Banner bool
}

type Layout struct {
	W, H    int
	CW      int
	Margin  int
	BodyH   int
	BodyTop int
	headerH int
}

type UI struct {
	T *Terminal

	HeaderRight func() string
	Tagline string
	StatusLine func() string
	Compact bool

	w, h int
	prev []string
	tick int
}

const (
	maxContentWidth = 100
	minW, minH      = 60, 18
	bannerMinH      = 30
)

func New(t *Terminal) *UI {
	u := &UI{T: t}
	u.w, u.h = t.Size()
	return u
}

func (u *UI) SetMouse(on bool) { u.T.SetMouse(on) }

func (u *UI) Tick() int { return u.tick }

func (u *UI) Size() (int, int) { return u.w, u.h }

func (u *UI) Layout(banner bool) Layout {
	l := Layout{W: u.w, H: u.h}
	l.CW = min(u.w-4, maxContentWidth)
	l.Margin = (u.w - l.CW) / 2
	l.headerH = 4
	if u.Compact {
		l.headerH = 2
	} else if banner && u.h >= bannerMinH && u.w >= 62 {
		l.headerH = 10
	}
	l.BodyTop = l.headerH
	l.BodyH = u.h - l.headerH - 2
	if l.BodyH < 1 {
		l.BodyH = 1
	}
	return l
}

func (u *UI) Compose(l Layout, c Chrome, body []string) Frame {
	lines := make([]string, 0, u.h)
	pad := strings.Repeat(" ", l.Margin)
	add := func(s string) { lines = append(lines, pad+Clip(s, l.CW)) }

	right := ""
	if u.HeaderRight != nil {
		right = u.HeaderRight()
	}
	rule := Dim(strings.Repeat("─", l.CW))

	if l.headerH > 4 {
		lines = append(lines, "")
		for i, row := range bannerRows() {
			add(bannerShade(i, row))
		}
		tag := u.Tagline
		add(Spread(Dim(tag), right, l.CW))
		add(rule)
		lines = append(lines, "")
	} else {
		if !u.Compact {
			lines = append(lines, "")
		}
		title := Accent("PHOTON")
		if c.Title != "" {
			title += Dim("  ›  ") + Bold(c.Title)
		}
		add(Spread(title, right, l.CW))
		add(rule)
		if !u.Compact {
			lines = append(lines, "")
		}
	}

	for i := 0; i < l.BodyH; i++ {
		if i < len(body) {
			add(body[i])
		} else {
			lines = append(lines, "")
		}
	}
	footRule := rule
	if u.StatusLine != nil {
		if st := u.StatusLine(); st != "" {
			st = Clip(st, l.CW-4)
			footRule = Dim("─ ") + st + " " + Dim(strings.Repeat("─", max(0, l.CW-Width(st)-3)))
		}
	}
	add(footRule)
	add(c.Help)

	return Frame{Lines: lines}
}

func (u *UI) draw(f Frame, full bool) {
	out := u.T.out
	if full || len(u.prev) != u.h {
		out.WriteString(esc + "[2J")
		u.prev = nil
	}
	out.WriteString(esc + "[?2026h")
	for i := 0; i < u.h; i++ {
		line := ""
		if i < len(f.Lines) {
			line = Clip(f.Lines[i], u.w)
		}
		if u.prev != nil && i < len(u.prev) && u.prev[i] == line {
			continue
		}
		fmt.Fprintf(out, esc+"[%d;1H%s"+esc+"[0m"+esc+"[K", i+1, line)
	}
	if f.ShowCursor {
		fmt.Fprintf(out, esc+"[%d;%dH"+esc+"[?25h", f.CursorRow+1, f.CursorCol+1)
	} else {
		out.WriteString(esc + "[?25l")
	}
	out.WriteString(esc + "[?2026l")
	out.Flush()

	prev := make([]string, u.h)
	for i := range prev {
		if i < len(f.Lines) {
			prev[i] = Clip(f.Lines[i], u.w)
		}
	}
	u.prev = prev
}

func (u *UI) Run(s Screen) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	force := true
	for {
		if w, h := u.T.Size(); w != u.w || h != u.h {
			u.w, u.h = w, h
			force = true
		}
		if u.w < minW || u.h < minH {
			u.drawTooSmall()
		} else {
			u.draw(s.Render(u), force)
		}
		force = false

		select {
		case k, ok := <-u.T.keys:
			if !ok {
				return
			}
			for {
				if k.IsCtrl('l') {
					force = true
				} else if u.w >= minW && u.h >= minH {
					if s.HandleKey(u, k) {
						return
					}
				} else if k.IsCtrl('c') {
					return
				}
				select {
				case k, ok = <-u.T.keys:
					if !ok {
						return
					}
					continue
				default:
				}
				break
			}
		case <-ticker.C:
			u.tick++
			if t, ok := s.(Ticker); ok {
				t.Tick(u)
			}
			if f, ok := s.(interface{ Finished() bool }); ok && f.Finished() {
				return
			}
		}
	}
}

func (u *UI) drawTooSmall() {
	msg := []string{
		"",
		Bold("Window too small"),
		Dim(fmt.Sprintf("Need at least %d×%d, have %d×%d.", minW, minH, u.w, u.h)),
		Dim("Enlarge the window to continue."),
	}
	var lines []string
	for _, m := range msg {
		lines = append(lines, Center(m, u.w))
	}
	u.prev = nil
	u.T.out.WriteString(esc + "[2J")
	for i, l := range lines {
		fmt.Fprintf(u.T.out, esc+"[%d;1H%s", i+1, l)
	}
	u.T.out.Flush()
}

func (u *UI) Spinner(width int) string {
	if width < 4 {
		width = 4
	}
	span := (width - 1) * 2
	p := u.tick % span
	if p >= width {
		p = span - p
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		switch d := i - p; {
		case d == 0:
			b.WriteString("█")
		case d == 1 || d == -1:
			b.WriteString("▓")
		case d == 2 || d == -2:
			b.WriteString("▒")
		default:
			b.WriteString("░")
		}
	}
	return b.String()
}

var bannerArt = []string{
	`██████╗ ██╗  ██╗ ██████╗ ████████╗ ██████╗ ███╗   ██╗`,
	`██╔══██╗██║  ██║██╔═══██╗╚══██╔══╝██╔═══██╗████╗  ██║`,
	`██████╔╝███████║██║   ██║   ██║   ██║   ██║██╔██╗ ██║`,
	`██╔═══╝ ██╔══██║██║   ██║   ██║   ██║   ██║██║╚██╗██║`,
	`██║     ██║  ██║╚██████╔╝   ██║   ╚██████╔╝██║ ╚████║`,
	`╚═╝     ╚═╝  ╚═╝ ╚═════╝    ╚═╝    ╚═════╝ ╚═╝  ╚═══╝`,
}

func bannerRows() []string { return bannerArt }

func bannerShade(i int, s string) string {
	switch {
	case i < 3:
		return Accent(s)
	case i < 5:
		if accent == "" {
			return s
		}
		return fill(s)
	default:
		return Dim(s)
	}
}
