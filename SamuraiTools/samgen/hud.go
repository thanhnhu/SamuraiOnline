package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
)

// The fight screen's HUD. The game draws it on the Neo Geo FIX layer: 8x8
// tiles from DATA/063_S1.FIX (one byte a pixel, 0 transparent) coloured by
// palette bank n (entries 16n..16n+15) of palette snapshot 0 in GAME1.PRG.
// Which tile sits where was read off a frame of the running game (its
// framebuffer holds bank*16 + colour for every pixel): rows are 8 px lines
// of the 320x224 picture, columns 8 px columns.
//
//	life bars    lines 2-3; P1 columns 1-17: 1188/1189 then 1160/1169,
//	             P2 columns 22-38: 1160/1169 then 1190/1191 (bank 1)
//	KO emblem    lines 1-3, columns 18-21: tiles 3328-3339 (bank 2)
//	names        line 4, P1 from column 3, P2 ending at column 37:
//	             tile 768 + ASCII (bank 5)
//	timer        lines 5-6, columns 18-21: digit d (1-9) tiles 990+2d,
//	             991+2d over 1246+2d, 1247+2d; 0 is d = 10 (bank 7)
//	POW          lines 25-26; P1 label columns 4-5 (1649/1650 over
//	             1651/1652), gauge 6-13 (1280 over 1335); P2 gauge 26-33
//	             (1280 over 1281), label 34-35 (bank 6)
const (
	fixFile        = "063_S1.FIX"
	fixPaletteBase = 0x14000 // snapshot 0 in GAME1.PRG
	hudSff         = "ss2fight.sff"
	textFont       = "ss2text"
	timeFont       = "ss2time"
)

type fixLayer struct {
	tiles []byte
	pal   [4096]color.NRGBA
}

func loadFix(game string) (*fixLayer, error) {
	tiles, err := os.ReadFile(filepath.Join(game, "DATA", fixFile))
	if err != nil {
		return nil, err
	}
	g1, err := os.ReadFile(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		return nil, err
	}
	f := &fixLayer{tiles: tiles}
	for i := range f.pal {
		c := binary.LittleEndian.Uint16(g1[fixPaletteBase+2*i:])
		f.pal[i] = color.NRGBA{uint8((c >> 10 & 31) * 255 / 31), uint8((c >> 5 & 31) * 255 / 31), uint8((c & 31) * 255 / 31), 255}
	}
	return f, nil
}

// put draws tile t in bank at (x, y).
func (f *fixLayer) put(img *image.NRGBA, x, y, t, bank int) {
	for i := 0; i < 64; i++ {
		if v := int(f.tiles[t*64+i]); v != 0 {
			img.SetNRGBA(x+i%8, y+i/8, f.pal[bank*16+v])
		}
	}
}

// strip draws rows of tiles (all in one bank) into a new image.
func (f *fixLayer) strip(bank int, rows ...[]int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 8*len(rows[0]), 8*len(rows)))
	for r, row := range rows {
		for c, t := range row {
			f.put(img, 8*c, 8*r, t, bank)
		}
	}
	return img
}

func repeat(t, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = t
	}
	return out
}

func greenish(c color.NRGBA) bool {
	return c.A != 0 && int(c.G) > int(c.R)+40 && int(c.G) > int(c.B)+20
}

// splitFill separates a bar into its frame (the fill made the empty colour)
// and the fill alone.
func splitFill(bar *image.NRGBA, empty color.NRGBA, fill func(color.NRGBA) bool) (frame, front *image.NRGBA) {
	b := bar.Bounds()
	frame, front = image.NewNRGBA(b), image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := bar.NRGBAAt(x, y)
			if fill(c) {
				frame.SetNRGBA(x, y, empty)
				front.SetNRGBA(x, y, c)
			} else {
				frame.SetNRGBA(x, y, c)
			}
		}
	}
	return frame, front
}

func flipX(img *image.NRGBA) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.SetNRGBA(b.Max.X-1-(x-b.Min.X), y, img.NRGBAAt(x, y))
		}
	}
	return out
}

