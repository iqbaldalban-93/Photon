package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type PickSpec struct {
	Title       string
	Start       string
	Supported   func(name string) bool
	Selected    []string
	DoneLabel   string
	FoldersOnly bool
	Single      bool
}

func CleanPath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'")
	s = strings.TrimSpace(s)
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, s[1:])
		}
	}
	return s
}

type pickEntry struct {
	name  string
	path  string
	dir   bool
	size  int64
	media bool
	mod   time.Time
}

type pickerScreen struct {
	spec    PickSpec
	dir     string
	all     []pickEntry
	entries []pickEntry
	cursor  int
	top     int
	rows    int
	sel     map[string]bool
	order   []string
	err     string
	hidden  bool
	ok      bool
	nMedia  int
	nDirs   int

	sortBy    int
	query     string
	filtering bool
	rowOf     map[int]int
	margin    int
}

func (u *UI) PickPaths(spec PickSpec) ([]string, bool) {
	p := &pickerScreen{spec: spec, sel: map[string]bool{}}
	for _, s := range spec.Selected {
		p.toggle(s, true)
	}
	start := spec.Start
	if start == "" {
		start, _ = os.UserHomeDir()
	}
	if start == "" {
		start, _ = os.Getwd()
	}
	p.open(start)
	u.Run(p)
	if !p.ok {
		return nil, false
	}
	return append([]string(nil), p.order...), true
}

