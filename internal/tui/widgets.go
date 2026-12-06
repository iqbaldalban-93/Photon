package tui

import (
	"fmt"
	"strings"
	"time"
)

func Bar(w int, frac float64) string {
	if w < 1 {
		return ""
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	n := int(frac*float64(w) + 0.5)
	if n == 0 && frac > 0 {
		n = 1
	}
	return fill(strings.Repeat("█", n)) + Dim(strings.Repeat("░", w-n))
}

func Box(title string, lines []string, w int) []string {
	if w < 6 {
		return lines
	}
	inner := w - 4
	var top string
	if title != "" {
		t := " " + title + " "
		top = Dim("╭─") + Bold(t) + Dim(strings.Repeat("─", max(0, w-3-Width(t)))+"╮")
	} else {
		top = Dim("╭" + strings.Repeat("─", w-2) + "╮")
	}
	out := []string{top}
	for _, ln := range lines {
		out = append(out, Dim("│")+" "+Pad(ln, inner)+" "+Dim("│"))
	}
	out = append(out, Dim("╰"+strings.Repeat("─", w-2)+"╯"))
	return out
}

func Bytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}

func Rate(bps float64) string {
	if bps < 1 {
		return "—"
	}
	return Bytes(int64(bps)) + "/s"
}

func Duration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	h := int(d / time.Hour)
	m := int(d % time.Hour / time.Minute)
	s := int(d % time.Minute / time.Second)
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func OnOff(on bool) string {
	if on {
		return Green("● ON ")
	}
	return Dim("○ OFF")
}

func Plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (u *UI) Busy(title, message string, fn func()) bool {
	b := &busyScreen{title: title, msg: message, done: make(chan struct{})}
	go func() {
		defer close(b.done)
		fn()
	}()
	u.Run(b)
	return !b.gaveUp
}

type busyScreen struct {
	title, msg string
	done       chan struct{}
	gaveUp     bool
}

func (b *busyScreen) Finished() bool {
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}

func (b *busyScreen) HandleKey(u *UI, k Key) bool {
	if k.Kind == KeyEsc || k.IsCtrl('c') {
		b.gaveUp = true
		return true
	}
	return false
}

func (b *busyScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	body := []string{
		"",
		"  " + Bold(b.msg),
		"",
		"  " + u.Spinner(min(40, l.CW-4)),
	}
	return u.Compose(l, Chrome{Title: b.title, Help: Hints("Esc", "stop waiting")}, body)
}

func Spark(vals []float64, w int) string {
	const levels = "▁▂▃▄▅▆▇█"
	rs := []rune(levels)
	if w < 1 {
		return ""
	}
	if len(vals) > w {
		vals = vals[len(vals)-w:]
	}
	peak := 0.0
	for _, v := range vals {
		if v > peak {
			peak = v
		}
	}
	var b strings.Builder
	for _, v := range vals {
		i := 0
		if peak > 0 {
			i = int(v / peak * float64(len(rs)-1))
		}
		b.WriteRune(rs[i])
	}
	return fill(b.String()) + strings.Repeat(" ", w-len(vals))
}
