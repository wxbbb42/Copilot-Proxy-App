package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"time"
)

// Serialize expensive codec work across simultaneous requests. Never queue
// a long chat behind another image-heavy request.
var codecSlot = make(chan struct{}, 1)

type imageWork struct {
	ctx      context.Context
	deadline time.Time
	pixels   int
}

func (w *imageWork) encode(src string, stage int) string {
	if len(src) < 96<<10 || w.ctx.Err() != nil || time.Now().After(w.deadline) {
		return ""
	}
	if payload, _ := inlinePayload(src); payload == "" {
		return ""
	}
	select {
	case codecSlot <- struct{}{}:
		defer func() { <-codecSlot }()
	default:
		return ""
	}
	data, kind, cfg := imageBytes(src)
	if data == nil || cfg.Width*cfg.Height > w.pixels {
		return ""
	}
	// Avoid stripping orientation and animation metadata.
	if kind == "jpeg" && bytes.Contains(data, []byte("Exif\x00\x00")) || kind == "png" && !staticPNG(data) {
		return ""
	}
	w.pixels -= cfg.Width * cfg.Height
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	transparent := false
	if opaque, ok := im.(interface{ Opaque() bool }); ok {
		transparent = !opaque.Opaque()
	}
	if stage > 0 {
		edge := []int{0, 1600, 960}[stage]
		if max(cfg.Width, cfg.Height) <= edge {
			return ""
		}
		im = fitImage(im, edge)
	} else if transparent {
		return ""
	}
	var buf bytes.Buffer
	if transparent {
		kind = "png"
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		err = encoder.Encode(&buf, im)
	} else {
		kind = "jpeg"
		err = jpeg.Encode(&buf, im, &jpeg.Options{Quality: []int{88, 84, 78}[stage]})
	}
	if err != nil || buf.Len() >= len(data)*95/100 {
		return ""
	}
	return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

const maxOriginal = 24 << 20

func inlinePayload(src string) (string, string) {
	header, payload, ok := strings.Cut(src, ",")
	if !ok || len(payload) > base64.StdEncoding.EncodedLen(maxOriginal) {
		return "", ""
	}
	switch header {
	case "data:image/png;base64":
		return payload, "png"
	case "data:image/jpeg;base64", "data:image/jpg;base64":
		return payload, "jpeg"
	}
	return "", ""
}
func imageBytes(src string) ([]byte, string, image.Config) {
	payload, format := inlinePayload(src)
	if payload == "" {
		return nil, "", image.Config{}
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) > maxOriginal {
		return nil, "", image.Config{}
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != format || config.Width <= 0 || config.Height <= 0 || config.Width > 16384 || config.Height > 16384 || config.Width*config.Height > 16_000_000 {
		return nil, "", image.Config{}
	}
	return data, kind, config
}

// Average source pixels in premultiplied alpha, preserving the aspect ratio.
func fitImage(src image.Image, edge int) image.Image {
	b := src.Bounds()
	longest := max(b.Dx(), b.Dy())
	width, height := max(1, b.Dx()*edge/longest), max(1, b.Dy()*edge/longest)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var r, g, blue, a, n uint64
			for j := y * b.Dy() / height; j < (y+1)*b.Dy()/height; j++ {
				for i := x * b.Dx() / width; i < (x+1)*b.Dx()/width; i++ {
					red, green, bv, alpha := src.At(b.Min.X+i, b.Min.Y+j).RGBA()
					r += uint64(red)
					g += uint64(green)
					blue += uint64(bv)
					a += uint64(alpha)
					n++
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n / 257), uint8(g / n / 257), uint8(blue / n / 257), uint8(a / n / 257)})
		}
	}
	return out
}

// Apple screenshots often contain EXIF with only pixel dimensions. Inspect
// chunk boundaries rather than searching inside compressed image data.
func staticPNG(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	for b := data[8:]; len(b) >= 12; {
		n := int(binary.BigEndian.Uint32(b))
		if n > len(b)-12 {
			return false
		}
		switch string(b[4:8]) {
		case "acTL":
			return false
		case "eXIf":
			if !normalOrientation(b[8 : 8+n]) {
				return false
			}
		case "IEND":
			return true
		}
		b = b[n+12:]
	}
	return false
}

func normalOrientation(tiff []byte) bool {
	if len(tiff) < 8 {
		return false
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "MM":
		order = binary.BigEndian
	case "II":
		order = binary.LittleEndian
	default:
		return false
	}
	if order.Uint16(tiff[2:]) != 42 {
		return false
	}
	start := int(order.Uint32(tiff[4:]))
	if start < 8 || start > len(tiff)-2 {
		return false
	}
	count := int(order.Uint16(tiff[start:]))
	fields := tiff[start+2:]
	if count > len(fields)/12 {
		return false
	}
	for i := 0; i < count; i++ {
		f := fields[i*12:]
		if order.Uint16(f) == 0x0112 {
			return order.Uint16(f[2:]) == 3 && order.Uint32(f[4:]) == 1 && order.Uint16(f[8:]) == 1
		}
	}
	return true
}
