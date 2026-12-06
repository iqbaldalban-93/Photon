package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"app/internal/tui"
)

var version = "dev"

func main() {
	args := os.Args[1:]
	for _, a := range args {
		switch a {
		case "-v", "--version", "version":
			fmt.Println("Photon Console", version)
			return
		case "-h", "--help", "help", "/?":
			fmt.Println("Photon Console - interactive menu for Photon (unofficial Google Photos client)")
			fmt.Println()
			fmt.Println("Usage: Photon-Console [file-or-folder ...]")
			fmt.Println("  Paths given on the command line (or dragged onto the .exe) open the upload review.")
			return
		}
	}

	code := 0
	defer func() { pauseIfNeeded(code) }()
	defer func() {
		if r := recover(); r != nil {
			code = 1
			fmt.Fprintf(os.Stderr, "\nPhoton Console crashed: %v\n\n%s\n", r, debug.Stack())
		}
	}()
	code = run(args)
}

func run(args []string) int {
	t, err := tui.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Photon Console needs an interactive terminal:", err)
		return 1
	}
	closed := false
	closeTerm := func() {
		if !closed {
			closed = true
			t.Close()
		}
	}
	defer closeTerm()

	c, err := newCore()
	if err != nil {
		closeTerm()
		fmt.Fprintln(os.Stderr, "Could not start:", err)
		return 1
	}
	defer c.shutdown()

	u := tui.New(t)
	a := newApp(u, c)

	var paths []string
	for _, p := range args {
		p = tui.CleanPath(p)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}

	if len(paths) > 0 {
		a.uploadFlow(paths)
	} else {
		a.offerResume()
	}
	a.mainMenu()
	return 0
}

func pauseIfNeeded(code int) {
	if code == 0 {
		return
	}
	fmt.Fprint(os.Stderr, "\nPress Enter to close this window…")
	bufio.NewReader(os.Stdin).ReadString('\n')
	_ = strings.TrimSpace
}
