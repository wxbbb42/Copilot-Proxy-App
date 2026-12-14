// Package winicon provides the Windows shell artwork used by both the PE
// resources and the live taskbar/tray. It has no effect on macOS Dock artwork.
package winicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/wxbbb42/Copilot-Proxy-App/assets"
)

// The Dock, dashboard and Windows shell share the same vector-derived master.
var master = sync.OnceValue(func() image.Image {
	im, err := png.Decode(bytes.NewReader(assets.Artwork))
	if err != nil {
		panic(err)
	}
	return im
})

func Render(size int) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	source := master()
	// Average premultiplied samples so the curved corners remain transparent.
	samples := max(4, 512/size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := (2*(x*samples+sx) + 1) * source.Bounds().Dx() / (2 * size * samples)
					py := (2*(y*samples+sy) + 1) * source.Bounds().Dy() / (2 * size * samples)
					rr, gg, bb, aa := source.At(px, py).RGBA()
					r += uint64(rr)
					g += uint64(gg)
					b += uint64(bb)
					a += uint64(aa)
				}
			}
			if a != 0 {
				channel := func(v uint64) uint8 { return uint8((v*255 + a/2) / a) }
				im.SetNRGBA(x, y, color.NRGBA{channel(r), channel(g), channel(b), uint8(math.Round(float64(a) / float64(257*samples*samples)))})
			}
		}
	}
	return im
}

func PNG(size int) ([]byte, error) {
	var out bytes.Buffer
	err := png.Encode(&out, Render(size))
	return out.Bytes(), err
}

func ICO() ([]byte, error) {
	sizes := []int{16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256}
	out := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], uint16(len(sizes)))
	for i, size := range sizes {
		data, err := PNG(size)
		if err != nil {
			return nil, err
		}
		entry := out[6+i*16 : 6+(i+1)*16]
		entry[0], entry[1] = byte(size), byte(size)
		binary.LittleEndian.PutUint16(entry[4:], 1)
		binary.LittleEndian.PutUint16(entry[6:], 32)
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(out)))
		out = append(out, data...)
	}
	return out, nil
}
