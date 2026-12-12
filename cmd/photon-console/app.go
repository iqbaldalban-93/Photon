package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"app/internal/tui"
)

type app struct {
	u       *tui.UI
	c       *core
	lastDir string
}

func newApp(u *tui.UI, c *core) *app {
	a := &app{u: u, c: c}
	u.Tagline = "Unofficial Google Photos client  ·  console edition"
	u.HeaderRight = a.headerRight
	u.StatusLine = a.statusLine
	a.applyLook()
	return a
}

var accents = []struct{ name, code string }{
	{"Mono", ""}, {"Cyan", "36"}, {"Green", "32"}, {"Magenta", "35"}, {"Yellow", "33"}, {"Blue", "34"},
}

func accentCode(name string) string {
	for _, x := range accents {
		if strings.EqualFold(x.name, name) {
			return x.code
		}
	}
	return ""
}

func (a *app) applyLook() {
	tui.SetAccent(accentCode(a.c.prefs.Accent))
	a.u.Compact = a.c.prefs.Compact
	a.u.SetMouse(!a.c.prefs.NoMouse)
}

func (a *app) statusLine() string {
	var parts []string
	if v := a.c.app.tracker.snapshot(); v.Active {
		switch {
		case v.Paused:
			parts = append(parts, "uploads paused")
		case v.Phase == "scanning":
			parts = append(parts, "scanning folders")
		default:
			p := fmt.Sprintf("↑ %d/%d", v.Done, v.Total)
			if v.Rate > 0 {
				p += " · " + tui.Rate(v.Rate)
			}
			parts = append(parts, p)
		}
	}
	if a.c.syncRunning() {
		st := a.c.syncStatus()
		total := max(st.Total, st.Finished)
		p := "sync"
		if total > 0 {
			p += fmt.Sprintf(" %d%%", st.Finished*100/total)
		}
		parts = append(parts, p)
	}
	if a.c.watching {
		parts = append(parts, "watching")
	}
	if ls := a.c.libraryStatus(); ls.Running {
		parts = append(parts, fmt.Sprintf("web :%d", ls.Port))
	}
	if len(parts) == 0 {
		return ""
	}
	return tui.Bold(strings.Join(parts, tui.Dim("  ·  ")))
}

func (a *app) headerRight() string {
	var parts []string
	if v := a.c.app.tracker.snapshot(); v.Active {
		switch {
		case v.Paused:
			parts = append(parts, tui.Yellow("❚❚ paused"))
		case v.Phase == "scanning":
			parts = append(parts, tui.Bold("↑ scanning…"))
		default:
			parts = append(parts, tui.Bold(fmt.Sprintf("↑ %d/%d", v.Done, v.Total)))
		}
	}
	if acc := a.c.selectedAccount(); acc != "" {
		parts = append(parts, tui.Green("●")+" "+tui.Clip(acc, 34))
	} else {
		parts = append(parts, tui.Yellow("○")+tui.Dim(" no account"))
	}
	return strings.Join(parts, tui.Dim("   "))
}

