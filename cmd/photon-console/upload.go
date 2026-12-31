package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"app/backend"
	"app/internal/tui"
)

func (a *app) uploadFlow(paths []string) {
	if a.c.selectedAccount() == "" {
		if a.u.Confirm("No Google account yet", []string{
			"Photon needs a Google account to upload with.",
			"",
			"Add one now?",
		}, true) {
			a.accountsMenu()
		}
		if a.c.selectedAccount() == "" {
			return
		}
	}

	if len(paths) == 0 {
		picked, ok := a.u.PickPaths(tui.PickSpec{
			Title:     "Step 1 of 2  ›  Choose what to upload",
			Start:     a.startDir(),
			Supported: a.c.supported,
			DoneLabel: "next",
		})
		if !ok {
			return
		}
		paths = picked
	}
	if len(paths) > 0 {
		a.lastDir = filepath.Dir(paths[0])
		if st, err := os.Stat(paths[0]); err == nil && st.IsDir() {
			a.lastDir = paths[0]
		}
	}

	for {
		cfg := a.c.cfg()
		intro := []string{}
		intro = append(intro, tui.Bold(tui.Plural(len(paths), "item", "items"))+" to upload")
		for i, p := range paths {
			if i == 5 {
				intro = append(intro, tui.Dim(fmt.Sprintf("   … and %d more", len(paths)-5)))
				break
			}
			mark := "   "
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				mark = " ▸ "
			}
			intro = append(intro, tui.Dim(mark)+tui.MiddleClip(tui.Clean(p), 80))
		}
		intro = append(intro, "",
			tui.Dim("Account       ")+a.c.selectedAccount(),
			tui.Dim("Destination   ")+a.destDetail(),
			tui.Dim("Subfolders    ")+yesNo(cfg.Recursive, "included", "not included (only files directly in each folder)"),
			tui.Dim("Threads       ")+fmt.Sprint(cfg.UploadThreads),
		)
		m := &tui.Menu{
			Gutter: true,
			Items: []tui.MenuItem{
				{Label: "Start upload", Key: 's', Hint: "Send everything above to Google Photos. You can follow progress on the next screen."},
				{Label: "Change album", Detail: a.destDetail(), Key: 'd', Hint: "No album, a new album or an existing one."},
				{Label: "Include subfolders", Detail: yesNo(cfg.Recursive, "On", "Off"), Key: 'f', Hint: "Press Enter to switch. On: also upload files inside the folders you chose."},
				{Label: "Change files", Key: 'c', Hint: "Go back to the file browser."},
				{Label: "Cancel", Key: 'x', Hint: "Return to the main menu."},
			},
			Help: tui.Hints("S", "start upload", "↑↓", "move", "Enter", "select", "Esc", "cancel"),
		}
		m.Lines = intro
		m.Title = "Step 2 of 2  ›  Check and start"
		res := a.u.RunMenu(m)
		if res.Cancelled {
			return
		}
		switch res.Index {
		case 0:
			if err := a.c.startUpload(paths, a.c.prefs.Album); err != nil {
				a.fail("Could not start the upload", err)
				return
			}
			a.activity()
			return
		case 1:
			a.chooseDestination()
		case 2:
			a.c.cm.SetRecursive(!cfg.Recursive)
		case 3:
			picked, ok := a.u.PickPaths(tui.PickSpec{
				Title: "Choose what to upload", Start: a.startDir(), Supported: a.c.supported,
				Selected: paths, DoneLabel: "next",
			})
			if ok {
				paths = picked
			}
		case 4:
			return
		}
	}
}

func yesNo(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}

func (a *app) offerResume() {
	batch := a.c.resumable()
	if batch == nil {
		return
	}
	if a.c.selectedAccount() == "" {
		return
	}
	if a.u.Confirm("Resume your last upload?", []string{
		fmt.Sprintf("The previous session ended with %s still waiting to upload.", tui.Plural(backend.NewResumableBatchInfo(batch).Total, "file", "files")),
		"Files that were already sent are skipped automatically.",
	}, true) {
		if err := a.c.resumeUpload(batch); err != nil {
			a.fail("Could not resume", err)
			return
		}
		a.activity()
	}
}

type activityScreen struct {
	a        *app
	v        uploadView
	status   string
	statusAt time.Time
}

func (a *app) activity() { a.dashboard(tabUploads) }

func (s *activityScreen) Tick(u *tui.UI) { s.v = s.a.c.app.tracker.snapshot() }

func (s *activityScreen) flash(msg string) { s.status, s.statusAt = msg, time.Now() }

