package main

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
)

// The three screens around a fight, rebuilt from the game's own scripts and
// drawn by screens.lua, a module of the generated motif:
//
//   - before a match (scripts 0x423829 and 0x4238D5): the busts of the two
//     fighters, the board of twelve opponents, the names, the fire;
//   - after a won match (0x42BC92, layout 0x42C1E5): the winner and the
//     loser on the stage, then the winner's bust and quote;
//   - Continue (0x427668) and Game Over (0x427AC8).
//
// Their art is the animations of class 0x13: the table of class tables at
// 0x520FE0 gives, for each class, where its list of offsets starts, and
// everything counts from 0x521060. The frames are PLY frames (ply.go).
const (
	classTableVA = 0x520fe0
	classBaseVA  = 0x521060
	menuClass    = 0x13
	menuAnims    = 933
	menuRAM      = 1 // palette snapshot of these screens...
	// ...with rows 208-255 from the backdrop's block, entry 0x11 for the
	// landscape and entry n for the home stage of character n.
	backdropPalVA  = 0x422d44
	backdropPalRow = 208
	backdropLand   = 0x11
	stageLayersVA  = 0x421bf6 // 4 bytes a stage; [2] main layer, [3] far one, record + 1

	paperBGRID   = 0x15
	poseTableVA  = 0x424a63 // u16[4] a character: pose, bust, and their variants
	nameTableVA  = 0x46767d // u16 a line, the English names from line 0x34
	nameFirst    = 0x34
	boardTableVA = 0x4255ef // x, y of the twelve tiles
	loserTableVA = 0x42d164 // u16 a character: the loser's animation
	overTableVA  = 0x4278fe // u8 a character: the same under GAME OVER
	quoteVA      = 0x479de0
	cursorStepVA = 0x425019 // i8 by joystick bits: steps of the select cursor
	quoteKinds   = 4        // three to pick from, and one for a mirror match
	soundSetsVA  = 0x419a0a
	soundRandVA  = 0x4198d4

	screenChars  = 18
	screensSff   = "screens.sff"
	screensSnd   = "screens.snd"
	screensData  = "ss2data.lua"
	screensLua   = "ss2screens.lua"
	arcadeRandom = 12 // tiles on the board; Mizuki comes after them

	// Sprite groups past the menu animations, which use their own numbers.
	sceneGroup   = 1500 // 0 landscape, 1 paper, 2 CONTINUE
	stageGroup   = 1501
	glyphGroup   = 1600 // one group a palette bank
	fighterGroup = 2000 // + 20*character + 10*colour + part
)

//go:embed screens.lua
var screensModule []byte

// menuAnimList is every menu animation the screens use, apart from those
// the tables name.
var menuAnimList = []int{
	0xe7, 0x2fa, 0x2fb, 0x7f, 0x5a, 0x5b, 0x59, 0x2ee, 0x7e, 0x134, 0xcb,
	0xa1, 0xa2, 0xa3, 0xa4,
	0x97, 0x98, 0x99, 0x9a, 0x9b, 0x9c, 0x9d, 0x9e, 0x9f, 0xa0,
}

type screenArt struct {
	exe     *Exe
	g1      *Game1
	game    string
	tables  *pieceTables
	chars   []int
	menu    []*SprFile
	records map[int]*bgrRecord
	sprites []SffSprite
	lua     strings.Builder
}

func (a *screenArt) u16(va uint32) int {
	if b := a.exe.Bytes(va, 2); b != nil {
		return int(binary.LittleEndian.Uint16(b))
	}
	return 0
}

func (a *screenArt) u32(va uint32) int {
	if b := a.exe.Bytes(va, 4); b != nil {
		return int(binary.LittleEndian.Uint32(b))
	}
	return 0
}

// screenPalette is palette RAM with the given backdrop.
func (a *screenArt) screenPalette(backdrop int) ([]color.RGBA, error) {
	ram := a.g1.Palette(menuRAM)
	off := a.u32(backdropPalVA+4*uint32(backdrop)) - game1LoadVA
	n := len(ram) - 16*backdropPalRow
	if off < 0 || off+2*n > len(a.g1.b) {
		return nil, fmt.Errorf("no colours for backdrop %d", backdrop)
	}
	for i := 0; i < n; i++ {
		ram[16*backdropPalRow+i] = rgb555(binary.LittleEndian.Uint16(a.g1.b[off+2*i:]))
	}
	return ram, nil
}

