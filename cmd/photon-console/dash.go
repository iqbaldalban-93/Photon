package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"app/internal/accountsync"
	"app/internal/tui"
)

const (
	tabOverview = iota
	tabUploads
	tabSync
)

var tabNames = []string{"Overview", "Uploads", "Sync"}

type dashScreen struct {
	a   *app
	tab int
	up  *activityScreen
	sy  *syncScreen
}

func (a *app) dashboard(tab int) {
	d := &dashScreen{a: a, tab: tab}
	d.up = &activityScreen{a: a, v: a.c.app.tracker.snapshot()}
	d.sy = &syncScreen{a: a, st: a.c.syncStatus()}
	a.u.Run(d)
}

func (d *dashScreen) Tick(u *tui.UI) {
	d.up.Tick(u)
	d.sy.Tick(u)
}

func (d *dashScreen) HandleKey(u *tui.UI, k tui.Key) bool {
	switch {
	case k.Kind == tui.KeyTab, k.Kind == tui.KeyRight:
		d.tab = (d.tab + 1) % len(tabNames)
		return false
	case k.Kind == tui.KeyBackTab, k.Kind == tui.KeyLeft:
		d.tab = (d.tab + len(tabNames) - 1) % len(tabNames)
		return false
	case k.Kind == tui.KeyRune && !k.Alt && k.Rune >= '1' && k.Rune <= '3':
		d.tab = int(k.Rune - '1')
		return false
	case k.Kind == tui.KeyMouse && k.Btn == 0 && k.Press && k.Y == d.tabsRow(u):
		d.clickTab(u, k.X)
		return false
	}
	switch d.tab {
	case tabUploads:
		return d.up.HandleKey(u, k)
	case tabSync:
		return d.sy.HandleKey(u, k)
	}
	return k.Kind == tui.KeyEsc || k.IsCtrl('c') || k.Is('q') || k.Kind == tui.KeyEnter
}

func (d *dashScreen) tabsRow(u *tui.UI) int { return u.Layout(false).BodyTop }

func (d *dashScreen) clickTab(u *tui.UI, x int) {
	l := u.Layout(false)
	pos := l.Margin + 2
	for i, n := range tabNames {
		w := len(n) + 4
		if x >= pos && x < pos+w {
			d.tab = i
			return
		}
		pos += w + 1
	}
}

func (d *dashScreen) Render(u *tui.UI) tui.Frame {
	l := u.Layout(false)
	var tabs strings.Builder
	tabs.WriteString("  ")
	for i, n := range tabNames {
		label := fmt.Sprintf(" %d %s ", i+1, n)
		if i == d.tab {
			tabs.WriteString(tui.Selected(label))
		} else {
			tabs.WriteString(tui.Dim(label))
		}
		tabs.WriteString(" ")
	}
	body := []string{tabs.String(), ""}
	inner := l
	inner.BodyH -= 2
	inner.BodyTop += 2

	var rows []string
	var help string
	switch d.tab {
	case tabUploads:
		rows, help = d.up.renderBody(u, inner)
	case tabSync:
		rows, help = d.sy.renderBody(u, inner)
	default:
		rows, help = d.overview(u, inner)
	}
	body = append(body, rows...)
	help += tui.Dim("  ·  ") + tui.Hints("Tab", "next view")
	return u.Compose(l, tui.Chrome{Title: "Activity", Help: help}, body)
}

