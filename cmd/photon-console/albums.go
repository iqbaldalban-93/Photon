package main

import (
	"fmt"
	"strings"

	"app/internal/tui"
)

func (a *app) chooseDestination() {
	cur := a.c.prefs.Album
	for {
		var savedItems []tui.MenuItem
		acc := a.c.selectedAccount()
		for _, s := range a.c.cfg().SavedAlbums {
			if acc != "" && !strings.EqualFold(s.Account, acc) {
				continue
			}
			savedItems = append(savedItems, tui.MenuItem{Label: s.Name, Detail: "saved album", Hint: "Add to this album."})
		}
		saved := a.c.cfg().SavedAlbums

		items := []tui.MenuItem{
			{Label: "No album", Detail: mark(cur == ""), Key: '1', Hint: "Files go to your library only."},
			{Label: "New album…", Detail: mark(cur != "" && !isAlbumKey(cur)), Key: '2', Hint: "Creates an album with the name you type (or adds to one with exactly that name)."},
			{Label: "Existing album…", Detail: mark(isAlbumKey(cur)), Key: '3', Hint: "Pick one of the albums in your Google Photos account."},
		}
		var savedIdx []int
		if len(savedItems) > 0 {
			items = append(items, tui.MenuItem{Label: "Saved albums", Heading: true})
			for i, s := range saved {
				if acc != "" && !strings.EqualFold(s.Account, acc) {
					continue
				}
				items = append(items, tui.MenuItem{Label: s.Name, Detail: mark(cur == s.Key), Hint: "Saved album. Key: " + s.Key})
				savedIdx = append(savedIdx, i)
			}
		}

		m := &tui.Menu{
			Title:  "Destination album",
			Gutter: true,
			Intro:  []string{"Where should uploaded files go? Current choice: " + a.destDetail()},
			Items:  items,
		}
		res := a.u.RunMenu(m)
		if res.Cancelled {
			return
		}
		switch res.Index {
		case 0:
			a.setDest("", "")
			return
		case 1:
			name, ok := a.u.Input(tui.InputSpec{
				Title: "New album", Label: "Album name",
				Intro:       []string{"Photon creates this album (or reuses one with exactly this name) and adds your uploads to it. An album holds up to 20,000 items; bigger batches are split across several albums."},
				Value:       nameIfNew(cur),
				Placeholder: "e.g. Summer trip 2026",
				Validate: func(s string) string {
					if strings.TrimSpace(s) == "" {
						return "Type a name for the album."
					}
					if isAlbumKey(strings.TrimSpace(s)) {
						return "That looks like an album key. Use “Existing album” for those."
					}
					return ""
				},
				Transform: strings.TrimSpace,
			})
			if ok {
				a.setDest(name, "")
				return
			}
		case 2:
			if a.pickRemoteAlbum() {
				return
			}
		default:
			idx := res.Index - 3 - 1
			if idx >= 0 && idx < len(savedIdx) {
				s := saved[savedIdx[idx]]
				a.setDest(s.Key, s.Name)
				return
			}
		}
	}
}

func mark(b bool) string {
	if b {
		return tui.Green("● selected")
	}
	return ""
}

func nameIfNew(cur string) string {
	if cur != "" && !isAlbumKey(cur) {
		return cur
	}
	return ""
}

func (a *app) setDest(value, name string) {
	a.c.prefs.Album, a.c.prefs.AlbumName = value, name
	a.c.savePrefs()
}

func (a *app) pickRemoteAlbum() bool {
	if a.c.selectedAccount() == "" {
		a.u.Notice(tui.NoticeWarn, "No account", "Add a Google account first (Accounts).")
		return false
	}
	var albums []album
	var err error
	if !a.u.Busy("Albums", "Loading your albums…", func() { albums, err = a.c.listAlbums() }) {
		return false
	}
	if err != nil {
		a.fail("Could not load your albums", err)
		return false
	}
	if len(albums) == 0 {
		a.u.Notice(tui.NoticeInfo, "No albums yet", "Your account has no albums. Use “New album” to create one.")
		return false
	}
	items := make([]tui.MenuItem, len(albums))
	for i, al := range albums {
		name := al.Name
		if name == "" {
			name = al.Key[:min(12, len(al.Key))] + "…"
		}
		items[i] = tui.MenuItem{Label: name, Detail: fmt.Sprintf("%d items", al.Count)}
	}
	m := &tui.Menu{Title: "Existing album", Items: items, Filter: true}
	for i, al := range albums {
		if al.Key == a.c.prefs.Album {
			m.Cursor = i
		}
	}
	res := a.u.RunMenu(m)
	if res.Cancelled || res.Index < 0 {
		return false
	}
	al := albums[res.Index]
	a.setDest(al.Key, al.Name)
	return true
}
