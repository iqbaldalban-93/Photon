package main

import (
	"fmt"

	"app/internal/tui"
)

func watchAlbumLabel(album string) string {
	switch {
	case album == "":
		return "No album"
	case isAlbumKey(album):
		return "Existing album"
	}
	return "New album “" + album + "”"
}

func (a *app) watchedMenu() {
	cursor := 0
	status := ""
	for {
		folders := a.c.watched()
		items := []tui.MenuItem{}
		if a.c.watching {
			items = append(items, tui.MenuItem{Label: "Stop watching", Key: 's', Detail: tui.Green("● watching"), Hint: "Files are uploaded as they appear, for as long as this window stays open."})
		} else {
			items = append(items, tui.MenuItem{Label: "Start watching", Key: 's', Detail: tui.Dim("○ not watching"), Hint: "Monitor the enabled folders and upload new files automatically while this window is open."})
		}
		items = append(items, tui.MenuItem{Label: "Add a folder…", Key: 'a', Hint: "Uses the current destination album."})
		if len(folders) > 0 {
			items = append(items, tui.MenuItem{Label: "Folders", Heading: true})
		}
		for _, f := range folders {
			d := watchAlbumLabel(f.Album)
			if !f.Enabled {
				d = "paused"
			}
			items = append(items, tui.MenuItem{Label: tui.MiddleClip(f.Path, 50), Detail: d, Hint: f.Path})
		}
		m := &tui.Menu{
			Title: "Watched folders", Cursor: cursor, Items: items, Status: status,
			Intro: []string{"New and changed files in a watched folder (including subfolders) are uploaded a few seconds after they stop changing. Files already there are left alone."},
		}
		res := a.u.RunMenu(m)
		status = ""
		if res.Cancelled {
			return
		}
		cursor = res.Index
		switch {
		case res.Index == 0:
			if a.c.watching {
				a.c.stopWatching()
				status = "Stopped watching."
			} else if err := a.c.startWatching(); err != nil {
				a.fail("Could not start watching", err)
			} else {
				status = tui.Green("√ ") + "Watching. Check progress under Activity."
			}
		case res.Index == 1:
			p, ok := a.pickFolder("Folder to watch")
			if !ok {
				continue
			}
			if err := a.c.addWatched(p, a.c.prefs.Album); err != nil {
				a.fail("Could not add the folder", err)
			} else {
				status = tui.Green("√ ") + "Added " + tui.MiddleClip(p, 60)
			}
		default:
			i := res.Index - 3
			if i >= 0 && i < len(folders) {
				a.watchedFolderMenu(folders[i].Path, folders[i].Enabled)
			}
		}
	}
}

func (a *app) watchedFolderMenu(path string, enabled bool) {
	toggle := "Pause this folder"
	if !enabled {
		toggle = "Resume this folder"
	}
	m := &tui.Menu{
		Title: "Watched folder",
		Intro: []string{path},
		Items: []tui.MenuItem{
			{Label: toggle},
			{Label: "Use the current destination album", Hint: "Currently: " + a.destDetail()},
			{Label: "Remove from the list", Danger: true},
		},
	}
	res := a.u.RunMenu(m)
	var err error
	switch res.Index {
	case 0:
		err = a.c.setWatchedEnabled(path, !enabled)
	case 1:
		err = a.c.setWatchedAlbum(path, a.c.prefs.Album)
	case 2:
		err = a.c.removeWatched(path)
	}
	if err != nil {
		a.fail("Could not update the folder", err)
	}
}

var _ = fmt.Sprint