// MenuAnim reads animation no of class 0x13.
func (g *Game1) MenuAnim(no int) (Anim, error) {
	at := func(o int) int {
		if o < 0 || o+4 > len(g.b) {
			return -1
		}
		return int(binary.LittleEndian.Uint32(g.b[o:]))
	}
	base := classBaseVA - game1LoadVA
	table := at(classTableVA - game1LoadVA + 4*menuClass)
	if no < 0 || no >= menuAnims || table < 0 {
		return Anim{}, fmt.Errorf("no menu animation 0x%X", no)
	}
	off := at(base + table + 4*no)
	if off < 0 {
		return Anim{}, fmt.Errorf("no menu animation 0x%X", no)
	}
	an, err := parseAnim(g.b, base+off)
	an.No = no
	return an, err
}

// add composes an animation into sprite group and writes its entry
// {g = group, loop = 1 to restart, {ticks, mirrored}, ...}.
func (a *screenArt) add(group int, an Anim, sprs []*SprFile, ram []color.RGBA) (string, error) {
	if len(an.Frames) == 0 {
		return "", fmt.Errorf("animation 0x%X is empty", an.No)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "{g=%d", group)
	if an.Frames[len(an.Frames)-1].Loop {
		sb.WriteString(",loop=1")
	}
	for i, fr := range an.Frames {
		c, err := Compose(fr, a.tables, a.g1, sprs, ram)
		if err != nil {
			return "", err
		}
		a.sprites = append(a.sprites, SffSprite{Group: uint16(group), Number: uint16(i),
			AxisX: int16(c.AxisX), AxisY: int16(c.AxisY), Img: c.Img})
		face := 1
		if fr.Flags&0x8000 != 0 {
			face = -1
		}
		fmt.Fprintf(&sb, ",{%d,%d}", fr.Time+1, face)
	}
	return sb.String() + "}", nil
}

type bgrRecord struct {
	W, H int
	pix  []int16 // palette RAM index, -1 where empty
}

func (r *bgrRecord) at(x, y int) int {
	if y < 0 || y >= r.H {
		return -1
	}
	return int(r.pix[y*r.W+(x%r.W+r.W)%r.W])
}

// loadBGR decodes every record of the game's .BGR files, by id: rows of runs of
// 12-bit palette RAM indices, eight planes a line (stagegen/bgr.go).
func loadBGR(game string, want map[int]bool) (map[int]*bgrRecord, error) {
	files, _ := filepath.Glob(filepath.Join(game, "DATA", "*.BGR"))
	out := map[int]*bgrRecord{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		u16 := func(o int) int {
			if o < 0 || o+2 > len(b) {
				return -1
			}
			return int(binary.LittleEndian.Uint16(b[o:]))
		}
		n := u16(2)
		for i := 0; i < n && 20+12*i <= len(b); i++ {
			h := 8 + 12*i
			id := u16(h)
			if !want[id] || out[id] != nil {
				continue
			}
			r := &bgrRecord{W: u16(h + 2), H: u16(h + 4)}
			if r.W < 1 || r.H < 1 || r.W > 4096 || r.H > 4096 {
				return nil, fmt.Errorf("%s: record 0x%X is %dx%d", filepath.Base(f), id, r.W, r.H)
			}
			r.pix = make([]int16, r.W*r.H)
			for k := range r.pix {
				r.pix[k] = -1
			}
			row := 8 + 12*n + 2*int(binary.LittleEndian.Uint32(b[h+8:]))
			for line := 0; line < 8*r.H; line++ {
				size, x := u16(row), 0
				if size < 1 {
					break
				}
				for p := row + 2; p < row+2*size; {
					c := u16(p)
					p += 2
					if c < 0 {
						return nil, fmt.Errorf("%s: row past the end", filepath.Base(f))
					}
					if c&0x8000 == 0 {
						x += c
						continue
					}
					for k := 0; k < c&0x7fff; k, p, x = k+1, p+2, x+1 {
						if v := u16(p); v >= 0 && x < r.W {
							r.pix[line/8*r.W+x] = int16(v & 0xfff)
						}
					}
				}
				row += 2 * size
			}
			out[id] = r
		}
	}
	return out, nil
}

