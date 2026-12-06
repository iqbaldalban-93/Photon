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

		m := &tui.Menu{
			Banner: true,
			Gutter: true,
			Cursor: cursor,
			Status: status,
			Items: []tui.MenuItem{
				{Label: "Upload photos & videos", Detail: uploadDetail, Key: '1', Hint: "Browse this computer, tick files or folders and send them to Google Photos."},
				{Label: "Activity", Detail: activityDetail, Key: '2', Hint: "Live progress of uploads: speed, ETA, per-thread status and results."},
				{Label: "Destination album", Detail: a.destDetail(), Key: '3', Hint: "Where uploads go: your library only, a new album, or an existing album."},
				{Label: "Accounts", Detail: accDetail, Key: '4', Hint: "Add, switch or remove the Google accounts Photon uploads with."},
				{Label: "Watched folders", Detail: watchDetail, Key: '5', Hint: "Upload new files automatically as they appear in a folder."},
				{Label: "Account sync", Detail: syncDetail, Key: '6', Hint: "Copy every file of one account to one or more other accounts."},
				{Label: "Browser library", Detail: libDetail, Key: '7', Hint: "Browse and upload to your library from any web browser on your network."},
				{Label: "Settings", Detail: "Threads, quality, dates, proxy…", Key: '8', Hint: "Everything that used to live on the Settings tab."},
				{Label: "Help & about", Key: '9', Hint: "Keyboard shortcuts, supported file types and where your data lives."},
				{Label: "Quit", Key: 'q', Hint: "Close Photon Console."},
			},
			Help: tui.Hints("↑↓", "move", "Enter", "open", "1-9", "jump", "Q", "quit"),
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
		switch res.Index {
		case 0:
			a.uploadFlow(nil)
		case 1:
			a.activity()
		case 2:
			a.chooseDestination()
		case 3:
			a.accountsMenu()
		case 4:
			a.watchedMenu()
		case 5:
			a.syncMenu()
		case 6:
			a.libraryMenu()
		case 7:
			a.settingsMenu()
		case 8:
			a.help()
		case 9:
			if a.confirmQuit() {
				return
			}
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
