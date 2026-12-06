package tui

import "testing"

func TestParseKeys(t *testing.T) {
	keys, rest := parseKeys([]byte("a\x1b[A\r\x7f\x1b[3~é"))
	want := []Key{{Kind: KeyRune, Rune: 'a'}, {Kind: KeyUp}, {Kind: KeyEnter}, {Kind: KeyBackspace}, {Kind: KeyDelete}, {Kind: KeyRune, Rune: 'é'}}
	if len(rest) != 0 || len(keys) != len(want) {
		t.Fatalf("got %v rest %q", keys, rest)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("key %d: got %+v want %+v", i, keys[i], want[i])
		}
	}
}

func TestParsePasteAndPartial(t *testing.T) {
	keys, rest := parseKeys([]byte("\x1b[200~hello\nworld\x1b[201~"))
	if len(keys) != 1 || keys[0].Kind != KeyPaste || keys[0].Text != "hello\nworld" {
		t.Fatalf("paste: %+v", keys)
	}
	_, rest = parseKeys([]byte("\x1b[200~unfinished"))
	if len(rest) == 0 {
		t.Fatal("incomplete paste must be kept")
	}
	_, rest = parseKeys([]byte{0xe2, 0x82})
	if len(rest) != 2 {
		t.Fatal("incomplete rune must be kept")
	}
}

func TestWidthClip(t *testing.T) {
	if Width(Bold("abc")) != 3 || Width("日本") != 4 {
		t.Fatal("width")
	}
	if got := Strip(Clip(Bold("abcdefgh"), 5)); got != "abcd…" {
		t.Fatalf("clip: %q", got)
	}
	if Width(Clip("日本語テキスト", 7)) > 7 {
		t.Fatal("wide clip overflow")
	}
	if got := Clean("a\x1b[31mb\n"); got != "a [31mb " {
		t.Fatalf("clean: %q", got)
	}
}

func TestWrapAndMiddle(t *testing.T) {
	for _, l := range Wrap("the quick brown fox jumps over the lazy dog "+string(make([]rune, 0)), 12) {
		if Width(l) > 12 {
			t.Fatalf("line too wide: %q", l)
		}
	}
	if Width(MiddleClip(`C:\Users\someone\Pictures\2024\IMG_0001.jpg`, 20)) > 20 {
		t.Fatal("middle clip")
	}
}
