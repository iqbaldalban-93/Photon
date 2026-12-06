package tui

import (
	"fmt"
	"strings"
)

type MenuItem struct {
	Label    string
	Detail   string
	Hint     string
	Key      rune
	Disabled bool
	Heading  bool
	Plain    bool
	Danger   bool
}

type Menu struct {
	Title  string
	Intro  []string
	Lines  []string
	Items  []MenuItem
	Cursor int
	Banner bool
	Help   string
	Status string
	Filter bool
	Keys   []rune
	Gutter bool

	query string
	top   int
	res   MenuResult
	rowOf map[int]int
}

type MenuResult struct {
	Index     int
	Key       rune
	Cancelled bool
	Selected int
}

func (u *UI) RunMenu(m *Menu) MenuResult {
	m.res = MenuResult{Index: -1, Selected: -1, Cancelled: true}
	if m.Cursor < 0 || m.Cursor >= len(m.Items) || !m.selectable(m.Cursor) {
		m.Cursor = m.firstSelectable()
	}
	u.Run(m)
	return m.res
}

func (m *Menu) selectable(i int) bool {
	return i >= 0 && i < len(m.Items) && !m.Items[i].Heading && !m.Items[i].Disabled
}

func (m *Menu) firstSelectable() int {
	for i := range m.Items {
		if m.selectable(i) && m.visible(i) {
			return i
		}
	}
	return 0
}

func (m *Menu) visible(i int) bool {
	if m.query == "" {
		return true
	}
	it := m.Items[i]
	if it.Heading {
		return false
	}
	return strings.Contains(strings.ToLower(Strip(it.Label)), strings.ToLower(m.query))
}

func (m *Menu) visibleIdx() []int {
	out := make([]int, 0, len(m.Items))
	for i := range m.Items {
		if m.visible(i) {
			out = append(out, i)
		}
	}
	return out
}

func (m *Menu) move(delta int) {
	vis := m.visibleIdx()
	if len(vis) == 0 {
		return
	}
	pos := 0
	for p, i := range vis {
		if i == m.Cursor {
			pos = p
		}
	}
	for step := 0; step < len(vis); step++ {
		pos = (pos + delta + len(vis)) % len(vis)
		if m.selectable(vis[pos]) {
			m.Cursor = vis[pos]
			return
		}
	}
}

func (m *Menu) jump(first bool) {
	vis := m.visibleIdx()
	if first {
		for _, i := range vis {
			if m.selectable(i) {
				m.Cursor = i
				return
			}
		}
	} else {
		for p := len(vis) - 1; p >= 0; p-- {
			if m.selectable(vis[p]) {
				m.Cursor = vis[p]
				return
			}
		}
	}
}

func (m *Menu) finish(i int) {
	m.res = MenuResult{Index: i, Selected: i}
}

func (m *Menu) HandleKey(u *UI, k Key) bool {
	switch k.Kind {
	case KeyUp:
		m.move(-1)
	case KeyDown:
		m.move(1)
	case KeyPgUp:
		for i := 0; i < 8; i++ {
			m.move(-1)
		}
	case KeyPgDn:
		for i := 0; i < 8; i++ {
			m.move(1)
		}
	case KeyHome:
		m.jump(true)
	case KeyEnd:
		m.jump(false)
	case KeyEnter:
		if m.selectable(m.Cursor) && m.visible(m.Cursor) {
			m.finish(m.Cursor)
			return true
		}
	case KeyEsc:
		if m.Filter && m.query != "" {
			m.query = ""
			m.Cursor = m.firstSelectable()
			return false
		}
		m.res = MenuResult{Index: -1, Selected: -1, Cancelled: true}
		return true
	case KeyCtrl:
		if k.Rune == 'c' {
			m.res = MenuResult{Index: -1, Selected: -1, Cancelled: true}
			return true
		}
		if k.Rune == 'u' && m.Filter {
			m.query = ""
		}
	case KeyBackspace:
		if m.Filter && m.query != "" {
			rs := []rune(m.query)
			m.query = string(rs[:len(rs)-1])
			m.Cursor = m.firstSelectable()
		}
	case KeyRune:
		if k.Alt {
			break
		}
		if m.Filter {
			m.query += string(k.Rune)
			m.Cursor = m.firstSelectable()
			m.top = 0
			break
		}
		for _, r := range m.Keys {
			if lower(r) == lower(k.Rune) {
				m.res = MenuResult{Index: -1, Key: r, Selected: m.Cursor}
				if !m.selectable(m.Cursor) {
					m.res.Selected = -1
				}
				return true
			}
		}
		for i, it := range m.Items {
			if it.Key != 0 && lower(it.Key) == lower(k.Rune) && m.selectable(i) {
				m.Cursor = i
				m.finish(i)
				return true
			}
		}
	case KeyMouse:
		switch {
		case k.Btn == 64:
			for i := 0; i < 3; i++ {
				m.move(-1)
			}
		case k.Btn == 65:
			for i := 0; i < 3; i++ {
				m.move(1)
			}
		case k.Btn == 0 && k.Press:
			if i, ok := m.rowOf[k.Y]; ok && m.selectable(i) {
				m.Cursor = i
				m.finish(i)
				return true
			}
		}
	case KeyPaste:
		if m.Filter {
			m.query += strings.TrimSpace(strings.ReplaceAll(k.Text, "\n", " "))
			m.Cursor = m.firstSelectable()
		}
	}
	return false
}

