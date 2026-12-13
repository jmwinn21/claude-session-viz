// Command genicons draws csviz's app icons (internal/web/assets): a rounded dark square with a
// strip of activity-heatmap cells in the csviz blues. `make icons` regenerates them.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

var (
	bg     = color.RGBA{0x1c, 0x20, 0x27, 0xff}
	shades = []color.RGBA{
		{0x2a, 0x30, 0x39, 0xff}, // l0: empty cell
		{0xb6, 0xd5, 0xf8, 0xff}, // l1
		{0x6a, 0xab, 0xf1, 0xff}, // l2
		{0x25, 0x7d, 0xe0, 0xff}, // l3
		{0x9d, 0xc8, 0xf7, 0xff}, // l4 (dark theme's brightest)
	}
	// a made-up activity week, dark-cell pattern like the Sessions heatmap
	week = []int{0, 1, 4, 2, 0, 3, 1, 0, 2, 4, 3, 1, 0, 2, 4, 3, 1, 0, 1, 3, 2}
)

// rounded fills the pixels of a rounded rectangle centered in the img canvas.
func rounded(img *image.RGBA, x0, y0, size, radius int, c color.RGBA) {
	for y := y0; y < y0+size; y++ {
		for x := x0; x < x0+size; x++ {
			dx, dy := 0, 0
			if x < x0+radius {
				dx = x0 + radius - x
			} else if x >= x0+size-radius {
				dx = x - (x0 + size - radius - 1)
			}
			if y < y0+radius {
				dy = y0 + radius - y
			} else if y >= y0+size-radius {
				dy = y - (y0 + size - radius - 1)
			}
			if dx*dx+dy*dy <= radius*radius || dx == 0 || dy == 0 {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

const (
	roundedCorners = iota // transparent corners (Android)
	fullBleed             // maskable: launchers crop to their own shape
	solidSquare           // apple-touch-icon: iOS rounds it, transparency shows black
)

func icon(size, mode int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	if mode == roundedCorners {
		mask := image.NewRGBA(image.Rect(0, 0, size, size))
		rounded(mask, 0, 0, size, size*22/100, color.RGBA{0, 0, 0, 0xff})
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if mask.RGBAAt(x, y).A == 0 {
					img.SetRGBA(x, y, color.RGBA{})
				}
			}
		}
	}
	pad := size * 18 / 100 // breathing room around the heatmap block
	if mode == fullBleed {
		pad = size * 26 / 100 // maskable icons get cropped to a circle by launchers
	}
	// 7 cells wide, 3 tall, gaps of a fifth of a cell
	n, rows := 7, 3
	cell := (size - 2*pad) / n
	gap := cell / 5
	cell -= gap
	x0 := pad + (size-2*pad-(n*(cell+gap)-gap))/2
	y0 := (size - (rows*(cell+gap) - gap)) / 2
	for i, lvl := range week {
		rounded(img, x0+(i%7)*(cell+gap), y0+(i/7)*(cell+gap), cell, max(2, cell/6), shades[lvl])
	}
	return img
}

func main() {
	out := "."
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	for name, args := range map[string][2]int{"icon-192.png": {192, roundedCorners}, "icon-512.png": {512, roundedCorners}, "icon-512-maskable.png": {512, fullBleed}, "icon-180.png": {180, solidSquare}} {
		img := icon(args[0], args[1])
		f, err := os.Create(filepath.Join(out, name))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := png.Encode(f, img); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		f.Close()
		fmt.Println(filepath.Join(out, name))
	}
}
