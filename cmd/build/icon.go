package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
)

func verifyIconSRGB(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) < 8 || !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return fmt.Errorf("invalid icon PNG header: %s", path)
	}
	for offset := 8; offset+12 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[offset:]))
		if length > len(data)-offset-12 {
			return fmt.Errorf("invalid icon PNG chunk: %s", path)
		}
		if string(data[offset+4:offset+8]) == "sRGB" {
			if length == 1 && data[offset+8] <= 3 {
				return nil
			}
			return fmt.Errorf("invalid sRGB icon tag: %s", path)
		}
		offset += length + 12
	}
	return fmt.Errorf("native Dock icon must carry an explicit sRGB tag: %s", path)
}

func readIconPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bitmap, format, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	if format != "png" {
		return nil, fmt.Errorf("icon is not PNG: %s", path)
	}
	return bitmap, nil
}

// Validate the full precomposed tile including its optical center and outer padding.
func verifyIconComposition(source, master image.Image) error {
	if source.Bounds() != image.Rect(0, 0, 824, 824) || master.Bounds() != image.Rect(0, 0, 1024, 1024) {
		return fmt.Errorf("expected 824px artwork in a 1024px Dock master")
	}
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			expected := color.RGBAModel.Convert(source.At(x-100, y-100)).(color.RGBA)
			got := color.RGBAModel.Convert(master.At(x, y)).(color.RGBA)
			if math.Abs(float64(got.A)-float64(expected.A)) > 1 || math.Abs(float64(got.R)-float64(expected.R)) > 3 || math.Abs(float64(got.G)-float64(expected.G)) > 3 || math.Abs(float64(got.B)-float64(expected.B)) > 3 {
				return fmt.Errorf("Dock tile or padding changed at %d,%d: got %v want %v", x, y, got, expected)
			}
		}
	}
	return nil
}

func verifyIconSet(sourcePath, folder string) error {
	for _, size := range []int{16, 32, 128, 256, 512} {
		for _, scale := range []int{1, 2} {
			suffix := ""
			if scale == 2 {
				suffix = "@2x"
			}
			name := fmt.Sprintf("icon_%dx%d%s.png", size, size, suffix)
			if err := verifyIconSRGB(filepath.Join(folder, name)); err != nil {
				return err
			}
			bitmap, err := readIconPNG(filepath.Join(folder, name))
			if err != nil {
				return err
			}
			if bitmap.Bounds().Dx() != size*scale || bitmap.Bounds().Dy() != size*scale {
				return fmt.Errorf("wrong icon representation size: %s", name)
			}
		}
	}
	source, err := readIconPNG(sourcePath)
	if err != nil {
		return err
	}
	master, err := readIconPNG(filepath.Join(folder, "icon_512x512@2x.png"))
	if err != nil {
		return err
	}
	return verifyIconComposition(source, master)
}
