package main

import (
	"fmt"
	"strings"
	"time"

	"app/internal/accountsync"
	"app/internal/credentials"
	"app/internal/progress"
	"app/internal/tui"
)

func (a *app) syncMenu() {
	cursor := 0
	status := ""
	for {
		ss := a.c.syncSettings()
		accs := a.c.accounts()
		running := a.c.syncRunning()
		targets := "none chosen"
		if len(ss.Targets) > 0 {
			targets = strings.Join(ss.Targets, ", ")
		}
		src := ss.Source
		if src == "" {
			src = "not chosen"
		}
		start := tui.MenuItem{Label: "Start sync", Key: 's', Hint: "Copies every file of the source to each target that does not have it yet."}
		if running {
			start = tui.MenuItem{Label: "View running sync", Key: 's', Detail: tui.Green("running")}
		}
		m := &tui.Menu{
			Title: "Account sync", Cursor: cursor, Status: status, Gutter: true,
			Intro: []string{"Copy the whole library of one account to other accounts. Each file is downloaded once, uploaded to every target, then deleted. Finished files are remembered, so a restart never repeats them."},
			Items: []tui.MenuItem{
				start,
				{Label: "Source account", Key: 'o', Detail: src},
				{Label: "Target accounts", Key: 't', Detail: targets},
				{Label: "Files at once", Key: 'n', Detail: fmt.Sprint(ss.Threads), Hint: "1 to 8 files are copied in parallel."},
				{Label: "Forget sync history", Key: 'h', Detail: fmt.Sprintf("%d remembered", a.c.syncHistoryCount()), Hint: "The next run re-checks every file (files a target already has are still not uploaded twice)."},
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
			if !running {
				if len(accs) < 2 {
					a.u.Notice(tui.NoticeWarn, "Two accounts needed", "Add at least two accounts first (Accounts).")
					continue
				}
				if err := a.c.startSync(); err != nil {
					a.fail("Could not start the sync", err)
					continue
				}
			}
			a.syncDashboard()
		case 1:
			items := make([]tui.MenuItem, len(accs))
			for i, e := range accs {
				items[i] = tui.MenuItem{Label: e, Detail: mark(credentials.Matches(e, ss.Source))}
			}
			if len(items) == 0 {
				a.u.Notice(tui.NoticeWarn, "No accounts", "Add accounts first.")
				continue
			}
			r := a.u.RunMenu(&tui.Menu{Title: "Source account", Items: items})
			if !r.Cancelled {
				if err := a.c.setSyncSource(accs[r.Index]); err != nil {
					a.fail("Could not set the source", err)
				}
			}
		case 2:
			a.pickTargets(accs, ss)
		case 3:
			txt, ok := a.u.Input(tui.InputSpec{Title: "Files at once", Label: "Number of parallel files (1-8)", Value: fmt.Sprint(ss.Threads), Validate: intRange(1, 8)})
			if ok {
				var n int
				fmt.Sscan(txt, &n)
				a.c.setSyncThreads(n)
			}
		case 4:
			if running {
				a.u.Notice(tui.NoticeWarn, "Sync running", "Stop the running sync first.")
			} else if a.u.Confirm("Forget sync history?", []string{"The next sync checks every file again."}, false) {
				if err := a.c.clearSyncHistory(); err != nil {
					a.fail("Could not clear the history", err)
				}
			}
		}
	}
}

func intRange(lo, hi int) func(string) string {
	return func(s string) string {
		var n int
		if _, err := fmt.Sscan(strings.TrimSpace(s), &n); err != nil || n < lo || n > hi {
			return fmt.Sprintf("Enter a number from %d to %d.", lo, hi)
		}
		return ""
	}
}

func (a *app) pickTargets(accs []string, ss syncSettings) {
	chosen := map[string]bool{}
	for _, t := range ss.Targets {
		for _, e := range accs {
			if credentials.Matches(e, t) {
				chosen[e] = true
			}
		}
	}
	cursor := 0
	for {
		var items []tui.MenuItem
		var idx []string
		for _, e := range accs {
			if credentials.Matches(e, ss.Source) {
				continue
			}
			d := tui.Dim("[ ]")
			if chosen[e] {
				d = tui.Green("[x]")
			}
			items = append(items, tui.MenuItem{Label: e, Detail: d})
			idx = append(idx, e)
		}
		if len(items) == 0 {
			a.u.Notice(tui.NoticeWarn, "No other accounts", "Add another account, or choose a different source.")
			return
		}
		res := a.u.RunMenu(&tui.Menu{
			Title: "Target accounts", Items: items, Cursor: cursor,
			Intro: []string{"Space or Enter ticks an account. Press S to save."},
			Keys:  []rune{' ', 's'},
			Help:  tui.Hints("↑↓", "move", "Space", "tick", "S", "save", "Esc", "back"),
		})
		if res.Cancelled {
			return
		}
		if res.Key == 's' {
			var out []string
			for _, e := range idx {
				if chosen[e] {
					out = append(out, e)
				}
			}
			if err := a.c.setSyncTargets(out); err != nil {
				a.fail("Could not save the targets", err)
			}
			return
		}
		i := res.Selected
		if res.Index >= 0 {
			i = res.Index
		}
		if i >= 0 && i < len(idx) {
			chosen[idx[i]] = !chosen[idx[i]]
			cursor = i
		}
	}
}

type syncScreen struct {
	a  *app
	st accountsync.Status

	meter    progress.Meter
	last     map[string]int64
	sent     int64
	rate     float64
	lastRate time.Time
	hist     []float64
}

func (a *app) syncDashboard() { a.dashboard(tabSync) }

func (s *syncScreen) Tick(u *tui.UI) {
	s.st = s.a.c.syncStatus()
	next := make(map[string]int64, len(s.st.Active))
	for _, f := range s.st.Active {
		key := f.MediaKey + "|" + f.Step + "|" + f.Target
		if d := f.Done - s.last[key]; d > 0 {
			s.meter.Add(d)
			s.sent += d
		}
		next[key] = f.Done
	}
	s.last = next
	if now := time.Now(); now.Sub(s.lastRate) >= time.Second {
		s.rate = s.meter.Rate()
		s.lastRate = now
		if s.a.c.syncRunning() && s.st.Phase != accountsync.PhasePaused {
			s.hist = append(s.hist, s.rate)
			if len(s.hist) > 120 {
				s.hist = s.hist[len(s.hist)-120:]
			}
		}
	}
}

func (s *syncScreen) HandleKey(u *tui.UI, k tui.Key) bool {
	running := s.a.c.syncRunning()
	switch {
	case k.Kind == tui.KeyEsc, k.IsCtrl('c'), k.Is('q'), (k.Kind == tui.KeyEnter && !running):
		return true
	case k.Is('p') && running:
		if s.st.Phase == accountsync.PhasePaused {
			s.a.c.resumeSync()
		} else {
			s.a.c.pauseSync()
		}
	case k.Is('c') && running:
		if u.Confirm("Cancel the sync?", []string{"Finished files are remembered, so you can continue later."}, false) {
			s.a.c.cancelSync()
		}
	}
	return false
}

func (s *syncScreen) renderBody(u *tui.UI, l tui.Layout) ([]string, string) {
	st := s.st
	cw := l.CW
	var body []string
	var head string
	switch st.Phase {
	case accountsync.PhaseListing:
		head = tui.Bold("Reading the source library…")
	case accountsync.PhaseSyncing:
		head = tui.Bold("Copying")
	case accountsync.PhasePaused:
		head = tui.Yellow("❚❚") + " " + tui.Bold("Paused")
	case accountsync.PhaseDone:
		head = tui.Green("√") + " " + tui.Bold("Sync finished")
	case accountsync.PhaseCancelled:
		head = tui.Yellow("!") + " " + tui.Bold("Cancelled")
	case accountsync.PhaseFailed:
		head = tui.Red("×") + " " + tui.Bold("Sync failed")
	default:
		head = tui.Bold("Idle")
	}
	run := s.a.c.syncRunning()
	right := ""
	if run && st.Phase != accountsync.PhasePaused {
		right = u.Spinner(12)
	}
	body = append(body, tui.Spread(head, right, cw))
	body = append(body, tui.Dim(tui.Clip(st.Source+"  →  "+strings.Join(st.Targets, ", "), cw)))
	if st.Error != "" {
		body = append(body, tui.Red("× "+tui.Clip(tui.Clean(st.Error), cw-3)))
	}

	total := st.Total
	if total < st.Finished {
		total = st.Finished
	}
	part := 0.0
	for _, f := range st.Active {
		if f.Total > 0 {
			part += float64(f.Done) / float64(f.Total)
		}
	}
	frac := 0.0
	if total > 0 {
		frac = (float64(st.Finished) + part) / float64(total)
		if frac > 1 {
			frac = 1
		}
	}
	counts := fmt.Sprintf("%d of %d%s", st.Finished, total, yesNo(st.ListingDone, "", "+"))
	pct := fmt.Sprintf("%3d%%", int(frac*100))
	barW := max(10, cw-4-len(pct)-len(counts)-4)
	elapsed := time.Since(st.Started)
	if !st.Ended.IsZero() {
		elapsed = st.Ended.Sub(st.Started)
	}
	if st.Started.IsZero() {
		elapsed = 0
	}
	eta := "—"
	if run && st.Phase == accountsync.PhaseSyncing && st.ListingDone && frac > 0.001 && frac < 1 {
		eta = tui.Duration(time.Duration(float64(elapsed) * (1 - frac) / frac))
	} else if run && !st.ListingDone {
		eta = "after the library is read"
	}
	l2 := fmt.Sprintf("%s transferred   ·   %s   ·   ETA %s   ·   elapsed %s",
		tui.Bytes(s.sent), tui.Rate(s.rate), eta, tui.Duration(elapsed))
	l3 := tui.Green("√ ") + fmt.Sprintf("%d copied", st.Copied) + "    " +
		tui.Dim("= ") + fmt.Sprintf("%d already there", st.Existed) + "    " +
		tui.Dim("○ ") + fmt.Sprintf("%d done before", st.Skipped) + "    "
	if st.Failed > 0 {
		l3 += tui.Red(fmt.Sprintf("× %d failed", st.Failed))
	} else {
		l3 += tui.Dim("× 0 failed")
	}
	if !st.ListingDone {
		l3 += tui.Dim(fmt.Sprintf("    ·  %d library items read", st.Listed))
	}
	box := []string{tui.Bar(barW, frac) + "  " + tui.Bold(pct) + "  " + counts, l2, l3}
	if len(s.hist) > 1 {
		peak := 0.0
		for _, r := range s.hist {
			peak = max(peak, r)
		}
		box = append(box, tui.Dim("speed ")+tui.Spark(s.hist, min(60, cw-34))+tui.Dim("  peak "+tui.Rate(peak)))
	}
	body = append(body, tui.Box("Progress", box, cw)...)

	if len(st.Active) > 0 {
		body = append(body, "", tui.Dim(tui.Bold("IN PROGRESS")))
		nameW := max(16, cw/4)
		for _, f := range st.Active {
			if len(body) >= l.BodyH-2 {
				break
			}
			var bar, pc, info string
			if f.Total > 0 {
				f2 := float64(f.Done) / float64(f.Total)
				bar = tui.Bar(14, f2)
				pc = fmt.Sprintf("%3d%%", int(f2*100))
				info = tui.Bytes(f.Done) + " / " + tui.Bytes(f.Total)
			} else {
				bar = u.Spinner(14)
				pc = "  …"
				if f.Done > 0 {
					info = tui.Bytes(f.Done)
				}
			}
			target := ""
			if f.Target != "" {
				target = "  → " + strings.SplitN(f.Target, "@", 2)[0]
			}
			row := " " + tui.Pad(tui.Clean(f.FileName), nameW) + " " + tui.Pad(tui.Dim(f.Step), 12) + bar + " " + tui.Bold(pc) + "  " + tui.Dim(info) + tui.Dim(tui.Clip(tui.Clean(target), 24))
			body = append(body, row)
		}
	}
	if len(st.Failures) > 0 {
		body = append(body, "", tui.Dim(tui.Bold("FAILURES")))
		for i := len(st.Failures) - 1; i >= 0 && len(body) < l.BodyH-1; i-- {
			f := st.Failures[i]
			body = append(body, " "+tui.Red("×")+" "+tui.Pad(tui.Clean(f.FileName), max(14, cw/3))+" "+tui.Dim(tui.Clip(tui.Clean(f.Error), cw-max(14, cw/3)-6)))
		}
	}
	help := tui.Hints("Enter", "back")
	if run {
		help = tui.Hints("P", yesNo(st.Phase == accountsync.PhasePaused, "resume", "pause"), "C", "cancel", "Esc", "back (keeps running)")
	}
	return body, help
}
