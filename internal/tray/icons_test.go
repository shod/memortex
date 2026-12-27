package tray

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"image"
	"image/png"
	"testing"
)

// @created-by T012
// @spec FR-010

var allIconStates = []IconState{IconIdle, IconSyncing, IconWarning, IconPaused, IconNotAvailable}

// opaqueCenter counts pixels with non-zero alpha in the center 16x16 square.
func opaqueCenter(img image.Image) int {
	b := img.Bounds()
	cx, cy := b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2
	n := 0
	for y := cy - 8; y < cy+8; y++ {
		for x := cx - 8; x < cx+8; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				n++
			}
		}
	}
	return n
}

func TestIconBytesLinuxPNG(t *testing.T) {
	for _, st := range allIconStates {
		t.Run(string(st), func(t *testing.T) {
			data := iconBytes(st, "linux")
			if len(data) == 0 {
				t.Fatal("empty icon bytes")
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("not a valid PNG: %v", err)
			}
			if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
				t.Fatalf("size = %dx%d, want 32x32", b.Dx(), b.Dy())
			}
		})
	}
}

func TestIconBytesWindowsICO(t *testing.T) {
	for _, st := range allIconStates {
		t.Run(string(st), func(t *testing.T) {
			data := iconBytes(st, "windows")
			if len(data) < 22 {
				t.Fatalf("ICO too short: %d bytes", len(data))
			}
			if !bytes.Equal(data[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
				t.Fatalf("ICO header = % x, want 00 00 01 00", data[:4])
			}
			if count := binary.LittleEndian.Uint16(data[4:6]); count != 1 {
				t.Fatalf("ICO entry count = %d, want 1", count)
			}
			size := binary.LittleEndian.Uint32(data[14:18])
			offset := binary.LittleEndian.Uint32(data[18:22])
			if int(offset)+int(size) > len(data) || size == 0 {
				t.Fatalf("bad entry: offset %d size %d, total %d", offset, size, len(data))
			}
			img, err := png.Decode(bytes.NewReader(data[offset : offset+size]))
			if err != nil {
				t.Fatalf("embedded image is not a valid PNG: %v", err)
			}
			if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
				t.Fatalf("embedded size = %dx%d, want 32x32", b.Dx(), b.Dy())
			}
		})
	}
}

func TestIconBytesStatesDiffer(t *testing.T) {
	seen := map[[32]byte]IconState{}
	for _, st := range allIconStates {
		sum := sha256.Sum256(iconBytes(st, "linux"))
		if prev, ok := seen[sum]; ok {
			t.Fatalf("states %q and %q give the same bytes", prev, st)
		}
		seen[sum] = st
	}
}

func TestIconShapesDiffer(t *testing.T) {
	seen := map[int]IconState{}
	for _, st := range allIconStates {
		img, err := png.Decode(bytes.NewReader(iconBytes(st, "linux")))
		if err != nil {
			t.Fatalf("%s: not a valid PNG: %v", st, err)
		}
		n := opaqueCenter(img)
		if n == 0 {
			t.Fatalf("%s: center is empty", st)
		}
		if prev, ok := seen[n]; ok {
			t.Fatalf("states %q and %q have the same opaque center count %d", prev, st, n)
		}
		seen[n] = st
	}
}

// centerRGB returns the color of the pixel at (x, y).
func centerRGB(t *testing.T, st IconState, x, y int) [3]uint8 {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(iconBytes(st, "linux")))
	if err != nil {
		t.Fatalf("%s: not a valid PNG: %v", st, err)
	}
	r, g, b, _ := img.At(x, y).RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

// TestIconFillColors checks blue for work, yellow for pause, red for stop.
func TestIconFillColors(t *testing.T) {
	// Pixel (16, 6) is inside the circle, away from the border and any cut-out.
	tests := []struct {
		st   IconState
		want [3]uint8
	}{
		{IconIdle, [3]uint8{iconBlue.R, iconBlue.G, iconBlue.B}},
		{IconPaused, [3]uint8{iconYellow.R, iconYellow.G, iconYellow.B}},
		{IconNotAvailable, [3]uint8{iconRed.R, iconRed.G, iconRed.B}},
	}
	for _, tc := range tests {
		if got := centerRGB(t, tc.st, 16, 6); got != tc.want {
			t.Errorf("%s: fill = %v, want %v", tc.st, got, tc.want)
		}
	}
}
