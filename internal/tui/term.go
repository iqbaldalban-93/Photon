package tui

import (
	"bufio"
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

type Terminal struct {
	out     *bufio.Writer
	keys    chan Key
	restore func()
	once    sync.Once
	sigs    chan os.Signal
}

var ErrNotTerminal = errors.New("not running in an interactive terminal")

func Open() (*Terminal, error) {
	restore, err := enableRaw()
	if err != nil {
		return nil, err
	}
	t := &Terminal{
		out:     bufio.NewWriterSize(os.Stdout, 64*1024),
		keys:    make(chan Key, 256),
		restore: restore,
	}
	t.out.WriteString(esc + "[?1049h" + esc + "[?25l" + esc + "[?7l" + esc + "[?2004h")
	if os.Getenv("PHOTON_NO_MOUSE") == "" {
		t.SetMouse(true)
	}
	t.out.WriteString(esc + "]0;Photon Console" + "\x07")
	t.out.WriteString(esc + "[2J" + esc + "[H")
	t.out.Flush()

	t.sigs = make(chan os.Signal, 1)
	signal.Notify(t.sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		if _, ok := <-t.sigs; ok {
			t.Close()
			os.Exit(130)
		}
	}()

	go t.readLoop()
	return t, nil
}

func (t *Terminal) readLoop() {
	buf := make([]byte, 8192)
	var pending []byte
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			var keys []Key
			keys, pending = parseKeys(pending)
			for _, k := range keys {
				if k.Kind == KeyRune && k.Rune == 0 {
					continue
				}
				t.keys <- k
			}
		}
		if err != nil {
			close(t.keys)
			return
		}
	}
}

func (t *Terminal) Close() {
	t.once.Do(func() {
		signal.Stop(t.sigs)
		t.out.WriteString(esc + "[0m" + esc + "[?1000l" + esc + "[?1006l" + esc + "[?2004l" + esc + "[?7h" + esc + "[?25h" + esc + "[?1049l")
		t.out.Flush()
		if t.restore != nil {
			t.restore()
		}
	})
}

func (t *Terminal) Size() (w, h int) {
	w, h = termSize()
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return w, h
}

func (t *Terminal) SetMouse(on bool) {
	if on {
		t.out.WriteString(esc + "[?1000h" + esc + "[?1006h")
	} else {
		t.out.WriteString(esc + "[?1000l" + esc + "[?1006l")
	}
	t.out.Flush()
}