func (a *app) mainMenu() {
	cursor := 0
	status := ""
	for {
		cfg := a.c.cfg()
		v := a.c.app.tracker.snapshot()

		uploadDetail := ""
		activityDetail := "Nothing running"
		switch {
		case v.Active:
			activityDetail = tui.Bold(fmt.Sprintf("%d of %d files", v.Done, v.Total))
			if v.Phase == "scanning" {
				activityDetail = "Scanning folders…"
			}
		case v.Finished:
			activityDetail = "Last run finished — see summary"
		}
		accounts := a.c.accounts()
		accDetail := "None yet — add one to begin"
		switch n := len(accounts); {
		case n == 1:
			accDetail = accounts[0]
		case n > 1:
			accDetail = fmt.Sprintf("%d accounts · %s selected", n, a.c.selectedAccount())
		}
		watchDetail := tui.Plural(len(cfg.WatchedFolders), "folder", "folders")
		if a.c.watching {
			watchDetail += " · " + tui.Green("watching")
		}
		syncDetail := "Copy one account's library to others"
		if a.c.syncRunning() {
			syncDetail = tui.Green("running")
		}
		libDetail := "Off"
		if ls := a.c.libraryStatus(); ls.Running && len(ls.URLs) > 0 {
			libDetail = tui.Green("● ") + ls.URLs[0]
		}

		type entry struct {
			item tui.MenuItem
			run  func() (quit bool)
		}
		open := func(f func()) func() bool { return func() bool { f(); return false } }
		quit := func() bool { return a.confirmQuit() }
		head := func(s string) entry { return entry{item: tui.MenuItem{Label: s, Heading: true}} }
		entries := []entry{
			head("Upload"),
			{tui.MenuItem{Label: "Upload photos & videos", Detail: uploadDetail, Key: '1', Hint: "Step by step: choose files or folders, check the summary, start."}, open(func() { a.uploadFlow(nil) })},
			{tui.MenuItem{Label: "See progress", Detail: activityDetail, Key: '2', Hint: "Live progress, speed, ETA and results. Pause, cancel or retry failed files here."}, open(a.activity)},
			head("Set up"),
			{tui.MenuItem{Label: "Google accounts", Detail: accDetail, Key: '3', Hint: "Add, switch or remove the Google accounts Photon uploads with."}, open(a.accountsMenu)},
			{tui.MenuItem{Label: "Album for uploads", Detail: a.destDetail(), Key: '4', Hint: "Where uploads go: your library only, a new album, or an existing album."}, open(a.chooseDestination)},
			{tui.MenuItem{Label: "Settings", Detail: "Threads, quality, dates, proxy…", Key: '5', Hint: "Upload threads, quality, dates, proxy and how this console looks."}, open(a.settingsMenu)},
			head("Automatic"),
			{tui.MenuItem{Label: "Watch folders", Detail: watchDetail, Key: '6', Hint: "Upload new files automatically as they appear in a folder."}, open(a.watchedMenu)},
			{tui.MenuItem{Label: "Copy between accounts", Detail: syncDetail, Key: '7', Hint: "Copy every file of one account to one or more other accounts."}, open(a.syncMenu)},
			{tui.MenuItem{Label: "Browser library", Detail: libDetail, Key: '8', Hint: "Browse and upload to your library from any web browser on your network."}, open(a.libraryMenu)},
			head("More"),
			{tui.MenuItem{Label: "Help & keys", Key: '?', Hint: "Quick start, keyboard shortcuts, supported file types and where your data lives."}, open(a.help)},
			{tui.MenuItem{Label: "Quit", Key: 'q', Hint: "Close Photon Console."}, quit},
		}
		items := make([]tui.MenuItem, len(entries))
		for i, e := range entries {
			items[i] = e.item
		}
		m := &tui.Menu{
			Banner: true,
			Gutter: true,
			Cursor: cursor,
			Status: status,
			Items:  items,
			Help:   tui.Hints("↑↓", "move", "Enter", "open", "1-8", "jump", "?", "help", "Q", "quit"),
		}
		if len(accounts) == 0 {
			m.Intro = []string{"Start here: add a Google account (3), then choose Upload (1)."}
		}
		res := a.u.RunMenu(m)
		cursor = max(res.Index, 0)
		status = ""

		if res.Cancelled {
			if a.confirmQuit() {
				return
			}
			continue
		}
		if entries[res.Index].run() {
			return
		}
	}
}

func (a *app) destDetail() string {
	p := a.c.prefs
	switch {
	case p.Album == "":
		return "No album"
	case isAlbumKey(p.Album):
		if p.AlbumName != "" {
			return "Existing · " + p.AlbumName
		}
		return "Existing album"
	}
	return "New · " + p.Album
}

func (a *app) confirmQuit() bool {
	var busy []string
	if a.c.app.tracker.snapshot().Active {
		busy = append(busy, "An upload is still running. It will stop, and Photon offers to resume it next time you start.")
	}
	if a.c.syncRunning() {
		busy = append(busy, "An account sync is still running. It can be continued later without repeating finished files.")
	}
	if a.c.watching {
		busy = append(busy, "Watched folders are only monitored while Photon Console is open.")
	}
	if ls := a.c.libraryStatus(); ls.Running {
		busy = append(busy, "The browser library is only available while Photon Console is open.")
	}
	if len(busy) == 0 {
		return true
	}
	return a.u.Confirm("Quit Photon?", append([]string{"Closing the program stops background work:", ""}, busy...), false)
}

func (a *app) fail(title string, err error) {
	a.c.app.log.Error(title, "error", err)
	a.u.Notice(tui.NoticeError, title, err.Error())
}

func (a *app) ok(title string, lines ...string) { a.u.Notice(tui.NoticeOK, title, lines...) }

func (a *app) pickFolder(title string) (string, bool) {
	paths, ok := a.u.PickPaths(tui.PickSpec{
		Title: title, Start: a.startDir(), FoldersOnly: true, Single: true, DoneLabel: "choose",
	})
	if !ok || len(paths) == 0 {
		return "", false
	}
	a.lastDir = paths[0]
	return paths[0], true
}

func (a *app) startDir() string {
	if a.lastDir != "" {
		if st, err := os.Stat(a.lastDir); err == nil && st.IsDir() {
			return a.lastDir
		}
		if d := filepath.Dir(a.lastDir); d != "" {
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				return d
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, sub := range []string{"Pictures", "Downloads"} {
			p := filepath.Join(home, sub)
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				return p
			}
		}
		return home
	}
	return "."
}

func openURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
