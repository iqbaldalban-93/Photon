package tui

import (
	"os"
	"strings"
	"unicode/utf8"
)

const esc = "\x1b"

var colorOn = os.Getenv("NO_COLOR") == ""

func sgr(on, off, s string) string {
	if s == "" {
		return s
	}
	return esc + "[" + on + "m" + s + esc + "[" + off + "m"
}

func fg(code string, s string) string {
	if !colorOn {
		return s
	}
	return sgr(code, "39", s)
}

func Bold(s string) string    { return sgr("1", "22", s) }
func Dim(s string) string     { return sgr("2", "22", s) }
func Reverse(s string) string { return sgr("7", "27", s) }
func Under(s string) string   { return sgr("4", "24", s) }

var accent string

func SetAccent(code string) { accent = code }

func Accent(s string) string {
	if accent == "" || !colorOn {
		return Bold(s)
	}
	return sgr("1;"+accent, "22;39", s)
}

func fill(s string) string {
	if accent == "" || !colorOn {
		return Bold(s)
	}
	return sgr(accent, "39", s)
}

func Selected(s string) string {
	if accent == "" || !colorOn {
		return Bold(Reverse(s))
	}
	return esc + "[" + accent + "m" + Bold(Reverse(s)) + esc + "[39m"
}

func Green(s string) string  { return fg("32", s) }
func Red(s string) string    { return fg("31", s) }
func Yellow(s string) string { return fg("33", s) }
func Cyan(s string) string   { return fg("36", s) }

func KeyCap(s string) string { return Bold(s) }

func Hints(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, KeyCap(pairs[i])+" "+Dim(pairs[i+1]))
	}
	return strings.Join(parts, Dim("  ·  "))
}

func RuneWidth(r rune) int {
	switch {
	case r == 0 || r < 0x20 || (r >= 0x7f && r < 0xa0):
		return 0
	case r < 0x300:
		return 1
	case r >= 0x300 && r <= 0x36f,
		r >= 0x200b && r <= 0x200f,
		r >= 0x20d0 && r <= 0x20ff,
		r >= 0xfe00 && r <= 0xfe0f,
		r == 0xfeff:
		return 0
	case r >= 0x1100 && r <= 0x115f,
		r >= 0x2e80 && r <= 0x303e,
		r >= 0x3041 && r <= 0xa4cf,
		r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f,
		r >= 0xff00 && r <= 0xff60,
		r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f,
		r >= 0x1f900 && r <= 0x1f9ff,
		r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func skipEscape(s string) int {
	if len(s) < 2 || s[0] != 0x1b {
		return 0
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case ']':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	}
	return 2
}

func Width(s string) int {
	w := 0
	for i := 0; i < len(s); {
		if n := skipEscape(s[i:]); n > 0 {
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w += RuneWidth(r)
		i += size
	}
	return w
}

func Strip(s string) string {
	if !strings.Contains(s, esc) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if n := skipEscape(s[i:]); n > 0 {
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func Clean(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func Clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if Width(s) <= w {
		return s
	}
	var b strings.Builder
	used := 0
	limit := w - 1
	styled := false
	for i := 0; i < len(s); {
		if n := skipEscape(s[i:]); n > 0 {
			b.WriteString(s[i : i+n])
			styled = true
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		rw := RuneWidth(r)
		if used+rw > limit {
			break
		}
		b.WriteRune(r)
		used += rw
		i += size
	}
	b.WriteString("…")
	if styled {
		b.WriteString(esc + "[0m")
	}
	return b.String()
}

func Pad(s string, w int) string {
	s = Clip(s, w)
	if d := w - Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func PadLeft(s string, w int) string {
	s = Clip(s, w)
	if d := w - Width(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

func Center(s string, w int) string {
	s = Clip(s, w)
	d := w - Width(s)
	if d <= 0 {
		return s
	}
	return strings.Repeat(" ", d/2) + s + strings.Repeat(" ", d-d/2)
}

func Spread(left, right string, w int) string {
	gap := w - Width(left) - Width(right)
	if gap < 1 {
		right = Clip(right, max(0, w-Width(left)-1))
		gap = w - Width(left) - Width(right)
		if gap < 1 {
			gap = 1
		}
	}
	return left + strings.Repeat(" ", gap) + right
}

func MiddleClip(s string, w int) string {
	if Width(s) <= w || w < 5 {
		return Clip(s, w)
	}
	rs := []rune(s)
	keepR := (w - 1) / 2
	keepL := w - 1 - keepR
	for keepL+keepR > 0 {
		out := string(rs[:keepL]) + "…" + string(rs[len(rs)-keepR:])
		if Width(out) <= w {
			return out
		}
		if keepL > keepR {
			keepL--
		} else {
			keepR--
		}
	}
	return "…"
}

func LeftClip(s string, w int) string {
	if Width(s) <= w || w < 2 {
		return Clip(s, w)
	}
	rs := []rune(s)
	for i := 1; i < len(rs); i++ {
		out := "…" + string(rs[i:])
		if Width(out) <= w {
			return out
		}
	}
	return "…"
}

func Wrap(text string, w int) []string {
	if w < 8 {
		w = 8
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, word := range words {
			for Width(word) > w {
				cut := []rune(word)
				n := 0
				cols := 0
				for n < len(cut) && cols+RuneWidth(cut[n]) <= w {
					cols += RuneWidth(cut[n])
					n++
				}
				if line != "" {
					out = append(out, line)
					line = ""
				}
				out = append(out, string(cut[:n]))
				word = string(cut[n:])
			}
			switch {
			case line == "":
				line = word
			case Width(line)+1+Width(word) <= w:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}