type layerAt struct {
	id, camX, camY int
	wrapY          int
}

// picture draws layers back to front into w x 224 pixels.
func (a *screenArt) picture(w int, ram []color.RGBA, layers ...layerAt) (*image.NRGBA, error) {
	img := image.NewNRGBA(image.Rect(0, 0, w, 224))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	for _, l := range layers {
		r := a.records[l.id]
		if r == nil {
			return nil, fmt.Errorf("no background record 0x%X", l.id)
		}
		for y := 0; y < 224; y++ {
			for x := 0; x < w; x++ {
				if v := r.at(x+l.camX, (y+l.camY+selectBGInset)%l.wrapY); v >= 0 {
					c := ram[v]
					img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, 255})
				}
			}
		}
	}
	return img, nil
}

// stageLayers is the win demo's view of a stage: the main layer and the far
// one behind it, wide enough for the whole pan (0x10 to 0x130).
func (a *screenArt) stageLayers(stage int) []layerAt {
	b := a.exe.Bytes(stageLayersVA+4*uint32(stage), 4)
	var out []layerAt
	if b != nil && b[3] != 0 {
		out = append(out, layerAt{int(b[3]) - 1, 0x10, 0x0a, 512})
	}
	if b != nil && b[2] != 0 {
		out = append(out, layerAt{int(b[2]) - 1, 0x10, 0x150, 512})
	}
	return out
}

// quoteGlyph is one 8x16 letter of a quote: its place in the text and its
// tile in the fix layer.
type quoteGlyph struct{ Col, Line, Tile int }

// Quote is what character no says after winning. The words are 0x7ttt for
// the letter made of tiles t and t+1, 0x1000 for a new line and 0x2000 for
// the end.
func (a *screenArt) Quote(no, kind int) []quoteGlyph {
	at := uint32(quoteVA)
	for _, i := range []int{1, no, kind} { // language 1 is English
		at += uint32(a.u16(at + 2*uint32(i)))
	}
	var out []quoteGlyph
	col, line := 0, 0
	for n := 0; n < 400; n++ {
		w := a.u16(at + 2*uint32(n))
		switch w >> 12 & 7 {
		case 2:
			return out
		case 1:
			col, line = 0, line+1
		case 7:
			out = append(out, quoteGlyph{col, line, w & 0xfff})
			col++
		}
	}
	return out
}

// WriteScreens writes the screens' art, sounds, data and code into dir.
func WriteScreens(e *Exe, game, dir string) error {
	g, err := LoadGame1(filepath.Join(game, "DATA", "GAME1.PRG"))
	if err != nil {
		return err
	}
	a := &screenArt{exe: e, g1: g, game: game, chars: AllCharacters(game)}
	if a.tables, err = readPieceTables(e); err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join(game, "DATA", "F*.SPR"))
	for _, f := range files {
		s, err := LoadSpr(f)
		if err != nil {
			return err
		}
		a.menu = append(a.menu, s)
	}
	a.lua.WriteString("-- Generated by SamuraiTools/samgen (screens.go) from the game's data.\nlocal D = {anim = {}, char = {}}\n")
	a.lua.WriteString(cursorSteps(e))
	for _, step := range []func() error{a.addScenes, a.addMenuAnims, a.addFighters} {
		if err := step(); err != nil {
			return err
		}
	}
	sounds := a.addSounds()
	a.lua.WriteString("return D\n")
	if err := WriteSff(filepath.Join(dir, screensSff), a.sprites, nil); err != nil {
		return err
	}
	if err := WriteSnd(filepath.Join(dir, screensSnd), sounds); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, screensData), []byte(a.lua.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, screensLua), screensModule, 0o644)
}

