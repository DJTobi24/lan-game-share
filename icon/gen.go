//go:build ignore

// Zeichnet das Programm-Icon. Neu erzeugen mit ./icon/build.sh
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

var pixels = []string{
	"oooooooooooooooo",
	"owwwwwwwwwwwwwwo",
	"owbbbbbbbbbbbbwo",
	"owbbbbbyybbbbbwo",
	"owbbbbbyybbbbbwo",
	"owbbbbbyybbbbbwo",
	"owbbyyyyyyyybbwo",
	"owbbbyyyyyybbbwo",
	"owbbbbyyyybbbbwo",
	"owbbbbbyybbbbbwo",
	"owbbbbbbbbbbbbwo",
	"owwwwwwwwwwwgwwo",
	"oooooooooooooooo",
	"....osssssso....",
	"..osssssssssso..",
	"..oooooooooooo..",
}

var colors = map[byte]color.NRGBA{
	'o': {0x0b, 0x10, 0x30, 255}, 'w': {0xf4, 0xef, 0xd9, 255}, 'b': {0x2c, 0x3f, 0x8f, 255},
	'y': {0xff, 0xd2, 0x3f, 255}, 'g': {0x2f, 0x8a, 0x43, 255}, 's': {0x8c, 0x98, 0xc9, 255},
}

func main() {
	for _, size := range []int{16, 32, 48, 64, 128, 256} {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := range size {
			for x := range size {
				if c, ok := colors[pixels[y*16/size][x*16/size]]; ok {
					img.SetNRGBA(x, y, c)
				}
			}
		}
		f, err := os.Create(fmt.Sprintf("icon/%d.png", size))
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, img); err != nil {
			panic(err)
		}
		f.Close()
	}
}