// WriteHUD writes the fight screen (fight.def, its sprites and the two
// fonts) into dir.
func WriteHUD(game, dataDir, dir string) error {
	f, err := loadFix(game)
	if err != nil {
		return err
	}
	// Life bars: frame + dark inside, and the green fill on its own.
	p1 := f.strip(1, append([]int{1188}, repeat(1160, 16)...), append([]int{1189}, repeat(1169, 16)...))
	p2 := f.strip(1, append(repeat(1160, 16), 1190), append(repeat(1169, 16), 1191))
	// The bar's dark inner border is what an emptied bar shows.
	empty := color.NRGBA{16, 0, 0, 255}
	for i := 0; i < 64; i++ {
		if v := f.tiles[1169*64+i]; v != 0 {
			if c := f.pal[16+int(v)]; !greenish(c) && c.R < 60 && c.G < 30 {
				empty = c
				break
			}
		}
	}
	p1bg, p1fill := splitFill(p1, empty, greenish)
	p2bg, p2fill := splitFill(p2, empty, greenish)
	ko := f.strip(2, []int{3328, 3329, 3330, 3331}, []int{3332, 3333, 3334, 3335}, []int{3336, 3337, 3338, 3339})
	// POW: the label and an empty gauge; full, the gauge's ticks lit from
	// green to red along it.
	powP1 := f.strip(6, append([]int{1649, 1650}, repeat(1280, 8)...), append([]int{1651, 1652}, repeat(1335, 8)...))
	powP2 := f.strip(6, append(repeat(1280, 8), 1649, 1650), append(repeat(1281, 8), 1651, 1652))
	sprites := []SffSprite{
		{Group: 10, Number: 0, Img: p1bg}, {Group: 11, Number: 0, Img: p1fill},
		{Group: 10, Number: 1, Img: p2bg}, {Group: 11, Number: 1, Img: p2fill},
		{Group: 20, Number: 0, Img: ko},
		{Group: 30, Number: 0, Img: powP1}, {Group: 31, Number: 0, Img: litGauge(powP1, 16, false)},
		{Group: 30, Number: 1, Img: powP2}, {Group: 31, Number: 1, Img: litGauge(powP2, 0, true)},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := WriteSff(filepath.Join(dir, hudSff), sprites, nil); err != nil {
		return err
	}
	// Fonts: group 0, sprite number = character code.
	var text []SffSprite
	for ch := 32; ch < 128; ch++ {
		// The game's font has capitals only; names come in mixed case.
		g := ch
		if g >= 'a' && g <= 'z' {
			g -= 'a' - 'A'
		}
		text = append(text, SffSprite{Group: 0, Number: uint16(ch), Img: f.strip(5, []int{768 + g})})
	}
	var digits []SffSprite
	for d := 0; d <= 9; d++ {
		n := d
		if n == 0 {
			n = 10
		}
		digits = append(digits, SffSprite{Group: 0, Number: uint16('0' + d), Img: f.strip(7, []int{990 + 2*n, 991 + 2*n}, []int{1246 + 2*n, 1247 + 2*n})})
	}
	for _, ft := range []struct {
		name    string
		sprites []SffSprite
		w, h    int
	}{{textFont, text, 8, 8}, {timeFont, digits, 16, 16}} {
		if err := WriteSff(filepath.Join(dir, ft.name+".sff"), ft.sprites, nil); err != nil {
			return err
		}
		def := fmt.Sprintf(`; Generated by SamuraiTools/samgen (hud.go) from the game's FIX layer.
[FNT v2]
fntversion = 2,00
name = "%s"

[Def]
Type = bitmap
BankType = palette
Size = %d,%d
Spacing = 0,0
Offset = 0,0
File = %s.sff
`, ft.name, ft.w, ft.h, ft.name)
		if err := os.WriteFile(filepath.Join(dir, ft.name+".def"), []byte(def), 0o644); err != nil {
			return err
		}
	}
	stock, err := os.ReadFile(filepath.Join(dataDir, "fight.def"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "fight.def"), []byte(mergeFightDef(string(stock), hudFightDef())), 0o644)
}

// litGauge lights an empty gauge's tick pixels, green at the empty end to
// red at the full end; skip is the label's width (kept as is) and
// mirrored a gauge that fills right to left.
func litGauge(empty *image.NRGBA, skip int, mirrored bool) *image.NRGBA {
	b := empty.Bounds()
	out := image.NewNRGBA(b)
	from, to := skip, b.Dx()
	if mirrored {
		from, to = 0, b.Dx()-16
	}
	for y := 0; y < b.Dy(); y++ {
		for x := from; x < to; x++ {
			c := empty.NRGBAAt(x, y)
			if c.A == 0 || int(c.R)+int(c.G)+int(c.B) < 90 {
				continue
			}
			t := float64(x-from) / float64(to-from-1)
			if mirrored {
				t = 1 - t
			}
			r, g := 255.0, 255.0
			if t < 0.5 {
				r = 510 * t
			} else {
				g = 255 - 510*(t-0.5)
			}
			out.SetNRGBA(x, y, color.NRGBA{uint8(r), uint8(g), 0, 255})
		}
	}
	return out
}

// hudFightDef places the pieces where the game draws them (320x240 here,
// the game's 224 lines from the top; the POW gauges keep their distance
// from the bottom). Fonts draw on their baseline, so text sits 8 px (the
// timer's digits 16 px) below the line the game starts it on. The game has
// no portraits on the fight screen, so the stock [Face] goes off screen.
func hudFightDef() string {
	return fmt.Sprintf(`; Generated by SamuraiTools/samgen (hud.go): Samurai Shodown II's fight screen.
[Info]
name = "Samurai Shodown II"
author = "samgen"
localcoord = 320,240

[Files]
sff = %[1]s
snd = fight.snd
font1 = %[2]s.def
font2 = %[3]s.def
fightfx.sff = fightfx.sff
fightfx.air = fightfx.air
common.snd = common.snd

[FightFx]
scale = 1

[Lifebar]
p1.pos = 8,16
p1.bg0.spr = 10,0
p1.front.spr = 11,0
p1.range.x = 135,8
p2.pos = 176,16
p2.bg0.spr = 10,1
p2.front.spr = 11,1
p2.range.x = 0,127

[Powerbar]
p1.pos = 32,216
p1.bg0.spr = 30,0
p1.front.spr = 31,0
p1.range.x = 16,79
p2.pos = 208,216
p2.bg0.spr = 30,1
p2.front.spr = 31,1
p2.range.x = 63,0
p1.counter.font = -1
p2.counter.font = -1

[Name]
p1.pos = 24,40
p1.name.font = 1,0,1
p2.pos = 296,40
p2.name.font = 1,0,-1

[Time]
pos = 160,56
bg.spr = 20,0
bg.offset = -16,-48
counter.font = 2,0,0
counter.offset = 0,0
framespercount = 60

[Face]
p1.pos = -1000,-1000
p2.pos = -1000,-1000

[Combo]
team1.pos = 8,80
team2.pos = 312,80
counter.font = 2,0,1
text.font = 1,0,1
text.text = "HITS"
text.offset = 4,16

[Round]
match.wins = 2
match.maxdrawgames = 1
start.waittime = 30
pos = 160,100
round.time = 100
round.default.font = 1,0,0
round.default.text = "ROUND %%i"
round.default.displaytime = 60
fight.time = 160
fight.font = 1,0,0
fight.text = "FIGHT!"
fight.displaytime = 40
ctrl.time = 30
ko.time = 0
ko.font = 1,0,0
ko.text = "K.O."
ko.displaytime = 60
dko.font = 1,0,0
dko.text = "DOUBLE K.O."
dko.displaytime = 60
to.font = 1,0,0
to.text = "TIME OVER"
to.displaytime = 60
slow.time = 60
over.waittime = 45
over.hittime = 10
over.wintime = 45
over.time = 210
win.font = 1,0,0
win.text = "%%s WINS"
win.displaytime = 60
draw.font = 1,0,0
draw.text = "DRAW GAME"
draw.displaytime = 60
`, hudSff, textFont, timeFont)
}

// mergeFightDef is the engine's stock fight.def with the sections ours
// defines replaced (the engine needs every section, even those samgen
// leaves alone; their sprites are simply not in our .sff) and [Files]
// keeping the stock fonts ours do not replace.
func mergeFightDef(stock, ours string) string {
	sections := func(text string) (order []string, body map[string][]string) {
		body = map[string][]string{}
		cur := ""
		sc := bufio.NewScanner(strings.NewReader(text))
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "[") && strings.Contains(t, "]") {
				cur = strings.ToLower(t[1:strings.Index(t, "]")])
				order = append(order, cur)
			}
			body[cur] = append(body[cur], line)
		}
		return order, body
	}
	sOrder, sBody := sections(stock)
	_, oBody := sections(ours)
	var sb strings.Builder
	sb.WriteString(strings.Join(oBody[""], "\n") + "\n")
	for _, name := range sOrder {
		lines, ok := oBody[name]
		if !ok {
			lines = sBody[name]
		} else if name == "files" {
			// Ours first, then the stock keys ours does not set.
			set := map[string]bool{}
			for _, l := range lines {
				if k := iniKey(l); k != "" {
					set[k] = true
				}
			}
			for _, l := range sBody[name] {
				if k := iniKey(l); k != "" && !set[k] {
					lines = append(lines, l)
				}
			}
		}
		sb.WriteString(strings.Join(lines, "\n") + "\n")
	}
	return sb.String()
}

func iniKey(line string) string {
	t := strings.TrimSpace(strings.SplitN(line, ";", 2)[0])
	if t == "" || strings.HasPrefix(t, "[") || !strings.Contains(t, "=") {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(strings.SplitN(t, "=", 2)[0]))
}