func (d *dashScreen) overview(u *tui.UI, l tui.Layout) ([]string, string) {
	cw := l.CW
	inner := cw - 4
	v := d.up.v
	st := d.sy.st
	var body []string

	var ul []string
	switch {
	case v.Active:
		frac := 0.0
		if v.Total > 0 {
			frac = float64(v.Done) / float64(v.Total)
		}
		label := fmt.Sprintf("%3d%%  %d of %d files", int(frac*100), v.Done, v.Total)
		if v.Phase == "scanning" {
			label = fmt.Sprintf("scanning… %d files found", v.Scanned)
		} else if v.Paused {
			label = "paused  " + label
		}
		ul = append(ul, tui.Bar(max(10, inner-tui.Width(label)-2), frac)+"  "+tui.Bold(label))
		eta := "—"
		if v.Rate > 0 && v.TotalBytes > v.DoneBytes {
			eta = tui.Duration(time.Duration(float64(v.TotalBytes-v.DoneBytes) / v.Rate * float64(time.Second)))
		}
		ul = append(ul, fmt.Sprintf("%s of %s   ·   %s   ·   ETA %s", tui.Bytes(v.DoneBytes), tui.Bytes(v.TotalBytes), tui.Rate(v.Rate), eta)+
			"   "+tui.Spark(v.RateHist, min(24, max(0, inner-70))))
		ul = append(ul, tui.Green("√ ")+fmt.Sprintf("%d uploaded   ", v.Uploaded)+tui.Dim("○ ")+fmt.Sprintf("%d skipped   ", v.Skipped)+failText(v.Failed))
	case v.Finished:
		ul = append(ul, summaryLine(v))
		ul = append(ul, tui.Green("√ ")+fmt.Sprintf("%d uploaded   ", v.Uploaded)+tui.Dim("○ ")+fmt.Sprintf("%d skipped   ", v.Skipped)+failText(v.Failed))
	default:
		ul = append(ul, tui.Dim("Idle. Start an upload from the main menu."))
	}
	body = append(body, tui.Box("Uploads", ul, cw)...)

	var sl []string
	run := d.a.c.syncRunning()
	switch {
	case run || st.Phase == accountsync.PhaseDone || st.Phase == accountsync.PhaseFailed || st.Phase == accountsync.PhaseCancelled:
		total := max(st.Total, st.Finished)
		part := 0.0
		for _, f := range st.Active {
			if f.Total > 0 {
				part += float64(f.Done) / float64(f.Total)
			}
		}
		frac := 0.0
		if total > 0 {
			frac = min(1, (float64(st.Finished)+part)/float64(total))
		}
		label := fmt.Sprintf("%3d%%  %d of %d", int(frac*100), st.Finished, total)
		sl = append(sl, tui.Bar(max(10, inner-tui.Width(label)-2), frac)+"  "+tui.Bold(label))
		state := map[accountsync.Phase]string{
			accountsync.PhaseListing: "reading library", accountsync.PhaseSyncing: "copying", accountsync.PhasePaused: "paused",
			accountsync.PhaseDone: "finished", accountsync.PhaseFailed: "failed", accountsync.PhaseCancelled: "cancelled",
		}[st.Phase]
		sl = append(sl, fmt.Sprintf("%s   ·   %s   ·   %s", tui.Bold(state), tui.Rate(d.sy.rate), tui.Bytes(d.sy.sent)+" transferred")+
			"   "+tui.Spark(d.sy.hist, min(24, max(0, inner-70))))
		sl = append(sl, tui.Green("√ ")+fmt.Sprintf("%d copied   ", st.Copied)+tui.Dim("= ")+fmt.Sprintf("%d already there   ", st.Existed)+failText(st.Failed))
	default:
		sl = append(sl, tui.Dim("Idle. Set it up under Account sync."))
	}
	body = append(body, tui.Box("Account sync", sl, cw)...)

	cfg := d.a.c.cfg()
	var wl []string
	if d.a.c.watching {
		wl = append(wl, tui.Green("● watching")+tui.Dim("  ·  "+tui.Plural(len(cfg.WatchedFolders), "folder", "folders")))
	} else {
		wl = append(wl, tui.Dim("○ not watching  ·  "+tui.Plural(len(cfg.WatchedFolders), "folder", "folders")))
	}
	room := l.BodyH - len(body) - 5
	for i, f := range cfg.WatchedFolders {
		if i >= max(0, min(4, room)) {
			wl = append(wl, tui.Dim(fmt.Sprintf("   … and %d more", len(cfg.WatchedFolders)-i)))
			break
		}
		state := ""
		if !f.Enabled {
			state = "  (paused)"
		}
		wl = append(wl, "   "+tui.MiddleClip(tui.Clean(f.Path), inner-14)+tui.Dim(state))
	}
	body = append(body, tui.Box("Watched folders", wl, cw)...)

	ls := d.a.c.libraryStatus()
	lib := tui.Dim("○ off")
	if ls.Running && len(ls.URLs) > 0 {
		lib = tui.Green("● ") + strings.Join(ls.URLs, "   ")
	}
	if l.BodyH-len(body) >= 3 {
		body = append(body, tui.Box("Browser library", []string{lib}, cw)...)
	}
	return body, tui.Hints("Esc", "back (work keeps running)")
}

