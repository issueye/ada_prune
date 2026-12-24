// Command genicon renders the AdaPrune logo ("汇流成滴": pine-green
// streams converging into a leaf funnel, one terracotta drop below,
// on a warm-paper rounded square) from one geometry source into
// resources/logo.svg, the PNG sizes the app and docs embed, and
// resources/icon.ico. It can also emit a Windows .syso resource
// object embedding the icon so a plain `go build` produces an exe
// with the app icon (no external tools); the mygo CLI build reads
// resources/icon.png from mygo.json instead.
//
// Usage (from the repository root):
//
//	go run ./tools/genicon                 # regenerate logo assets
//	go run ./tools/genicon -syso amd64 -o cmd/prune-desktop/prune_windows_amd64.syso
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
)

type point struct{ x, y float64 }

// Geometry in a 512x512 viewBox, simplified from the chosen design
// so it stays legible at tray size: seven thick streams instead of
// the reference's fine branches. The warm-paper tile keeps the mark
// visible on dark surfaces (tray, Dock, dark sidebar) as well as
// light ones.
var (
	paper  = color.RGBA{0xfa, 0xf6, 0xef, 0xff} // warm paper
	border = color.RGBA{0xe3, 0xd9, 0xc8, 0xff}
	pine   = color.RGBA{0x1e, 0x7a, 0x5a, 0xff} // stream / leaf green
	drop   = color.RGBA{0xc0, 0x56, 0x2f, 0xff} // terracotta accent
)

const (
	bgRadius    = 112.0
	borderWidth = 5.0
	streamW     = 13.0 // stream stroke width
	leafW       = 15.0 // leaf outline stroke width
	veinW       = 10.0
)

// streams converge from the top edge into the leaf's mouth; each is a
// straight segment, the outer ones steeper, like branches gathered
// into one funnel.
var streams = [][2]point{
	{{72, 58}, {196, 268}},
	{{132, 58}, {216, 272}},
	{{194, 58}, {236, 276}},
	{{256, 58}, {256, 278}},
	{{318, 58}, {276, 276}},
	{{380, 58}, {296, 272}},
	{{440, 58}, {316, 268}},
	// short side branches, pruned twigs off the outer streams
	{{168, 168}, {128, 204}},
	{{344, 168}, {384, 204}},
}

// leaf outline as a polyline: left tip, down around the bottom tip,
// up to the right tip, back along the mouth.
var leaf = []point{
	{150, 262}, {176, 322}, {214, 366}, {256, 394},
	{298, 366}, {336, 322}, {362, 262},
	{306, 288}, {256, 296}, {206, 288}, {150, 262},
}

// veins inside the leaf, from the center rib outward.
var veins = [][2]point{
	{{256, 296}, {256, 388}},
	{{256, 330}, {196, 302}},
	{{256, 330}, {316, 302}},
}

// dropC is the terracotta drop: a circle with a pointed top.
const (
	dropCX, dropCY, dropR = 256.0, 442.0, 30.0
	dropTipY              = 400.0
)

func distSegment(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

func inRoundedRect(p point, x0, y0, x1, y1, r float64) bool {
	if p.x < x0 || p.x > x1 || p.y < y0 || p.y > y1 {
		return false
	}
	for _, c := range []point{{x0 + r, y0 + r}, {x1 - r, y0 + r}, {x1 - r, y1 - r}, {x0 + r, y1 - r}} {
		inX := (c.x == x0+r && p.x < x0+r) || (c.x == x1-r && p.x > x1-r)
		inY := (c.y == y0+r && p.y < y0+r) || (c.y == y1-r && p.y > y1-r)
		if inX && inY && math.Hypot(p.x-c.x, p.y-c.y) > r {
			return false
		}
	}
	return true
}

func inDrop(p point) bool {
	if math.Hypot(p.x-dropCX, p.y-dropCY) <= dropR {
		return true
	}
	// Pointed top: a triangle from the tip to the circle's shoulders.
	if p.y < dropTipY || p.y > dropCY {
		return false
	}
	half := dropR * (p.y - dropTipY) / (dropCY - dropTipY)
	return math.Abs(p.x-dropCX) <= half
}

func sample(p point) color.RGBA {
	if !inRoundedRect(p, 0, 0, 512, 512, bgRadius) {
		return color.RGBA{}
	}
	c := paper
	if !inRoundedRect(p, borderWidth, borderWidth, 512-borderWidth, 512-borderWidth, bgRadius-borderWidth) {
		c = border
	}
	for _, s := range streams {
		if distSegment(p, s[0], s[1]) <= streamW/2 {
			c = pine
		}
	}
	for i := 0; i+1 < len(leaf); i++ {
		if distSegment(p, leaf[i], leaf[i+1]) <= leafW/2 {
			c = pine
		}
	}
	for _, v := range veins {
		if distSegment(p, v[0], v[1]) <= veinW/2 {
			c = pine
		}
	}
	if inDrop(p) {
		c = drop
	}
	return c
}

// render rasterizes the logo at size px with 4x4 supersampling.
func render(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	scale := 512.0 / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := point{
						(float64(x) + (float64(sx)+0.5)/ss) * scale,
						(float64(y) + (float64(sy)+0.5)/ss) * scale,
					}
					c := sample(p)
					r += float64(c.R) * float64(c.A) / 255
					g += float64(c.G) * float64(c.A) / 255
					b += float64(c.B) * float64(c.A) / 255
					a += float64(c.A)
				}
			}
			n := float64(ss * ss)
			alpha := a / n
			if alpha == 0 {
				continue
			}
			img.SetRGBA(x, y, color.RGBA{
				uint8(r / n * 255 / alpha), uint8(g / n * 255 / alpha),
				uint8(b / n * 255 / alpha), uint8(alpha),
			})
		}
	}
	return img
}

