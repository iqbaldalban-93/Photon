package tui

import (
	"strings"
)

type InputSpec struct {
	Title       string
	Label       string
	Intro       []string
	Value       string
	Placeholder string
	Mask        bool
	Validate    func(string) string
	Help        string
	Notes       []string
	Transform   func(string) string
}

type inputScreen struct {
	spec   InputSpec
	text   []rune
	pos    int
	err    string
	ok     bool
	scroll int
}

func (u *UI) Input(spec InputSpec) (string, bool) {
	s := &inputScreen{spec: spec, text: []rune(spec.Value)}
	s.pos = len(s.text)
	u.Run(s)
	if !s.ok {
		return "", false
	}
	out := string(s.text)
	if spec.Transform != nil {
		out = spec.Transform(out)
	}
	return out, true
}

func (s *inputScreen) insert(str string) {
	rs := []rune(str)
	s.text = append(s.text[:s.pos], append(rs, s.text[s.pos:]...)...)
	s.pos += len(rs)
	s.err = ""
}

func (s *inputScreen) HandleKey(u *UI, k Key) bool {
	switch k.Kind {
	case KeyEnter:
		val := string(s.text)
		if s.spec.Transform != nil {
			val = s.spec.Transform(val)
		}
		if s.spec.Validate != nil {
			if msg := s.spec.Validate(val); msg != "" {
				s.err = msg
				return false
			}
		}
		s.ok = true
		return true
	case KeyEsc:
		return true
	case KeyCtrl:
		switch k.Rune {
		case 'c':
			return true
		case 'u':
			s.text, s.pos = s.text[s.pos:], 0
		case 'k':
			s.text = s.text[:s.pos]
		case 'a':
			s.pos = 0
		case 'e':
			s.pos = len(s.text)
		case 'w':
			i := s.pos
			for i > 0 && s.text[i-1] == ' ' {
				i--
			}
			for i > 0 && s.text[i-1] != ' ' {
				i--
			}
			s.text = append(s.text[:i], s.text[s.pos:]...)
			s.pos = i
		}
		s.err = ""
	case KeyLeft:
		if s.pos > 0 {
			s.pos--
		}
	case KeyRight:
		if s.pos < len(s.text) {
			s.pos++
		}
	case KeyHome:
		s.pos = 0
	case KeyEnd:
		s.pos = len(s.text)
	case KeyBackspace:
		if s.pos > 0 {
			s.text = append(s.text[:s.pos-1], s.text[s.pos:]...)
			s.pos--
			s.err = ""
		}
	case KeyDelete:
		if s.pos < len(s.text) {
			s.text = append(s.text[:s.pos], s.text[s.pos+1:]...)
			s.err = ""
		}
	case KeyPaste:
		s.insert(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(k.Text))
	case KeyRune:
		if !k.Alt && k.Rune >= 0x20 {
			s.insert(string(k.Rune))
		}
	}
	return false
}

func (s *inputScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	var body []string
	for _, in := range s.spec.Intro {
		for _, w := range Wrap(in, l.CW) {
			body = append(body, Dim(w))
		}
	}
	if len(s.spec.Intro) > 0 {
		body = append(body, "")
	}
	if s.spec.Label != "" {
		body = append(body, Bold(s.spec.Label))
	}

	boxW := l.CW
	inner := boxW - 4
	view := s.text
	if s.spec.Mask {
		view = []rune(strings.Repeat("•", len(s.text)))
	}
	if s.pos < s.scroll {
		s.scroll = s.pos
	}
	for runesWidth(view[s.scroll:s.pos]) > inner-1 {
		s.scroll++
	}
	shown := string(view[s.scroll:])
	var line string
	switch {
	case len(s.text) == 0 && s.spec.Placeholder != "":
		line = Dim(Clip(s.spec.Placeholder, inner))
	default:
		line = Clip(shown, inner)
	}
	body = append(body,
		Dim("╭"+strings.Repeat("─", boxW-2)+"╮"),
		Dim("│")+" "+Pad(line, inner)+" "+Dim("│"),
		Dim("╰"+strings.Repeat("─", boxW-2)+"╯"),
	)
	curRowInBody := len(body) - 2

	if s.err != "" {
		body = append(body, Red("× "+Clip(Clean(s.err), l.CW-3)))
	} else if n := len(s.text); n > inner && !s.spec.Mask {
		body = append(body, Dim(Plural(n, "character", "characters")))
	} else if s.spec.Mask && n > 0 {
		body = append(body, Dim(Plural(n, "character", "characters")+" entered"))
	}
	for _, n := range s.spec.Notes {
		body = append(body, "")
		for _, w := range Wrap(n, l.CW) {
			body = append(body, Dim(w))
		}
	}

	help := s.spec.Help
	if help == "" {
		help = Hints("Enter", "confirm", "Esc", "cancel", "Ctrl+U", "clear")
	}
	f := u.Compose(l, Chrome{Title: s.spec.Title, Help: help}, body)
	f.ShowCursor = true
	f.CursorRow = (l.H - l.BodyH - 2) + curRowInBody
	f.CursorCol = l.Margin + 2 + runesWidth(view[s.scroll:s.pos])
	return f
}