func (s *activityScreen) HandleKey(u *tui.UI, k tui.Key) bool {
	v := s.a.c.app.tracker.snapshot()
	switch {
	case k.Kind == tui.KeyEsc, k.IsCtrl('c'), k.Is('q'):
		return true
	case k.Kind == tui.KeyEnter && !v.Active:
		return true
	case k.Is('p') && v.Active:
		if v.Paused {
			s.a.c.resumeUploads()
			s.flash("Resumed")
		} else {
			s.a.c.pauseUploads()
			s.flash("Paused: files already in flight finish first")
		}
	case k.Is('c') && v.Active:
		if u.Confirm("Cancel the upload?", []string{"Files that are already uploaded stay in your library.", "Everything still waiting is dropped."}, false) {
			s.a.c.cancelUploads()
			s.flash("Cancelling…")
		}
	case k.Is('f') && len(v.Failures) > 0:
		s.a.failuresMenu(v.Failures)
	case k.Is('r') && !v.Active && len(v.Failures) > 0:
		var paths []string
		for _, f := range v.Failures {
			paths = append(paths, f.Path)
		}
		if err := s.a.c.startUpload(paths, s.a.c.prefs.Album); err != nil {
			s.a.fail("Could not retry", err)
		}
	case k.Is('u') && !v.Active:
		s.a.uploadFlow(nil)
		return true
	}
	return false
}

func (s *activityScreen) renderBody(u *tui.UI, l tui.Layout) ([]string, string) {
	v := s.v
	var body []string
	cw := l.CW

	if !v.Active && !v.Finished {
		body = append(body, "", "  "+tui.Bold("Nothing is uploading right now."), "",
			"  "+tui.Dim("Start an upload from the main menu, or turn on watched folders"),
			"  "+tui.Dim("to send new files automatically."))
		return body, tui.Hints("Esc", "back")
	}

	var head string
	switch {
	case v.Active && v.Paused:
		head = tui.Yellow("❚❚") + " " + tui.Bold("Paused")
	case v.Active && v.Phase == "scanning":
		head = tui.Bold("Scanning folders…") + tui.Dim(fmt.Sprintf("  %d files found", v.Scanned))
	case v.Active && v.Phase == "adding":
		head = tui.Bold("Adding to album…")
	case v.Active:
		head = tui.Bold("Uploading")
		if v.Retrying {
			head += tui.Dim("  (retrying failed files)")
		}
	case v.Cancelled:
		head = tui.Yellow("!") + " " + tui.Bold("Cancelled")
	case v.Failed > 0:
		head = tui.Yellow("!") + " " + tui.Bold("Finished with problems")
	case v.Total == 0:
		head = tui.Yellow("!") + " " + tui.Bold("No supported files found")
	default:
		head = tui.Green("√") + " " + tui.Bold("All done")
	}
	right := ""
	if v.Active && !v.Paused {
		right = u.Spinner(12)
	}
	body = append(body, tui.Spread(head, right, cw))
	if v.AlbumNote != "" {
		body = append(body, tui.Dim(tui.Clip(v.AlbumNote, cw)))
	} else if a := s.a.c.prefs.Album; a != "" && v.Active {
		body = append(body, tui.Dim("Album: "+s.a.destDetail()))
	} else {
		body = append(body, "")
	}

	frac := 0.0
	if v.Total > 0 {
		frac = float64(v.Done) / float64(v.Total)
	}
	inner := cw - 4
	pct := fmt.Sprintf("%3d%%", int(frac*100))
	counts := fmt.Sprintf("%d of %d files", v.Done, v.Total)
	barW := max(10, inner-len(pct)-len(counts)-4)
	line1 := tui.Bar(barW, frac) + "  " + tui.Bold(pct) + "  " + counts

	eta := "—"
	if v.Rate > 0 && v.TotalBytes > v.DoneBytes {
		eta = tui.Duration(time.Duration(float64(v.TotalBytes-v.DoneBytes) / v.Rate * float64(time.Second)))
	}
	elapsed := time.Since(v.Started)
	if !v.Ended.IsZero() {
		elapsed = v.Ended.Sub(v.Started)
	}
	var line2 string
	if v.Active {
		line2 = fmt.Sprintf("%s of %s   ·   %s   ·   ETA %s", tui.Bytes(v.DoneBytes), tui.Bytes(v.TotalBytes), tui.Rate(v.Rate), eta)
	} else {
		line2 = fmt.Sprintf("%s sent   ·   took %s", tui.Bytes(v.DoneBytes), tui.Duration(elapsed))
	}
	line3 := tui.Green("√ ") + fmt.Sprintf("%d uploaded", v.Uploaded) + "    " +
		tui.Dim("○ ") + fmt.Sprintf("%d skipped", v.Skipped) + "    "
	if v.Failed > 0 {
		line3 += tui.Red("× ") + tui.Red(fmt.Sprintf("%d failed", v.Failed))
	} else {
		line3 += tui.Dim("× 0 failed")
	}
	if v.QueuedBatches > 0 {
		line3 += tui.Dim(fmt.Sprintf("    + %d queued", v.QueuedBatches))
	}
	if !(v.Active && v.Phase == "scanning" && v.Total == 0) {
		box := []string{line1, line2, line3}
		if len(v.RateHist) > 1 {
			peak := 0.0
			for _, r := range v.RateHist {
				peak = max(peak, r)
			}
			box = append(box, tui.Dim("speed ")+tui.Spark(v.RateHist, min(60, inner-30))+tui.Dim("  peak "+tui.Rate(peak)))
		}
		body = append(body, tui.Box("Overall", box, cw)...)
	}

	remaining := l.BodyH - len(body) - 2
	if v.Active && len(v.Workers) > 0 && remaining > 4 {
		maxW := min(len(v.Workers), max(2, (remaining-3)/2))
		shown := 0
		body = append(body, "", tui.Dim(tui.Bold("THREADS")))
		if v.Max > 0 && v.Limit < v.Max {
			body[len(body)-1] += tui.Dim(fmt.Sprintf("  (slowed to %d of %d: connection is struggling)", v.Limit, v.Max))
		}
		for _, w := range v.Workers {
			if shown >= maxW {
				break
			}
			body = append(body, workerRow(w, cw))
			shown++
		}
		remaining = l.BodyH - len(body) - 2
	}
	if remaining > 3 && len(v.Recent) > 0 {
		body = append(body, "", tui.Dim(tui.Bold("RECENT")))
		n := min(len(v.Recent), l.BodyH-len(body)-2)
		for i := 0; i < n; i++ {
			it := v.Recent[len(v.Recent)-1-i]
			body = append(body, recentRow(it, cw))
		}
	}

	for len(body) < l.BodyH-1 {
		body = append(body, "")
	}
	status := ""
	if s.status != "" && time.Since(s.statusAt) < 4*time.Second {
		status = tui.Bold(s.status)
	} else if n := len(v.Warnings); n > 0 {
		status = tui.Yellow("! ") + tui.Dim(tui.Clip(tui.Clean(v.Warnings[n-1]), cw-3))
	}
	body = append(body, status)

	var help string
	switch {
	case v.Active && v.Paused:
		help = tui.Hints("P", "resume", "C", "cancel", "Esc", "back (keeps running)")
	case v.Active:
		help = tui.Hints("P", "pause", "C", "cancel", "Esc", "back (keeps running)")
	default:
		pairs := []string{"Enter", "back", "U", "upload more"}
		if len(v.Failures) > 0 {
			pairs = append(pairs, "F", "failures", "R", "retry failed")
		}
		help = tui.Hints(pairs...)
	}
	return body, help
}