func (p *pickerScreen) toggle(path string, on bool) {
	if p.sel[path] == on {
		return
	}
	if on {
		if p.spec.Single {
			p.sel = map[string]bool{}
			p.order = nil
		}
		p.sel[path] = true
		p.order = append(p.order, path)
		return
	}
	delete(p.sel, path)
	for i, o := range p.order {
		if o == path {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
}

func (p *pickerScreen) open(dir string) {
	if dir == "" {
		p.showRoots()
		return
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		p.err = "Cannot open that folder: " + shortErr(err)
		return
	}
	p.err = ""
	p.dir = dir
	p.all = p.all[:0]
	p.query, p.filtering = "", false
	p.nMedia, p.nDirs = 0, 0
	for _, de := range des {
		name := de.Name()
		if !p.hidden && isHiddenName(name) {
			continue
		}
		e := pickEntry{name: name, path: filepath.Join(dir, name), dir: de.IsDir()}
		if !e.dir {
			if p.spec.FoldersOnly {
				continue
			}
			if info, err := de.Info(); err == nil {
				e.size = info.Size()
				e.mod = info.ModTime()
				if info.Mode()&os.ModeSymlink != 0 {
					if st, err := os.Stat(e.path); err == nil && st.IsDir() {
						e.dir, e.size = true, 0
					}
				}
			}
		}
		if e.dir {
			p.nDirs++
		} else if p.spec.Supported == nil || p.spec.Supported(name) {
			e.media = true
			p.nMedia++
		}
		if e.mod.IsZero() {
			if info, err := de.Info(); err == nil {
				e.mod = info.ModTime()
			}
		}
		p.all = append(p.all, e)
	}
	p.rebuild()
	p.cursor, p.top = 0, 0
}

func (p *pickerScreen) showRoots() {
	p.dir = ""
	p.err = ""
	p.all = p.all[:0]
	p.query, p.filtering = "", false
	for _, r := range listRoots() {
		p.all = append(p.all, pickEntry{name: r, path: r, dir: true})
	}
	p.nDirs, p.nMedia = len(p.all), 0
	p.rebuild()
}

func (p *pickerScreen) rebuild() {
	q := strings.ToLower(p.query)
	p.entries = p.entries[:0]
	for _, e := range p.all {
		if q == "" || strings.Contains(strings.ToLower(e.name), q) {
			p.entries = append(p.entries, e)
		}
	}
	sort.SliceStable(p.entries, func(i, j int) bool {
		a, b := p.entries[i], p.entries[j]
		if a.dir != b.dir {
			return a.dir
		}
		switch p.sortBy {
		case 1:
			if a.size != b.size {
				return a.size > b.size
			}
		case 2:
			if !a.mod.Equal(b.mod) {
				return a.mod.After(b.mod)
			}
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
	p.cursor, p.top = 0, 0
}

func (p *pickerScreen) up() {
	if p.dir == "" {
		return
	}
	parent := filepath.Dir(p.dir)
	if parent == p.dir || (len(parent) == len(p.dir) && parent == p.dir) {
		if len(listRoots()) > 1 {
			prev := p.dir
			p.showRoots()
			p.selectPath(prev)
		}
		return
	}
	prev := p.dir
	p.open(parent)
	p.selectPath(prev)
}

func (p *pickerScreen) selectPath(path string) {
	for i, e := range p.entries {
		if e.path == path {
			p.cursor = i
			return
		}
	}
}

func (p *pickerScreen) current() (pickEntry, bool) {
	if p.cursor < 0 || p.cursor >= len(p.entries) {
		return pickEntry{}, false
	}
	return p.entries[p.cursor], true
}

func (p *pickerScreen) goTo(u *UI) {
	text, ok := u.Input(InputSpec{
		Title:       p.spec.Title,
		Label:       "Go to folder or file",
		Intro:       []string{"Type or paste a path. You can also drag a file or folder from Explorer into this window."},
		Value:       "",
		Placeholder: p.dir,
		Transform:   CleanPath,
		Validate: func(s string) string {
			if s == "" {
				return "Enter a path."
			}
			if _, err := os.Stat(s); err != nil {
				return "That path does not exist."
			}
			return ""
		},
	})
	if !ok {
		return
	}
	st, err := os.Stat(text)
	if err != nil {
		return
	}
	if st.IsDir() {
		p.open(text)
		return
	}
	p.open(filepath.Dir(text))
	p.selectPath(mustAbs(text))
	p.toggle(mustAbs(text), true)
}

func mustAbs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func (p *pickerScreen) HandleKey(u *UI, k Key) bool {
	if p.filtering {
		switch k.Kind {
		case KeyEnter:
			p.filtering = false
			return false
		case KeyEsc:
			p.query, p.filtering = "", false
			p.rebuild()
			return false
		case KeyBackspace:
			if rs := []rune(p.query); len(rs) > 0 {
				p.query = string(rs[:len(rs)-1])
				p.rebuild()
			} else {
				p.filtering = false
			}
			return false
		case KeyRune:
			if !k.Alt {
				p.query += string(k.Rune)
				p.rebuild()
			}
			return false
		case KeyPaste:
			p.query += strings.TrimSpace(strings.ReplaceAll(k.Text, "\n", " "))
			p.rebuild()
			return false
		case KeyUp, KeyDown, KeyPgUp, KeyPgDn, KeyMouse:
		default:
			return false
		}
	}
	e, have := p.current()
	switch k.Kind {
	case KeyMouse:
		switch {
		case k.Btn == 64:
			p.cursor = max(0, p.cursor-3)
		case k.Btn == 65:
			p.cursor = max(0, min(len(p.entries)-1, p.cursor+3))
		case k.Btn == 0 && k.Press:
			i, ok := p.rowOf[k.Y]
			if !ok {
				break
			}
			if len(p.entries) > i && p.dir != "" && k.X >= p.margin+3 && k.X <= p.margin+6 {
				p.cursor = i
				p.toggle(p.entries[i].path, !p.sel[p.entries[i].path])
			} else if i == p.cursor {
				return p.HandleKey(u, Key{Kind: KeyEnter})
			} else {
				p.cursor = i
			}
		}
	case KeyUp:
		p.cursor = max(0, p.cursor-1)
	case KeyDown:
		p.cursor = min(len(p.entries)-1, p.cursor+1)
	case KeyPgUp:
		p.cursor = max(0, p.cursor-max(1, p.rows-2))
	case KeyPgDn:
		p.cursor = max(0, min(len(p.entries)-1, p.cursor+max(1, p.rows-2)))
	case KeyHome:
		p.cursor = 0
	case KeyEnd:
		p.cursor = max(0, len(p.entries)-1)
	case KeyLeft, KeyBackspace:
		p.up()
	case KeyRight:
		if have && e.dir {
			p.open(e.path)
		}
	case KeyEnter:
		if !have {
			break
		}
		if e.dir {
			p.open(e.path)
		} else if p.spec.Single {
			p.toggle(e.path, true)
			p.ok = true
			return true
		} else {
			p.toggle(e.path, !p.sel[e.path])
			p.cursor = min(len(p.entries)-1, p.cursor+1)
		}
	case KeyEsc:
		return true
	case KeyCtrl:
		if k.Rune == 'c' {
			return true
		}
	case KeyRune:
		if k.Alt {
			break
		}
		switch lower(k.Rune) {
		case ' ':
			if have && p.dir != "" {
				p.toggle(e.path, !p.sel[e.path])
				p.cursor = min(len(p.entries)-1, p.cursor+1)
			}
		case 'a':
			if !p.spec.Single {
				for _, x := range p.entries {
					if x.media {
						p.toggle(x.path, true)
					}
				}
			}
		case 'n':
			p.sel, p.order = map[string]bool{}, nil
		case 'g':
			p.goTo(u)
		case '/', 'f':
			if p.dir != "" {
				p.filtering = true
			}
		case 's':
			p.sortBy = (p.sortBy + 1) % 3
			p.rebuild()
		case 'h':
			if home, err := os.UserHomeDir(); err == nil {
				p.open(home)
			}
		case 'v':
			p.showRoots()
		case '.':
			p.hidden = !p.hidden
			if p.dir != "" {
				p.open(p.dir)
			}
		case 'd':
			if len(p.order) == 0 && p.dir != "" {
				p.toggle(p.dir, true)
			}
			if len(p.order) > 0 {
				p.ok = true
				return true
			}
		case 'q':
			return true
		}
	}
	return false
}

func (p *pickerScreen) Render(u *UI) Frame {
	l := u.Layout(false)
	where := p.dir
	if where == "" {
		where = "This computer"
	}
	body := []string{Bold(LeftClip(where, l.CW))}
	sum := fmt.Sprintf("%s · %s", Plural(p.nDirs, "folder", "folders"), Plural(p.nMedia, "supported file", "supported files"))
	if p.spec.FoldersOnly {
		sum = Plural(p.nDirs, "folder", "folders")
	}
	if n := len(p.order); n > 0 {
		sum += "  ·  " + Green(Plural(n, "item", "items")+" selected")
	}
	sortName := []string{"name", "size", "date"}[p.sortBy]
	sum += Dim("  ·  sorted by " + sortName)
	body = append(body, Dim(sum))
	switch {
	case p.filtering:
		body = append(body, Bold("Filter: ")+p.query+Dim("▏")+Dim("   (Enter keeps it, Esc clears)"))
	case p.query != "":
		body = append(body, Bold("Filter: ")+p.query+Dim("   (/ to change, Esc in filter mode clears)"))
	default:
		body = append(body, "")
	}
	p.margin = l.Margin
	p.rowOf = map[int]int{}

	status := 0
	if p.err != "" {
		status = 2
	}
	listH := l.BodyH - len(body) - status
	if listH < 3 {
		listH = 3
	}
	p.rows = listH

	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+listH {
		p.top = p.cursor - listH + 1
	}
	end := min(len(p.entries), p.top+listH)

	sizeW := 10
	dateW := 12
	for i := p.top; i < end; i++ {
		e := p.entries[i]
		mark := "[ ]"
		if p.sel[e.path] {
			mark = "[x]"
		}
		name := Clean(e.name)
		size := ""
		if e.dir {
			if p.dir != "" {
				name += string(os.PathSeparator)
			}
		} else {
			size = Bytes(e.size)
		}
		nameW := l.CW - 4 - 4 - sizeW - dateW - 1
		date := ""
		if !e.mod.IsZero() && p.dir != "" {
			date = e.mod.Format("2006-01-02")
		}
		p.rowOf[l.BodyTop+len(body)] = i
		if p.dir == "" {
			mark = "   "
		}
		if i == p.cursor {
			row := " ► " + mark + " " + Pad(name, nameW) + PadLeft(size, sizeW) + PadLeft(date, dateW)
			body = append(body, Selected(Pad(row, l.CW)))
			continue
		}
		var nameS string
		switch {
		case e.dir:
			nameS = Bold(Pad(name, nameW))
		case e.media:
			nameS = Pad(name, nameW)
		default:
			nameS = Dim(Pad(name, nameW))
		}
		m := Dim(mark)
		if p.sel[e.path] {
			m = Green(mark)
		}
		body = append(body, "   "+m+" "+nameS+Dim(PadLeft(size, sizeW))+Dim(PadLeft(date, dateW)))
	}
	if len(p.entries) == 0 {
		body = append(body, Dim("   (nothing here)"))
	}
	if p.err != "" {
		for len(body) < l.BodyH-2 {
			body = append(body, "")
		}
		body = append(body, "", Red("× "+Clip(p.err, l.CW-3)))
	}

	done := p.spec.DoneLabel
	if done == "" {
		done = "done"
	}
	doneHint := done + " " + itoa(len(p.order))
	if len(p.order) == 0 {
		doneHint = done
	}
	var help string
	if p.spec.Single {
		help = Hints("Enter", "open/choose", "←", "up", "/", "filter", "S", "sort", "D", doneHint, "G", "path", "Esc", "cancel")
	} else {
		help = Hints("Space", "tick", "Enter", "open", "←", "up", "A", "all", "/", "filter", "S", "sort", "D", doneHint, "G", "path", "Esc", "back")
	}
	title := p.spec.Title
	if title == "" {
		title = "Choose files and folders"
	}
	return u.Compose(l, Chrome{Title: title, Help: help}, body)
}

func isHiddenName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "$recycle.bin", "system volume information", "$winreg.dat", "desktop.ini", "thumbs.db":
		return true
	}
	return false
}

func shortErr(err error) string {
	var pe *os.PathError
	if e, ok := err.(*os.PathError); ok {
		pe = e
		return pe.Err.Error()
	}
	return err.Error()
}
