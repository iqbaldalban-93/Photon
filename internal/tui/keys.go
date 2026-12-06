package tui

import (
	"bytes"
	"unicode/utf8"
)

type KeyKind int

const (
	KeyRune KeyKind = iota
	KeyEnter
	KeyEsc
	KeyTab
	KeyBackTab
	KeyBackspace
	KeyDelete
	KeyInsert
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyCtrl
	KeyPaste
	KeyMouse
)

type Key struct {
	Kind KeyKind
	Rune rune
	Text string
	Alt  bool

	X, Y  int
	Btn   int
	Press bool
}

func (k Key) Is(r rune) bool {
	if k.Kind != KeyRune || k.Alt {
		return false
	}
	return lower(k.Rune) == lower(r)
}

func (k Key) IsCtrl(r rune) bool { return k.Kind == KeyCtrl && k.Rune == r }

func lower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

func parseKeys(buf []byte) (keys []Key, rest []byte) {
	i := 0
	for i < len(buf) {
		b := buf[i]
		switch {
		case b == 0x1b:
			if i+1 == len(buf) {
				keys = append(keys, Key{Kind: KeyEsc})
				i++
				continue
			}
			switch buf[i+1] {
			case '[':
				if bytes.HasPrefix(buf[i:], pasteStart) {
					body := buf[i+len(pasteStart):]
					end := bytes.Index(body, pasteEnd)
					if end < 0 {
						return keys, buf[i:]
					}
					keys = append(keys, Key{Kind: KeyPaste, Text: string(body[:end])})
					i += len(pasteStart) + end + len(pasteEnd)
					continue
				}
				j := i + 2
				for j < len(buf) && (buf[j] < 0x40 || buf[j] > 0x7e) {
					j++
				}
				if j >= len(buf) {
					return keys, buf[i:]
				}
				keys = append(keys, csiKey(string(buf[i+2:j]), buf[j]))
				i = j + 1
			case 'O':
				if i+2 >= len(buf) {
					return keys, buf[i:]
				}
				keys = append(keys, ss3Key(buf[i+2]))
				i += 3
			default:
				k, n := decodeOne(buf[i+1:])
				if n == 0 {
					return keys, buf[i:]
				}
				k.Alt = true
				keys = append(keys, k)
				i += 1 + n
			}
		default:
			k, n := decodeOne(buf[i:])
			if n == 0 {
				return keys, buf[i:]
			}
			keys = append(keys, k)
			i += n
		}
	}
	return keys, nil
}

func decodeOne(b []byte) (Key, int) {
	c := b[0]
	switch {
	case c == '\r' || c == '\n':
		return Key{Kind: KeyEnter}, 1
	case c == '\t':
		return Key{Kind: KeyTab}, 1
	case c == 0x7f || c == 0x08:
		return Key{Kind: KeyBackspace}, 1
	case c == 0x1b:
		return Key{Kind: KeyEsc}, 1
	case c < 0x20:
		return Key{Kind: KeyCtrl, Rune: rune(c) + 'a' - 1}, 1
	}
	if !utf8.FullRune(b) {
		return Key{}, 0
	}
	r, size := utf8.DecodeRune(b)
	return Key{Kind: KeyRune, Rune: r}, size
}

func csiKey(params string, final byte) Key {
	if len(params) > 0 && params[0] == '<' && (final == 'M' || final == 'm') {
		var b, x, y int
		parts := bytes.Split([]byte(params[1:]), []byte{';'})
		if len(parts) == 3 {
			b, x, y = atoi(parts[0]), atoi(parts[1]), atoi(parts[2])
			return Key{Kind: KeyMouse, Btn: b &^ (4 | 8 | 16 | 32), X: x - 1, Y: y - 1, Press: final == 'M'}
		}
		return Key{Kind: KeyRune, Rune: 0}
	}
	p := params
	if i := bytes.IndexByte([]byte(p), ';'); i >= 0 {
		p = p[:i]
	}
	switch final {
	case 'A':
		return Key{Kind: KeyUp}
	case 'B':
		return Key{Kind: KeyDown}
	case 'C':
		return Key{Kind: KeyRight}
	case 'D':
		return Key{Kind: KeyLeft}
	case 'H':
		return Key{Kind: KeyHome}
	case 'F':
		return Key{Kind: KeyEnd}
	case 'Z':
		return Key{Kind: KeyBackTab}
	case '~':
		switch p {
		case "1", "7":
			return Key{Kind: KeyHome}
		case "2":
			return Key{Kind: KeyInsert}
		case "3":
			return Key{Kind: KeyDelete}
		case "4", "8":
			return Key{Kind: KeyEnd}
		case "5":
			return Key{Kind: KeyPgUp}
		case "6":
			return Key{Kind: KeyPgDn}
		}
	}
	return Key{Kind: KeyRune, Rune: 0}
}

func ss3Key(c byte) Key {
	switch c {
	case 'A':
		return Key{Kind: KeyUp}
	case 'B':
		return Key{Kind: KeyDown}
	case 'C':
		return Key{Kind: KeyRight}
	case 'D':
		return Key{Kind: KeyLeft}
	case 'H':
		return Key{Kind: KeyHome}
	case 'F':
		return Key{Kind: KeyEnd}
	}
	return Key{Kind: KeyRune, Rune: 0}
}

func atoi(b []byte) int {
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
