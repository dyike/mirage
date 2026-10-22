package rdp

import (
	_ "embed"
	"testing"
)

//go:embed testdata/rfx-pixels.bin
var normativeRFXPixels []byte

func TestRFXNormativeInverseTransform(t *testing.T) {
	var coeff [3][4096]int32
	var scratch [4096]int32
	for c, data := range rfxTestComponents() {
		if err := decodeRLGR(coeff[c][:], data, 4); err != nil {
			t.Fatal(err)
		}
		if err := rfxDequant(coeff[c][:], normativeRFX[22:27]); err != nil {
			t.Fatal(err)
		}
		rfxInverseDWT(coeff[c][:], scratch[:])
	}
	var pixel [4]byte
	for i := range 4096 {
		rfxColor(pixel[:], coeff[0][i], coeff[1][i], coeff[2][i])
		for c := range 3 {
			delta := int(pixel[c]) - int(normativeRFXPixels[i*4+c])
			if delta < -1 || delta > 1 {
				t.Fatalf("pixel %d channel %d: %v != %v (Y/Cb/Cr %d/%d/%d)", i, c, pixel, normativeRFXPixels[i*4:i*4+4], coeff[0][i], coeff[1][i], coeff[2][i])
			}
		}
	}
}