func (m *Menu) Render(u *UI) Frame {
	l := u.Layout(m.Banner)
	var body []string

	for _, s := range m.Intro {
		for _, w := range Wrap(s, l.CW) {
			body = append(body, Dim(w))
		}
	}
	if len(m.Intro) > 0 && len(m.Lines) == 0 {
		body = append(body, "")
	}
	body = append(body, m.Lines...)
	if len(m.Intro)+len(m.Lines) > 0 {
		body = append(body, "")
	}
	if m.Filter {
		q := m.query
		if q == "" {
			body = append(body, Dim("Type to filter…"))
		} else {
			body = append(body, Bold("Filter: ")+q+Dim("▏"))
		}
		body = append(body, "")
	}

	reserve := 0
	if m.Status != "" {
		reserve += 2
	}
	reserve += 2
	listH := l.BodyH - len(body) - reserve
	if listH < 3 {
		listH = 3
	}

	vis := m.visibleIdx()
	curPos := 0
	for p, i := range vis {
		if i == m.Cursor {
			curPos = p
		}
	}
	fit := func(top int) int {
		rows, p := 0, top
		for ; p < len(vis); p++ {
			cost := 1
			if m.Items[vis[p]].Heading && p != top {
				cost = 2
			}
			if rows+cost > listH {
				break
			}
			rows += cost
		}
		return p
	}
	if curPos < m.top {
		m.top = curPos
		if m.top > 0 && m.Items[vis[m.top-1]].Heading {
			m.top--
		}
	}
	for m.top < curPos && fit(m.top) <= curPos {
		m.top++
	}
	if m.top >= len(vis) {
		m.top = max(0, len(vis)-1)
	}
	end := fit(m.top)

	labelW := 0
	for _, i := range vis[m.top:end] {
		labelW = max(labelW, Width(Strip(m.Items[i].Label)))
	}
	hasDetail := false
	for _, i := range vis[m.top:end] {
		if m.Items[i].Detail != "" {
			hasDetail = true
		}
	}
	gutterW := 0
	if m.Gutter {
		gutterW = 4
	}
	maxLabel := l.CW - 4 - gutterW
	if hasDetail {
		maxLabel = min(max(labelW, 12), (l.CW-4-gutterW)*3/5)
	}
	labelW = min(labelW, maxLabel)

	m.rowOf = map[int]int{}
	for _, i := range vis[m.top:end] {
		it := m.Items[i]
		if it.Heading {
			if i != vis[m.top] {
				body = append(body, "")
			}
			label := Strip(it.Label)
			if !it.Plain {
				label = strings.ToUpper(label)
			}
			body = append(body, Dim(Bold(label)))
			continue
		}
		m.rowOf[l.BodyTop+len(body)] = i
		gut := ""
		if m.Gutter {
			if it.Key != 0 {
				gut = fmt.Sprintf(" %c  ", it.Key)
			} else {
				gut = "    "
			}
		}
		if i == m.Cursor {
			row := " ► " + gut + Pad(Strip(it.Label), labelW)
			if it.Detail != "" {
				row += "  " + Strip(it.Detail)
			}
			body = append(body, Selected(Pad(row, l.CW)))
			continue
		}
		label := Pad(it.Label, labelW)
		switch {
		case it.Disabled:
			label = Dim(Strip(label))
		case it.Danger:
			label = Red(label)
		}
		row := "   " + Dim(gut) + label
		if it.Detail != "" {
			row += "  " + Dim(it.Detail)
		}
		body = append(body, row)
	}
	if len(vis) == 0 {
		body = append(body, Dim("   Nothing matches."))
	}
	if m.Status != "" {
		body = append(body, "", m.Status)
	}

	hint := ""
	if m.selectable(m.Cursor) {
		hint = m.Items[m.Cursor].Hint
	}
	for len(body) < l.BodyH-2 {
		body = append(body, "")
	}
	if hint != "" {
		body = append(body, "", Dim("  "+Clip(hint, l.CW-4)))
	}

	title := m.Title
	if end-m.top < len(vis) {
		title += Dim(fmt.Sprintf("  (%d/%d)", curPos+1, len(vis)))
	}
	help := m.Help
	if help == "" {
		if m.Filter {
			help = Hints("↑↓", "move", "Enter", "choose", "Esc", "back")
		} else {
			help = Hints("↑↓", "move", "Enter", "select", "Esc", "back")
		}
	}
	return u.Compose(l, Chrome{Title: title, Help: help, Banner: m.Banner}, body)
}
