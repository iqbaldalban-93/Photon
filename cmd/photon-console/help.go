package main

import (
	"runtime"

	"app/internal/tui"
)

func (a *app) help() {
	h := func(k, d string) string { return "  " + tui.Bold(tui.Pad(k, 14)) + d }
	lines := []string{
		tui.Bold("Photon Console") + tui.Dim("  ·  the same engine as the desktop app, in a terminal"),
		"",
		tui.Dim(tui.Bold("QUICK START")),
		"  1. Google accounts: add the account to upload with (first time only).",
		"  2. Upload photos & videos: choose files, check the summary, press S.",
		"  3. See progress: watch it run. Esc leaves; uploads keep going.",
		"",
		tui.Dim(tui.Bold("EVERYWHERE")),
		h("↑ ↓", "move the highlight"),
		h("Enter", "choose"),
		h("Esc", "go back / cancel"),
		h("1-8, letters", "shortcuts shown next to menu entries"),
		h("?", "open this help from the main menu"),
		h("Ctrl+L", "redraw the screen"),
		"",
		tui.Dim(tui.Bold("FILE BROWSER")),
		h("Space", "tick or untick the highlighted file or folder"),
		h("Enter / →", "open a folder"),
		h("← / Backspace", "go up one folder"),
		h("A", "tick every supported file in this folder"),
		h("N", "clear all ticks"),
		h("D", "done (with nothing ticked: use the current folder)"),
		h("/ or F", "filter the list by typing; Enter keeps it, Esc clears it"),
		h("S", "sort by name, size or date"),
		h("G", "type or paste a path (you can drag a file or folder into the window)"),
		h("H, V, .", "home folder, drives, show hidden files"),
		"",
		tui.Dim(tui.Bold("MOUSE")),
		h("Click", "choose a menu entry, tick a file, switch a tab"),
		h("Wheel", "scroll lists (turn off under Settings if you prefer to select text)"),
		"",
		tui.Dim(tui.Bold("ACTIVITY (Overview / Uploads / Sync)")),
		h("Tab, ← →, 1-3", "switch view"),
		h("P", "pause / resume"),
		h("C", "cancel the batch"),
		h("F", "failed files: grouped by error, retry ticked ones, export the list"),
		h("Esc", "back to the menu; uploads keep running"),
		"",
		tui.Dim(tui.Bold("TIPS")),
		"  • Drag files or folders onto Photon-Console.exe to jump straight to the upload review.",
		"  • Command line:  Photon-Console [path ...]   or   Photon-Console --version",
		"  • Settings, accounts, watched folders and upload history are shared with the desktop app.",
		"  • Watched folders, account sync and the browser library only run while this window is open.",
		"  • Closing the window while uploading is safe: Photon offers to resume the batch next time.",
		"",
		tui.Dim(tui.Bold("SUPPORTED FILES")),
		"  Photos: avif bmp gif heic heif ico jpg jpeg png tif tiff webp",
		"  RAW:    cr2 cr3 nef arw orf raf rw2 pef sr2 dng",
		"  Video:  3gp 3g2 asf avi divx m2t m2ts m4v mkv mmv mod mov mp4 mpg mpeg mts tod wmv ts",
		"",
		tui.Dim(tui.Bold("WHERE YOUR DATA LIVES")),
		"  Config:  " + a.c.configPath(),
		"  Log:     " + logPath(),
		"",
		tui.Dim("Photon is unofficial and not affiliated with Google.  " + runtime.GOOS + "/" + runtime.GOARCH + "  " + version),
	}
	a.u.Pager("Help & about", lines)
}