func pngBytes(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, render(size))
	return buf.Bytes()
}

var iconSizes = []int{16, 24, 32, 48, 64, 128, 256}

// ico packs PNG payloads at iconSizes into an .ico file.
func ico() []byte {
	images := make([][]byte, len(iconSizes))
	for i, s := range iconSizes {
		images[i] = pngBytes(s)
	}
	var buf bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&buf, le, [3]uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for i, img := range images {
		dim := byte(iconSizes[i])
		if iconSizes[i] >= 256 {
			dim = 0
		}
		buf.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&buf, le, [2]uint16{1, 32})
		_ = binary.Write(&buf, le, uint32(len(img)))
		_ = binary.Write(&buf, le, uint32(offset))
		offset += len(img)
	}
	for _, img := range images {
		buf.Write(img)
	}
	return buf.Bytes()
}

// syso builds a COFF object with RT_ICON/RT_GROUP_ICON resources so
// the Go linker embeds the icon into the Windows executable.
func syso(arch string) ([]byte, error) {
	machineReloc := map[string][2]uint16{
		"amd64": {0x8664, 0x0003},
		"arm64": {0xaa64, 0x0002},
	}
	mr, ok := machineReloc[arch]
	if !ok {
		return nil, fmt.Errorf("unsupported arch %q", arch)
	}
	images := make([][]byte, len(iconSizes))
	for i, s := range iconSizes {
		images[i] = pngBytes(s)
	}
	var group bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&group, le, [3]uint16{0, 1, uint16(len(images))})
	for i, img := range images {
		dim := byte(iconSizes[i])
		if iconSizes[i] >= 256 {
			dim = 0
		}
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, le, [2]uint16{1, 32})
		_ = binary.Write(&group, le, uint32(len(img)))
		_ = binary.Write(&group, le, uint16(i+1))
	}
	res := map[uint16]map[uint16][]byte{3: {}, 14: {1: group.Bytes()}}
	for i, img := range images {
		res[3][uint16(i+1)] = img
	}
	types := []uint16{3, 14}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	count := 0
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := size
	dataAt := entriesAt + 16*count
	raw := make([]byte, dataAt)
	dir := func(at, n int) { le.PutUint16(raw[at+14:], uint16(n)) }
	var relocs []uint32
	var data bytes.Buffer
	dir(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt
	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := make([]int, 0, len(res[t]))
		for id := range res[t] {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		idDir := next
		dir(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			dir(next, 1)
			le.PutUint32(raw[next+16:], 0x0409) // en-US
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)
			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(res[t][uint16(id)])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][uint16(id)])
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}
	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections          uint16
		Time, Symbols, SymbolCount uint32
		OptionalHeaderSize, Chars  uint16
	}{mr[0], 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt),
		uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, mr[1])
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes(), nil
}

func svg() string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">
  <rect x="2.5" y="2.5" width="507" height="507" rx="110" fill="#faf6ef" stroke="#e3d9c8" stroke-width="5"/>
  <g stroke="#1e7a5a" stroke-width="13" stroke-linecap="round">
    <path d="M72 58 L196 268 M132 58 L216 272 M194 58 L236 276 M256 58 L256 278 M318 58 L276 276 M380 58 L296 272 M440 58 L316 268"/>
    <path d="M168 168 L128 204 M344 168 L384 204"/>
  </g>
  <path d="M150 262 L176 322 L214 366 L256 394 L298 366 L336 322 L362 262 L306 288 L256 296 L206 288 Z" fill="none" stroke="#1e7a5a" stroke-width="15" stroke-linejoin="round"/>
  <g stroke="#1e7a5a" stroke-width="10" stroke-linecap="round">
    <path d="M256 296 L256 388 M256 330 L196 302 M256 330 L316 302"/>
  </g>
  <path d="M256 400 C256 400 226 430 226 442 A30 30 0 0 0 286 442 C286 430 256 400 256 400 Z" fill="#c0562f"/>
</svg>
`
}

func main() {
	sysoArch := flag.String("syso", "", "emit a Windows .syso for this arch (amd64/arm64)")
	out := flag.String("o", "", "output path for -syso")
	flag.Parse()
	if *sysoArch != "" {
		data, err := syso(*sysoArch)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *out == "" {
			fmt.Fprintln(os.Stderr, "-o is required with -syso")
			os.Exit(1)
		}
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// Every logo surface from the one geometry: the mygo CLI icon
	// (mygo.json), the tray pair the UI embeds, the sidebar brand
	// bitmap, the README mark and the Windows .ico.
	files := map[string][]byte{
		"resources/logo.svg":        []byte(svg()),
		"resources/icon.png":        pngBytes(512),
		"resources/icon-256.png":    pngBytes(256),
		"resources/icon-small.png":  pngBytes(128),
		"resources/icon.ico":        ico(),
		"docs/screenshots/logo.png": pngBytes(256),
		"ui/logo.png":               pngBytes(128),
		"ui/tray.png":               pngBytes(32),
		"ui/tray@2x.png":            pngBytes(64),
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(name, files[name], 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("wrote", name, len(files[name]))
	}
}