// cursorSteps is how far each direction moves the select cursor along the
// line-up: signed bytes by joystick bits (1 up, 2 down, 4 left, 8 right).
func cursorSteps(e *Exe) string {
	out := "D.step = {"
	for i, name := range []string{"up", "down", "left", "right"} {
		out += fmt.Sprintf("%s=%d,", name, int8(byteAt(e, cursorStepVA+1<<i)))
	}
	return out + "}\n"
}

// landscape is the backdrop of the select, VS and Continue screens, one
// whole turn of it (it slides by a pixel a tick).
func (a *screenArt) landscape() (image.Image, []color.RGBA, error) {
	ram, err := a.screenPalette(backdropLand)
	if err != nil {
		return nil, nil, err
	}
	img, err := a.picture(512, ram, layerAt{selectBGRID, 0, 0, 512})
	return img, ram, err
}

func (a *screenArt) addScenes() error {
	want := map[int]bool{selectBGRID: true, paperBGRID: true}
	for st := 0; st < screenChars; st++ {
		for _, l := range a.stageLayers(st) {
			want[l.id] = true
		}
	}
	var err error
	if a.records, err = loadBGR(a.game, want); err != nil {
		return err
	}
	land, ram, err := a.landscape()
	if err != nil {
		return err
	}
	paper, err := a.picture(320, ram, layerAt{paperBGRID, 0, 0, 512})
	if err != nil {
		return err
	}
	fix, err := loadFix(a.game)
	if err != nil {
		return err
	}
	// CONTINUE: letters of 16x16, four tiles each, A at 0xF00.
	word := "CONTINUE"
	text := image.NewNRGBA(image.Rect(0, 0, 16*len(word), 16))
	for i, c := range word {
		for k := 0; k < 4; k++ {
			fix.put(text, 16*i+8*(k&1), 8*(k>>1), 0xf00+4*int(c-'A')+k, 3)
		}
	}
	for i, img := range []image.Image{land, paper, text} {
		a.sprites = append(a.sprites, SffSprite{Group: sceneGroup, Number: uint16(i), Img: img})
	}
	a.lua.WriteString("D.stage = {}\n")
	for st := 0; st < screenChars; st++ {
		layers := a.stageLayers(st)
		if len(layers) == 0 {
			continue
		}
		ram, err := a.screenPalette(st)
		if err != nil {
			return err
		}
		img, err := a.picture(0x130-0x10+320, ram, layers...)
		if err != nil {
			return fmt.Errorf("stage %d: %w", st, err)
		}
		a.sprites = append(a.sprites, SffSprite{Group: stageGroup, Number: uint16(st), Img: img})
		fmt.Fprintf(&a.lua, "D.stage[%q] = %d\n", strings.ToLower(fmt.Sprintf("B0%02X", st+1)), st)
	}

	// The quotes, and the letters they use in the two text colours.
	used := map[[2]int]bool{}
	a.lua.WriteString("D.quote = {}\n")
	for _, no := range a.chars {
		bank := 9
		if no == 0x10 {
			bank = 0xd
		}
		fmt.Fprintf(&a.lua, "D.quote[%d] = {g=%d", no, glyphGroup+bank)
		for k := 0; k < quoteKinds; k++ {
			a.lua.WriteString(",{")
			for _, q := range a.Quote(no, k) {
				fmt.Fprintf(&a.lua, "{%d,%d,%d},", q.Col, q.Line, q.Tile)
				if !used[[2]int{bank, q.Tile}] {
					used[[2]int{bank, q.Tile}] = true
					a.sprites = append(a.sprites, SffSprite{Group: uint16(glyphGroup + bank), Number: uint16(q.Tile),
						Img: fix.strip(bank, []int{q.Tile}, []int{q.Tile + 1})})
				}
			}
			a.lua.WriteString("}")
		}
		a.lua.WriteString("}\n")
	}
	return nil
}

