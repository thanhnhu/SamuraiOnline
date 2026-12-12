package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strconv"
)

// Contact sheets show the first frame of every animation with its number,
// which is how animation numbers get matched to moves: the scripts carry no
// names, and the state machine that picks them is translated 68000 code.

const sheetCell = 128

func WriteSheet(path string, ch *Character, ram []color.RGBA, cols, from, to int) error {
	anims := ch.Ply.Anims[max(0, from):min(len(ch.Ply.Anims), to)]
	n := len(anims)
	rows := (n + cols - 1) / cols
	img := image.NewRGBA(image.Rect(0, 0, cols*sheetCell, rows*sheetCell))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{40, 40, 48, 255}}, image.Point{}, draw.Src)
	for i, a := range anims {
		cx, cy := (i%cols)*sheetCell, (i/cols)*sheetCell
		rect(img, cx, cy, cx+sheetCell-1, cy+sheetCell-1, color.RGBA{70, 70, 80, 255})
		if len(a.Frames) > 0 {
			// Pick the first frame that actually shows something; setup
			// frames often repeat the previous pose.
			f := a.Frames[0]
			var boxes []Box
			for _, fr := range a.Frames {
				for _, b := range fr.Boxes {
					if b.Attack {
						f = fr
						boxes = fr.Boxes
						break
					}
				}
				if boxes != nil {
					break
				}
			}
			if c, err := Compose(f, ch.Tables, ch.Game1, ch.Sprites, ram); err == nil {
				// Half size keeps a whole character inside one cell.
				ox, oy := cx+sheetCell/2, cy+sheetCell-12
				b := c.Img.Bounds()
				for y := 0; y < b.Dy(); y += 2 {
					for x := 0; x < b.Dx(); x += 2 {
						p := c.Img.RGBAAt(x, y)
						if p.A == 0 {
							continue
						}
						px, py := ox+(x-c.AxisX)/2, oy+(y-c.AxisY)/2
						if px > cx && px < cx+sheetCell-1 && py > cy+10 && py < cy+sheetCell-1 {
							img.SetRGBA(px, py, p)
						}
					}
				}
				for _, b := range boxes {
					if !b.Attack {
						continue
					}
					x1, y1, x2, y2 := b.Rect()
					rect(img, max(cx+1, ox+x1/2), max(cy+1, oy+y1/2), min(cx+sheetCell-2, ox+x2/2), min(cy+sheetCell-2, oy+y2/2), colAttack)
				}
			}
		}
		drawText(img, cx+3, cy+3, strconv.Itoa(a.No)+" "+strconv.Itoa(len(a.Frames)), color.RGBA{255, 255, 0, 255})
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// A 3x5 digit font, enough to label cells.
var digits = map[rune][5]string{
	'0': {"###", "#.#", "#.#", "#.#", "###"},
	'1': {".#.", "##.", ".#.", ".#.", "###"},
	'2': {"###", "..#", "###", "#..", "###"},
	'3': {"###", "..#", "###", "..#", "###"},
	'4': {"#.#", "#.#", "###", "..#", "..#"},
	'5': {"###", "#..", "###", "..#", "###"},
	'6': {"###", "#..", "###", "#.#", "###"},
	'7': {"###", "..#", "..#", "..#", "..#"},
	'8': {"###", "#.#", "###", "#.#", "###"},
	'9': {"###", "#.#", "###", "..#", "###"},
	' ': {"...", "...", "...", "...", "..."},
}

func drawText(img *image.RGBA, x, y int, s string, c color.RGBA) {
	for _, r := range s {
		g, ok := digits[r]
		if !ok {
			continue
		}
		for gy := 0; gy < 5; gy++ {
			for gx := 0; gx < 3; gx++ {
				if g[gy][gx] == '#' {
					img.SetRGBA(x+gx, y+gy, c)
				}
			}
		}
		x += 4
	}
}
