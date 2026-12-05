package main

import (
	"fmt"
	"sort"
	"strings"

	"app/internal/tui"
)

func (a *app) settingsMenu() {
	cursor := 0
	status := ""
	groups := a.c.toggles()
	order := []string{"Quality and dates", "While uploading", "App"}
	for {
		cfg := a.c.cfg()
		type ref struct {
			t       *toggle
			special string
		}
		var items []tui.MenuItem
		var refs []ref

		add := func(it tui.MenuItem, r ref) {
			items = append(items, it)
			refs = append(refs, r)
		}
		head := func(s string) { add(tui.MenuItem{Label: s, Heading: true}, ref{}) }

		head("Speed")
		add(tui.MenuItem{Label: "Upload threads", Detail: fmt.Sprint(cfg.UploadThreads), Hint: "How many files are sent at once (1-32). Lowered automatically when the connection struggles."}, ref{special: "threads"})
		for _, g := range order {
			head(g)
			ts := groups[g]
			for i := range ts {
				t := &ts[i]
				add(tui.MenuItem{Label: t.Title, Detail: tui.OnOff(t.Get()), Hint: t.Desc}, ref{t: t})
			}
		}
		head("Network")
		proxy := cfg.Proxy
		if proxy == "" {
			proxy = tui.Dim("none")
		}
		add(tui.MenuItem{Label: "Proxy", Detail: proxy, Hint: "http://host:port or socks5://host:port. Leave empty for a direct connection."}, ref{special: "proxy"})
		head("Console look")
		accent := a.c.prefs.Accent
		if accent == "" {
			accent = "Mono"
		}
		add(tui.MenuItem{Label: "Accent color", Detail: tui.Accent("██ ") + accent, Hint: "Enter cycles Mono, Cyan, Green, Magenta, Yellow, Blue."}, ref{special: "accent"})
		add(tui.MenuItem{Label: "Compact layout", Detail: tui.OnOff(a.c.prefs.Compact), Hint: "No logo and fewer blank rows: more room on small windows."}, ref{special: "compact"})
		add(tui.MenuItem{Label: "Mouse support", Detail: tui.OnOff(!a.c.prefs.NoMouse), Hint: "Click menu entries and tabs, scroll with the wheel. While on, hold Shift to select text."}, ref{special: "mouse"})
		head("Data")
		add(tui.MenuItem{Label: "Upload history", Detail: fmt.Sprintf("%d files remembered", a.c.historyCount()), Hint: "Forget all remembered uploads. Files are then checked against your library again."}, ref{special: "history"})
		add(tui.MenuItem{Label: "Data folder", Detail: tui.Dim(tui.MiddleClip(dataDir(), 40)), Hint: dataDir() + "  (shared with the desktop app)"}, ref{special: "folder"})

		m := &tui.Menu{Title: "Settings", Items: items, Cursor: cursor, Status: status,
			Help: tui.Hints("↑↓", "move", "Enter", "change", "Esc", "back")}
		res := a.u.RunMenu(m)
		status = ""
		if res.Cancelled {
			return
		}
		cursor = res.Index
		r := refs[res.Index]
		switch {
		case r.t != nil:
			r.t.Set(!r.t.Get())
		case r.special == "threads":
			txt, ok := a.u.Input(tui.InputSpec{Title: "Upload threads", Label: "Files sent at once (1-32)", Value: fmt.Sprint(cfg.UploadThreads), Validate: intRange(1, 32)})
			if ok {
				var n int
				fmt.Sscan(strings.TrimSpace(txt), &n)
				a.c.setThreads(n)
			}
		case r.special == "proxy":
			txt, ok := a.u.Input(tui.InputSpec{Title: "Proxy", Label: "Proxy address", Value: cfg.Proxy, Placeholder: "empty = direct connection", Transform: strings.TrimSpace})
			if ok {
				if err := a.c.setProxy(txt); err != nil {
					a.fail("That proxy address is not valid", err)
				}
			}
		case r.special == "accent":
			cur := 0
			for i, x := range accents {
				if strings.EqualFold(x.name, a.c.prefs.Accent) {
					cur = i
				}
			}
			next := accents[(cur+1)%len(accents)].name
			if next == "Mono" {
				next = ""
			}
			a.c.prefs.Accent = next
			a.c.savePrefs()
			a.applyLook()
		case r.special == "compact":
			a.c.prefs.Compact = !a.c.prefs.Compact
			a.c.savePrefs()
			a.applyLook()
		case r.special == "mouse":
			a.c.prefs.NoMouse = !a.c.prefs.NoMouse
			a.c.savePrefs()
			a.applyLook()
		case r.special == "history":
			if a.u.Confirm("Forget upload history?", []string{"Photon will check every file against your library again on the next upload."}, false) {
				if err := a.c.clearHistory(); err != nil {
					a.fail("Could not clear the history", err)
				} else {
					status = tui.Green("√ ") + "History cleared."
				}
			}
		}
	}
}

var _ = sort.Strings
