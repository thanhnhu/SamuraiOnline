package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
)

// Preview strips exist to check the reverse engineering by eye: pivots are
// right when the pieces line up into one body and the body stands still on
// the axis cross; a box reading is right when the boxes sit on that body.

var (
	colAxis   = color.RGBA{255, 255, 0, 255}
	colBody   = color.RGBA{0, 160, 255, 255}
	colAttack = color.RGBA{255, 40, 40, 255}
)

const previewCell = 256

func WritePreview(path string, rows [][]*Composite, boxes [][][]Box, zoom int) error {
	cols := 1
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	const cell = previewCell * 3 / 4
	img := image.NewRGBA(image.Rect(0, 0, cell*cols, previewCell*len(rows)))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{40, 40, 48, 255}}, image.Point{}, draw.Src)
	for ri, frames := range rows {
		for i, c := range frames {
			ox, oy := i*cell+cell/2, ri*previewCell+previewCell*3/4
			r := image.Rect(ox-c.AxisX, oy-c.AxisY, ox-c.AxisX+c.Img.Bounds().Dx(), oy-c.AxisY+c.Img.Bounds().Dy())
			draw.Draw(img, r, c.Img, image.Point{}, draw.Over)
			for _, b := range boxes[ri][i] {
				col := colBody
				if b.Attack {
					col = colAttack
				}
				x1, y1, x2, y2 := b.Rect()
				rect(img, ox+x1, oy+y1, ox+x2, oy+y2, col)
			}
			for d := -6; d <= 6; d++ {
				img.Set(ox+d, oy, colAxis)
				img.Set(ox, oy+d, colAxis)
			}
		}
	}
	if zoom > 1 {
		img = scaleNearest(img, zoom)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func scaleNearest(src *image.RGBA, k int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	for y := 0; y < b.Dy()*k; y++ {
		for x := 0; x < b.Dx()*k; x++ {
			dst.SetRGBA(x, y, src.RGBAAt(x/k, y/k))
		}
	}
	return dst
}

func rect(img *image.RGBA, x1, y1, x2, y2 int, c color.RGBA) {
	for x := x1; x <= x2; x++ {
		img.Set(x, y1, c)
		img.Set(x, y2, c)
	}
	for y := y1; y <= y2; y++ {
		img.Set(x1, y, c)
		img.Set(x2, y, c)
	}
}
