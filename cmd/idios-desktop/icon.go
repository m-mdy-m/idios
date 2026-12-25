package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
)

// idiosDesktopIcon is the shared IDIOS mark used by the desktop window and tray.
//
//go:embed idios-icon.png
var idiosDesktopIcon []byte

// idiosTrayTemplateIcon preserves the brand mark's alpha silhouette while
// removing its colors, as required by the macOS template-image contract.
var idiosTrayTemplateIcon = makeIDIOSTrayTemplate(idiosDesktopIcon)

func makeIDIOSTrayTemplate(source []byte) []byte {
	decoded, err := png.Decode(bytes.NewReader(source))
	if err != nil {
		return nil
	}

	bounds := decoded.Bounds()
	mask := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, alpha := decoded.At(x, y).RGBA()
			mask.SetNRGBA(x, y, color.NRGBA{A: uint8(alpha >> 8)})
		}
	}

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, mask); err != nil {
		return nil
	}
	return encoded.Bytes()
}