func workerRow(w backend.ThreadStatus, cw int) string {
	name := tui.Clean(w.FileName)
	if name == "" {
		name = tui.Dim("idle")
	}
	status := w.Status
	barW := 14
	var bar, pct string
	switch {
	case w.Status == "uploading" && w.BytesTotal > 0:
		f := float64(w.BytesUploaded) / float64(w.BytesTotal)
		bar = tui.Bar(barW, f)
		pct = fmt.Sprintf("%3d%%", int(f*100))
		status = tui.Bytes(w.BytesUploaded) + " / " + tui.Bytes(w.BytesTotal)
	case w.Status == "hashing", w.Status == "checking", w.Status == "finalizing":
		bar = tui.Dim(strings.Repeat("░", barW))
		status = w.Status + "…"
		if w.Message != "" {
			status = tui.Clean(w.Message)
		}
	case w.Status == "error":
		bar = tui.Red(strings.Repeat("×", barW))
		status = tui.Clean(w.Message)
	case w.Status == "idle", w.Status == "completed":
		bar = tui.Dim(strings.Repeat("░", barW))
		status = tui.Clean(w.Message)
		if w.Status == "idle" {
			name = tui.Dim(status)
			status = ""
		}
	default:
		bar = tui.Dim(strings.Repeat("░", barW))
	}
	if w.Attempt > 1 {
		status += fmt.Sprintf("  (try %d)", w.Attempt)
	}
	nameW := max(12, cw-6-barW-6-24)
	return fmt.Sprintf(" %s  %s  %s %s  %s", tui.Dim(fmt.Sprintf("%2d", w.WorkerID+1)),
		tui.Pad(name, nameW), bar, tui.Dim(pct), tui.Dim(tui.Clip(status, 24)))
}

func recentRow(it recentItem, cw int) string {
	var icon string
	switch it.Kind {
	case "ok":
		icon = tui.Green("√")
	case "skip":
		icon = tui.Dim("○")
	default:
		icon = tui.Red("×")
	}
	nameW := min(40, max(16, cw/2))
	note := tui.Dim(tui.Clip(tui.Clean(it.Note), max(8, cw-nameW-10)))
	if it.Kind == "fail" {
		note = tui.Red(tui.Clip(tui.Clean(it.Note), max(8, cw-nameW-10)))
	}
	return " " + icon + "  " + tui.Pad(tui.Clean(it.Path), nameW) + "  " + note
}