func failText(n int) string {
	if n > 0 {
		return tui.Red(fmt.Sprintf("× %d failed", n))
	}
	return tui.Dim("× 0 failed")
}

func summaryLine(v uploadView) string {
	switch {
	case v.Cancelled:
		return tui.Yellow("!") + " " + tui.Bold("Last upload was cancelled")
	case v.Failed > 0:
		return tui.Yellow("!") + " " + tui.Bold("Last upload finished with problems")
	case v.Total == 0:
		return tui.Yellow("!") + " " + tui.Bold("Last upload found no supported files")
	}
	return tui.Green("√") + " " + tui.Bold("Last upload finished") + tui.Dim("  ("+tui.Duration(v.Ended.Sub(v.Started))+")")
}

func (a *app) failuresMenu(fails []failureItem) {
	ticked := map[string]bool{}
	for _, f := range fails {
		ticked[f.Path] = true
	}
	groups := map[string][]failureItem{}
	for _, f := range fails {
		msg := strings.TrimSpace(tui.Clean(f.Msg))
		if msg == "" {
			msg = "unknown error"
		}
		groups[msg] = append(groups[msg], f)
	}
	var order []string
	for m := range groups {
		order = append(order, m)
	}
	sort.Slice(order, func(i, j int) bool {
		if len(groups[order[i]]) != len(groups[order[j]]) {
			return len(groups[order[i]]) > len(groups[order[j]])
		}
		return order[i] < order[j]
	})

	cursor, status := 0, ""
	for {
		var items []tui.MenuItem
		var paths []string
		for _, m := range order {
			items = append(items, tui.MenuItem{Label: fmt.Sprintf("%d×  %s", len(groups[m]), m), Heading: true, Plain: true})
			paths = append(paths, "")
			for _, f := range groups[m] {
				box := tui.Dim("[ ]")
				if ticked[f.Path] {
					box = tui.Green("[x]")
				}
				items = append(items, tui.MenuItem{Label: tui.Clean(filepath.Base(f.Path)), Detail: box, Hint: f.Path})
				paths = append(paths, f.Path)
			}
		}
		n := 0
		for _, t := range ticked {
			if t {
				n++
			}
		}
		res := a.u.RunMenu(&tui.Menu{
			Title: fmt.Sprintf("%s failed", tui.Plural(len(fails), "file", "files")), Items: items, Cursor: cursor, Status: status,
			Keys: []rune{' ', 'a', 'n', 'r', 'e'},
			Help: tui.Hints("Space", "tick", "A", "all", "N", "none", "R", "retry "+fmt.Sprint(n), "E", "export list", "Esc", "back"),
		})
		status = ""
		if res.Cancelled {
			return
		}
		i := res.Selected
		if res.Index >= 0 {
			i = res.Index
		}
		switch {
		case res.Key == 'a':
			for _, f := range fails {
				ticked[f.Path] = true
			}
		case res.Key == 'n':
			ticked = map[string]bool{}
		case res.Key == 'e':
			path, err := exportFailures(fails)
			if err != nil {
				a.fail("Could not write the list", err)
			} else {
				status = tui.Green("√ ") + "Saved " + path
			}
		case res.Key == 'r':
			var retry []string
			for _, f := range fails {
				if ticked[f.Path] {
					retry = append(retry, f.Path)
				}
			}
			if len(retry) == 0 {
				status = tui.Yellow("! ") + "Tick at least one file."
				continue
			}
			if err := a.c.startUpload(retry, a.c.prefs.Album); err != nil {
				a.fail("Could not retry", err)
				continue
			}
			return
		default:
			if i >= 0 && i < len(paths) && paths[i] != "" {
				ticked[paths[i]] = !ticked[paths[i]]
				cursor = i
			}
		}
	}
}

func exportFailures(fails []failureItem) (string, error) {
	name := filepath.Join(dataDir(), "Photon-failed-"+time.Now().Format("20060102-150405")+".txt")
	var b strings.Builder
	for _, f := range fails {
		fmt.Fprintf(&b, "%s\t%s\n", f.Path, strings.ReplaceAll(f.Msg, "\n", " "))
	}
	_ = os.MkdirAll(dataDir(), 0o755)
	return name, os.WriteFile(name, []byte(b.String()), 0o644)
}
