package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// iconSize is the width and height of every tray icon in pixels (R14).
const iconSize = 32

// iconKey identifies one cached icon: the state and the encoding.
type iconKey struct {
	state   IconState
	windows bool
}

var (
	iconCacheMu sync.Mutex
	iconCache   = map[iconKey][]byte{}
)

// iconBytes returns the tray icon image for a state: PNG bytes on most
// systems and ICO bytes (one PNG entry) when goos is "windows" (R14).
// The bytes are drawn once per state and encoding, then cached. The
// returned slice is shared, so callers must not change it.
//
// @created-by T012
// @modified-by T016
// @spec FR-010
func iconBytes(state IconState, goos string) []byte {
	key := iconKey{state: state, windows: goos == "windows"}

	iconCacheMu.Lock()
	defer iconCacheMu.Unlock()
	if data, ok := iconCache[key]; ok {
		return data
	}
	data := encodePNG(drawIcon(state))
	if key.windows {
		data = wrapICO(data)
	}
	iconCache[key] = data
	return data
}

// iconBorder is the dark border on all edges of every shape, also around the
// cut-outs. It keeps the shape visible on a light taskbar. The fill color
// shows the state: blue works, yellow is paused or needs attention, red is
// stopped. The shape still differs per state, so the icon does not depend on
// color alone (R14).
var (
	iconBorder = color.NRGBA{R: 0x1e, G: 0x1e, B: 0x1e, A: 0xff}
	iconBlue   = color.NRGBA{R: 0x3b, G: 0x8e, B: 0xff, A: 0xff}
	iconYellow = color.NRGBA{R: 0xf5, G: 0xc2, B: 0x1b, A: 0xff}
	iconRed    = color.NRGBA{R: 0xe5, G: 0x39, B: 0x35, A: 0xff}
)

// iconFillFor returns the fill color of a state.
func iconFillFor(state IconState) color.NRGBA {
	switch state {
	case IconPaused, IconWarning:
		return iconYellow
	case IconNotAvailable:
		return iconRed
	}
	return iconBlue
}

// drawIcon draws the shape of one state on a transparent 32x32 canvas.
//
// @created-by T016
// @spec FR-010
func drawIcon(state IconState) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	const c = float64(iconSize) / 2

	// inside reports whether the pixel center (px, py) is in the shape.
	var inside func(px, py float64) bool
	// mark reports whether a pixel of the shape is drawn in the border
	// color, as a sign on the fill (the "!" of the warning).
	mark := func(_, _ float64) bool { return false }
	switch state {
	case IconIdle:
		// Filled circle.
		inside = func(px, py float64) bool {
			return math.Hypot(px-c, py-c) <= 12
		}
	case IconSyncing:
		// Ring with a gap at the upper right and an arrow head at the
		// end of the gap that points clockwise.
		inside = func(px, py float64) bool {
			if inTriangle(px, py, 17, 0.5, 17, 11.5, 25, 6) {
				return true
			}
			d := math.Hypot(px-c, py-c)
			if d < 8 || d > 13 {
				return false
			}
			a := math.Atan2(py-c, px-c) * 180 / math.Pi
			return a < -80 || a > -15
		}
	case IconWarning:
		// Filled triangle with a dark "!" on it.
		inside = func(px, py float64) bool {
			return inTriangle(px, py, c, 3, 30, 28, 2, 28)
		}
		mark = func(px, py float64) bool {
			bar := px >= c-1.5 && px <= c+1.5 && py >= 11 && py <= 20
			dot := px >= c-1.5 && px <= c+1.5 && py >= 22 && py <= 25
			return bar || dot
		}
	case IconPaused:
		// Filled circle with a transparent pause sign (two bars) cut out.
		inside = func(px, py float64) bool {
			if math.Hypot(px-c, py-c) > 12 {
				return false
			}
			bar := py >= 9 && py <= 23 && ((px >= 10.5 && px <= 14.5) || (px >= 17.5 && px <= 21.5))
			return !bar
		}
	case IconNotAvailable:
		// Filled circle with a transparent cross cut out.
		inside = func(px, py float64) bool {
			if math.Hypot(px-c, py-c) > 12 {
				return false
			}
			dx, dy := px-c, py-c
			onDiag := math.Abs(math.Abs(dx)-math.Abs(dy)) <= 1.4 && math.Abs(dx) <= 7
			return !onDiag
		}
	default:
		inside = func(px, py float64) bool {
			return math.Hypot(px-c, py-c) <= 6
		}
	}

	fill := iconFillFor(state)
	solid := func(x, y int) bool {
		if x < 0 || y < 0 || x >= iconSize || y >= iconSize {
			return false
		}
		return inside(float64(x)+0.5, float64(y)+0.5)
	}
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			if !solid(x, y) {
				continue
			}
			img.SetNRGBA(x, y, fill)
			if onEdge(solid, x, y) || mark(float64(x)+0.5, float64(y)+0.5) {
				img.SetNRGBA(x, y, iconBorder)
			}
		}
	}
	return img
}

// onEdge reports whether the solid pixel (x, y) has a non-solid pixel
// among its eight neighbors, so it belongs to the border.
func onEdge(solid func(x, y int) bool, x, y int) bool {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if !solid(x+dx, y+dy) {
				return true
			}
		}
	}
	return false
}

// inTriangle reports whether point (px, py) is inside the triangle with
// the corners (ax, ay), (bx, by) and (cx, cy).
//
// @created-by T016
func inTriangle(px, py, ax, ay, bx, by, cx, cy float64) bool {
	side := func(x1, y1, x2, y2 float64) float64 {
		return (px-x2)*(y1-y2) - (x1-x2)*(py-y2)
	}
	d1 := side(ax, ay, bx, by)
	d2 := side(bx, by, cx, cy)
	d3 := side(cx, cy, ax, ay)
	hasNeg := d1 < 0 || d2 < 0 || d3 < 0
	hasPos := d1 > 0 || d2 > 0 || d3 > 0
	return !hasNeg || !hasPos
}

// encodePNG encodes an image as PNG. Encoding an in-memory NRGBA image
// into a buffer cannot fail in practice, so an error gives nil bytes.
//
// @created-by T016
func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

// wrapICO puts PNG bytes into an ICO file with one image entry. ICO has
// supported PNG entries since Windows Vista (R14).
//
// @created-by T016
func wrapICO(pngData []byte) []byte {
	// A 32x32 PNG is far below the 32-bit ICO size limit; the guard keeps
	// the uint32 conversion below safe.
	if len(pngData) == 0 || uint64(len(pngData)) > math.MaxUint32-22 {
		return nil
	}
	const headerLen, entryLen = 6, 16
	var buf bytes.Buffer
	// ICONDIR: reserved, type 1 (icon), image count 1.
	_ = binary.Write(&buf, binary.LittleEndian, [3]uint16{0, 1, 1})
	// ICONDIRENTRY: width, height, colors, reserved, planes, bit count,
	// data size, data offset.
	buf.Write([]byte{iconSize, iconSize, 0, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	// Little-endian data size, written byte by byte (masked, so no overflow).
	n := len(pngData)
	buf.Write([]byte{byte(n & 0xff), byte(n >> 8 & 0xff), byte(n >> 16 & 0xff), byte(n >> 24 & 0xff)})
	// Little-endian data offset: right after the header and the one entry.
	buf.Write([]byte{headerLen + entryLen, 0, 0, 0})
	buf.Write(pngData)
	return buf.Bytes()
}