func runesWidth(rs []rune) int {
	w := 0
	for _, r := range rs {
		w += RuneWidth(r)
	}
	return w
}

func (u *UI) Confirm(title string, lines []string, def bool) bool {
	c := &confirmScreen{title: title, lines: lines, yes: def}
	u.Run(c)
	return c.result
}

type confirmScreen struct {
	title  string
	lines  []string
	yes    bool
	result bool
}

func (c *confirmScreen) HandleKey(u *UI, k Key) bool {
	switch {
	case k.Kind == KeyLeft, k.Kind == KeyRight, k.Kind == KeyTab, k.Kind == KeyBackTab:
		c.yes = !c.yes
	case k.Is('y'):
		c.result = true
		return true
	case k.Is('n'), k.Kind == KeyEsc, k.IsCtrl('c'):
		c.result = false
		return true
	case k.Kind == KeyEnter:
		c.result = c.yes
		return true
	}
	return false
}

func (c *confirmScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	var body []string
	for _, ln := range c.lines {
		for _, w := range Wrap(ln, l.CW) {
			body = append(body, w)
		}
	}
	body = append(body, "")
	yes, no := "   Yes   ", "   No   "
	if c.yes {
		yes = Selected(yes)
	} else {
		no = Selected(no)
	}
	body = append(body, "  "+yes+"   "+no)
	return u.Compose(l, Chrome{Title: c.title, Help: Hints("←→", "switch", "Enter", "confirm", "Y/N", "answer")}, body)
}

type NoticeKind int

const (
	NoticeInfo NoticeKind = iota
	NoticeOK
	NoticeWarn
	NoticeError
)

func (u *UI) Notice(kind NoticeKind, title string, lines ...string) {
	u.Run(&noticeScreen{kind: kind, title: title, lines: lines})
}

type noticeScreen struct {
	kind  NoticeKind
	title string
	lines []string
}

func (n *noticeScreen) HandleKey(u *UI, k Key) bool {
	return k.Kind == KeyEnter || k.Kind == KeyEsc || k.Is(' ') || k.IsCtrl('c') || k.Is('q')
}

func (n *noticeScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	icon := Dim("•")
	switch n.kind {
	case NoticeOK:
		icon = Green("√")
	case NoticeWarn:
		icon = Yellow("!")
	case NoticeError:
		icon = Red("×")
	}
	body := []string{icon + " " + Bold(n.title), ""}
	for _, ln := range n.lines {
		for _, w := range Wrap(Clean(ln), l.CW-2) {
			body = append(body, "  "+w)
		}
	}
	return u.Compose(l, Chrome{Title: n.title, Help: Hints("Enter", "continue")}, body)
}

func (u *UI) Pager(title string, lines []string) {
	u.Run(&pagerScreen{title: title, lines: lines})
}

type pagerScreen struct {
	title string
	lines []string
	top   int
	rows  int
}

func (p *pagerScreen) HandleKey(u *UI, k Key) bool {
	page := max(1, p.rows-1)
	switch k.Kind {
	case KeyUp:
		p.top--
	case KeyDown:
		p.top++
	case KeyPgUp:
		p.top -= page
	case KeyPgDn, KeyRight:
		p.top += page
	case KeyHome:
		p.top = 0
	case KeyEnd:
		p.top = len(p.lines)
	case KeyMouse:
		if k.Btn == 64 {
			p.top -= 3
		} else if k.Btn == 65 {
			p.top += 3
		}
	case KeyEsc, KeyEnter:
		return true
	case KeyCtrl:
		return k.Rune == 'c'
	case KeyRune:
		switch lower(k.Rune) {
		case 'q':
			return true
		case 'j':
			p.top++
		case 'k':
			p.top--
		case ' ':
			p.top += page
		}
	}
	return false
}

func (p *pagerScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	p.rows = l.BodyH
	maxTop := max(0, len(p.lines)-l.BodyH)
	p.top = min(max(p.top, 0), maxTop)
	var body []string
	end := min(len(p.lines), p.top+l.BodyH)
	for _, ln := range p.lines[p.top:end] {
		body = append(body, ln)
	}
	title := p.title
	if len(p.lines) > l.BodyH {
		title += Dim("  (" + itoa(p.top+1) + "-" + itoa(end) + " of " + itoa(len(p.lines)) + ")")
	}
	return u.Compose(l, Chrome{Title: title, Help: Hints("↑↓", "scroll", "PgUp/PgDn", "page", "Esc", "back")}, body)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
