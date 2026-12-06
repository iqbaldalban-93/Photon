package main

import (
	"fmt"
	"strings"

	"app/internal/credentials"
	"app/internal/tui"
)

const embeddedSetupURL = "https://accounts.google.com/EmbeddedSetup"

func (a *app) accountsMenu() {
	cursor := 0
	status := ""
	for {
		emails := a.c.accounts()
		sel := a.c.selectedAccount()
		items := make([]tui.MenuItem, 0, len(emails)+3)
		for _, e := range emails {
			d := ""
			if credentials.Matches(e, sel) {
				d = tui.Green("● in use")
			}
			items = append(items, tui.MenuItem{Label: e, Detail: d, Hint: "Enter: use this account or remove it."})
		}
		if len(emails) > 0 {
			items = append(items, tui.MenuItem{Label: "", Heading: true})
		}
		items = append(items, tui.MenuItem{Label: "Add an account…", Key: 'a', Hint: "Sign in with Google, or paste a mobile-app credential."})
		m := &tui.Menu{
			Title:  "Accounts",
			Cursor: cursor,
			Items:  items,
			Status: status,
			Intro: []string{
				yesNo(len(emails) > 0, "The account marked “in use” receives your uploads.", "No accounts yet. Add one to start uploading."),
			},
			Keys: []rune{'d'},
			Help: tui.Hints("↑↓", "move", "Enter", "open", "A", "add", "D", "remove", "Esc", "back"),
		}
		res := a.u.RunMenu(m)
		status = ""
		if res.Cancelled {
			return
		}
		if res.Key == 'd' && res.Selected >= 0 && res.Selected < len(emails) {
			a.removeAccount(emails[res.Selected])
			continue
		}
		if res.Index < 0 {
			continue
		}
		cursor = res.Index
		if res.Index >= len(emails) {
			if email := a.addAccount(); email != "" {
				status = tui.Green("√ ") + "Added " + email
				cursor = 0
			}
			continue
		}
		email := emails[res.Index]
		sub := &tui.Menu{
			Title: email,
			Items: []tui.MenuItem{
				{Label: "Use this account for uploads", Key: 'u'},
				{Label: "Remove this account", Key: 'r', Danger: true, Hint: "Forgets the credential stored on this computer. Nothing is deleted from Google."},
			},
		}
		r2 := a.u.RunMenu(sub)
		switch r2.Index {
		case 0:
			a.c.selectAccount(email)
			status = tui.Green("√ ") + "Now using " + email
		case 1:
			a.removeAccount(email)
		}
	}
}

func (a *app) removeAccount(email string) {
	if !a.u.Confirm("Remove account?", []string{email, "", "Photon forgets this account's credential. Your photos stay in Google Photos."}, false) {
		return
	}
	if err := a.c.removeAccount(email); err != nil {
		a.fail("Could not remove the account", err)
	}
}

func (a *app) addAccount() string {
	m := &tui.Menu{
		Title:  "Add an account",
		Gutter: true,
		Items: []tui.MenuItem{
			{Label: "Sign in with Google", Key: '1', Detail: "easiest · no phone needed", Hint: "Sign in in your browser, then paste the oauth_token cookie here."},
			{Label: "Paste a mobile-app credential", Key: '2', Detail: "ReVanced / rooted device", Hint: "The line that starts with androidId=… captured from the Google Photos app."},
		},
	}
	res := a.u.RunMenu(m)
	switch res.Index {
	case 0:
		return a.addViaToken()
	case 1:
		return a.addViaCredential()
	}
	return ""
}

func (a *app) addViaToken() string {
	for {
		m := &tui.Menu{
			Title: "Sign in with Google",
			Intro: []string{
				"1. Open the Google sign-in page and sign in with the account to add. Click “I agree”. The page may keep loading forever — that is expected.",
				"2. Open your browser's developer tools → Application (or Storage) → Cookies → accounts.google.com.",
				"3. Copy only the value of the oauth_token cookie.",
				"4. Come back here and paste it.",
			},
			Gutter: true,
			Items: []tui.MenuItem{
				{Label: "Open the Google sign-in page", Key: 'o', Hint: embeddedSetupURL},
				{Label: "Paste the oauth_token…", Key: 'p', Hint: "The token is single-use: if it fails, sign in again and copy a fresh one."},
			},
		}
		res := a.u.RunMenu(m)
		switch res.Index {
		case 0:
			if err := openURL(embeddedSetupURL); err != nil {
				a.u.Notice(tui.NoticeWarn, "Could not open the browser", "Open this address yourself:", embeddedSetupURL)
			}
		case 1:
			tok, ok := a.u.Input(tui.InputSpec{
				Title: "Sign in with Google", Label: "oauth_token cookie value", Mask: true,
				Placeholder: "paste here (Ctrl+V or right-click)",
				Validate: func(s string) string {
					if strings.TrimSpace(s) == "" {
						return "Paste the token first."
					}
					return ""
				},
				Transform: func(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) },
			})
			if !ok {
				continue
			}
			var email string
			var err error
			if !a.u.Busy("Sign in", "Connecting your account…", func() { email, err = a.c.addToken(tok) }) {
				return ""
			}
			if err != nil {
				a.fail("Could not add the account", err)
				continue
			}
			a.c.selectAccount(email)
			return email
		default:
			return ""
		}
	}
}

func (a *app) addViaCredential() string {
	cred, ok := a.u.Input(tui.InputSpec{
		Title: "Add an account", Label: "Credential", Mask: true,
		Intro:       []string{"Paste the credential string. It starts with androidId= and holds your e-mail and token."},
		Placeholder: "androidId=…&Email=…&Token=…",
		Validate: func(s string) string {
			if strings.TrimSpace(s) == "" {
				return "Paste the credential first."
			}
			return ""
		},
	})
	if !ok {
		return ""
	}
	email, needsBinding, err := a.c.addCredential(cred)
	if err != nil {
		a.fail("Could not add the account", err)
		return ""
	}
	if needsBinding {
		if a.u.Confirm("Token binding key needed", []string{
			"This credential requires a token binding key.",
			"Keep the rooted Android device connected by ADB, and Photon reads it from there.",
			"",
			"Read it from ADB now?",
		}, true) {
			var berr error
			a.u.Busy("ADB", "Reading the binding key…", func() { berr = a.c.addBindingFromADB(email) })
			if berr != nil {
				a.fail("Could not read the binding key", berr)
			}
		}
	}
	return email
}

var _ = fmt.Sprint
