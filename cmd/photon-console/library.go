package main

import (
	"fmt"
	"strconv"

	"app/internal/tui"
)

func (a *app) libraryMenu() {
	cursor := 0
	status := ""
	for {
		ls := a.c.libraryStatus()
		state := tui.Dim("○ off")
		if ls.Running {
			state = tui.Green("● running")
		}
		intro := []string{"Serves your Google Photos library to a web browser on this computer or your local network: browse, play videos, manage albums and upload. It runs only while this window is open."}
		var lines []string
		if ls.Running {
			for _, u := range ls.URLs {
				lines = append(lines, tui.Bold("  "+u))
			}
		}
		if ls.Error != "" {
			lines = append(lines, tui.Red("× "+tui.Clean(ls.Error)))
		}
		m := &tui.Menu{
			Title: "Browser library", Cursor: cursor, Status: status, Gutter: true, Intro: intro, Lines: lines,
			Items: []tui.MenuItem{
				{Label: "Turn on the browser library", Key: 'e', Detail: state, Hint: "Starts or stops the local web server."},
				{Label: "Allow other devices on my network", Key: 'l', Detail: tui.OnOff(ls.LAN), Hint: "Off means only this computer can open it. Only enable on networks you trust."},
				{Label: "Port", Key: 'p', Detail: fmt.Sprint(ls.Port)},
				{Label: "Open in browser", Key: 'o', Hint: "Opens the address in your default browser."},
			},
		}
		res := a.u.RunMenu(m)
		status = ""
		if res.Cancelled {
			return
		}
		cursor = res.Index
		switch res.Index {
		case 0:
			ls = a.c.setLibraryEnabled(!ls.Enabled)
			if ls.Error != "" {
				status = tui.Red("× ") + tui.Clean(ls.Error)
			}
		case 1:
			ls = a.c.setLibraryLAN(!ls.LAN)
			if ls.Error != "" {
				status = tui.Red("× ") + tui.Clean(ls.Error)
			}
		case 2:
			txt, ok := a.u.Input(tui.InputSpec{Title: "Browser library", Label: "Port (1024-65535)", Value: fmt.Sprint(ls.Port), Validate: intRange(1024, 65535)})
			if ok {
				p, _ := strconv.Atoi(txt)
				var err error
				ls, err = a.c.setLibraryPort(p)
				if err != nil {
					a.fail("Could not change the port", err)
				} else if ls.Error != "" {
					status = tui.Red("× ") + tui.Clean(ls.Error)
				}
			}
		case 3:
			if !ls.Running || len(ls.URLs) == 0 {
				a.u.Notice(tui.NoticeInfo, "Not running", "Turn on the browser library first.")
				continue
			}
			if err := openURL(ls.URLs[0]); err != nil {
				a.u.Notice(tui.NoticeWarn, "Could not open the browser", "Open this address yourself:", ls.URLs[0])
			}
			status = "First time: open it on this computer and create the web login."
		}
	}
}