func (a *screenArt) addMenuAnims() error {
	ram, err := a.screenPalette(backdropLand)
	if err != nil {
		return err
	}
	list := append([]int(nil), menuAnimList...)
	for _, no := range a.chars {
		bust := a.u16(poseTableVA + 8*uint32(no) + 2)
		name := a.u16(nameTableVA + 2*uint32(nameFirst+no))
		face := 0x7e
		if faceIndex(a.exe, no) >= 0 {
			face = a.u16(selectPlaceVA + 8*uint32(no))
		}
		list = append(list, bust, name, face)
		fmt.Fprintf(&a.lua, "D.char[%d] = {bust=%d,name=%d,face=%d}\n", no, bust, name, face)
	}
	done := map[int]bool{}
	for _, no := range list {
		if done[no] {
			continue
		}
		done[no] = true
		an, err := a.g1.MenuAnim(no)
		if err != nil {
			return err
		}
		s, err := a.add(no, an, a.menu, ram)
		if err != nil {
			return err
		}
		fmt.Fprintf(&a.lua, "D.anim[%d] = %s\n", no, s)
	}
	a.lua.WriteString("D.board = {")
	for i := uint32(0); i < arcadeRandom; i++ {
		fmt.Fprintf(&a.lua, "{%d,%d},", a.u16(boardTableVA+4*i), a.u16(boardTableVA+4*i+2))
	}
	a.lua.WriteString("}\n")
	return nil
}

// addFighters adds what the fighters themselves do on these screens, in
// both of their colours.
func (a *screenArt) addFighters() error {
	for _, no := range a.chars {
		ch, err := LoadCharacter(a.game, no)
		if err != nil {
			return err
		}
		pose, err := a.g1.MenuAnim(a.u16(poseTableVA + 8*uint32(no)))
		if err != nil {
			return err
		}
		parts := []struct {
			name string
			an   Anim
			sprs []*SprFile
		}{
			{"pose", pose, a.menu},
			{"stand", ch.Ply.Anims[0], ch.Sprites},
			{"beaten", ch.Ply.Anims[0x84], ch.Sprites},
			{"win", ch.Ply.Anims[0xc4], ch.Sprites},
			{"over", ch.Ply.Anims[a.exe.Bytes(overTableVA+uint32(no), 1)[0]], ch.Sprites},
			{"lose", ch.Ply.Anims[a.u16(loserTableVA+2*uint32(no))], ch.Sprites},
		}
		for colour := 0; colour < 2; colour++ {
			ram, err := ch.PlayerPalette(colour)
			if err != nil {
				return err
			}
			fmt.Fprintf(&a.lua, "D.char[%d][%d] = {", no, colour)
			for i, p := range parts {
				s, err := a.add(fighterGroup+20*no+10*colour+i, p.an, p.sprs, ram)
				if err != nil {
					return fmt.Errorf("character %02X %s: %w", no, p.name, err)
				}
				fmt.Fprintf(&a.lua, "%s=%s,", p.name, s)
			}
			a.lua.WriteString("}\n")
		}
	}
	return nil
}

// addSounds collects the screens' sounds: 0,0 the count, 0,1 the choice,
// 1+n,i the calls of character n when chosen and 21+n,i the announcer
// saying the name (kinds 5 and 6 of the character's sound sets).
func (a *screenArt) addSounds() []Sample {
	var out []Sample
	put := func(bs SoundBanks, req, group, number int) bool {
		s, ok := bs.Sample(SoundCode(a.exe, req))
		if ok {
			s.Code = group<<8 | number
			out = append(out, s)
		}
		return ok
	}
	shared := LoadSoundBanks(a.game, a.exe, 0x17)
	put(shared, 0xba, 0, 0)
	put(shared, 0xb9, 0, 1)
	for _, no := range a.chars {
		for i, name := range []string{"calls", "called"} {
			k, bank := 5+i, 0x18+i
			var bs SoundBanks
			for _, b := range []int{no, bank} {
				if s, err := loadBank(a.game, a.exe, b); err == nil {
					bs = append(bs, s)
				}
			}
			t := uint32(a.u32(soundSetsVA+4*uint32(no))) + 4*uint32(k)
			set, first := a.u16(t), a.u16(t+2)
			choices := a.exe.Bytes(soundRandVA+8*uint32(set), 8)
			seen, n := map[byte]bool{}, 0
			for _, c := range choices {
				if !seen[c] && put(bs, int(c)+first, 1+20*i+no, n) {
					n++
				}
				seen[c] = true
			}
			fmt.Fprintf(&a.lua, "D.char[%d].%s = %d\n", no, name, n)
		}
	}
	return out
}
