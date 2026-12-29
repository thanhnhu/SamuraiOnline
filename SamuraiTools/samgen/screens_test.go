package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScreenSettings(t *testing.T) {
	stock := `[Files]
module =
[VS Screen]
time = 390
fadein.time = 20
[Victory Screen]
enabled = 1
time = 360
cancel.key = b
p1.spr = 9000,2
[Continue Screen]
enabled = 1
counter.9.skiptime = 124
p1.state = 5500
move.snd = 100,0
`
	got := motifSystem(stock, nil, t.TempDir())
	for _, want := range []string{"module = " + screensLua, "counter.9.skiptime = 60", "counter.1.skiptime = 540",
		"counter.end.skiptime = 600", "done.key = a, b, c, x, y, z, s", "p1.spr = 9000,2", "move.snd = 100,0"} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %q", want)
		}
	}
	for _, gone := range []string{"= 390", "\ntime = 360", "= 124", "5500", "fadein.time = 20", "cancel.key = b"} {
		if strings.Contains(got, gone) {
			t.Errorf("stock setting %q is still there", gone)
		}
	}
}

func TestScreensReal(t *testing.T) {
	game := os.Getenv("SAMSHO2_GAME")
	if game == "" {
		t.Skip("SAMSHO2_GAME not set")
	}
	e, err := LoadExe(filepath.Join(game, "SAMURAI2.EXE"))
	if err != nil {
		t.Fatal(err)
	}
	a := &screenArt{exe: e}
	for _, no := range AllCharacters(game) {
		for k := 0; k < quoteKinds; k++ {
			q := a.Quote(no, k)
			if no == 0x10 && k == 3 {
				continue // Mizuki has no mirror match
			}
			if len(q) == 0 || len(q) > 200 {
				t.Errorf("character %02X quote %d has %d letters", no, k, len(q))
			}
			for _, g := range q {
				if g.Line > 3 || g.Col > 32 {
					t.Errorf("character %02X quote %d leaves the box: %v", no, k, g)
					break
				}
			}
		}
	}
	dir := t.TempDir()
	if err := WriteScreens(e, game, dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, screensData))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"D.step = {up=-1,down=1,left=-2,right=2,}", "D.stage[\"b012\"] = 17", "D.char[17][1] = {pose=", "D.anim[90] = {g=90,loop=1"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("data lacks %s", want)
		}
	}
}
