package main

// iconlook.go — the pictures bx icon writes to look at (D369,
// docs/tile-icons.md "Checking it"): the icon as xbind serves it at 16, 32
// and 512 px, and look-16.png — the 16 px picture enlarged with hard
// pixels beside the nearest icons of other tiles, on the day and the night
// theme. A passing check is the floor; whether a person tells the icon
// from its neighbours at 16 px is seen, not computed.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	lookScale = 8   // a 16 px picture, enlarged: 128 px
	lookGap   = 16  // between pictures and around them
	lookNear  = 5   // neighbours shown
	lookCell  = 128 // 16 × lookScale
)

// the grounds the sheet shows: the panels of the day and night themes
var lookGrounds = []color.NRGBA{{0xFF, 0xFF, 0xFF, 0xFF}, {0x1F, 0x20, 0x28, 0xFF}}

// writeIconLook writes the pictures into dir ("" : a directory of this
// user's own under the temporary directory, one per tile) and answers the
// directory and the files' names.
func writeIconLook(dir string, c iconCheckAnswer) (string, []string, error) {
	if dir == "" {
		var err error
		if dir, err = lookDir(c.Tile); err != nil {
			return "", nil, err
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, fmt.Errorf("bx icon: --look %s: %v", dir, err)
	}
	var files []string
	for _, n := range []int{16, 32, 512} {
		b, err := iconPNG(c.Tile, c.Tag, n, "")
		if err != nil {
			return "", nil, err
		}
		name := "icon-" + strconv.Itoa(n) + ".png"
		if err := writeNew(filepath.Join(dir, name), b); err != nil {
			return "", nil, err
		}
		files = append(files, name)
	}
	pics := []image.Image{}
	for i, t := range append([]struct{ tile, tag string }{{c.Tile, c.Tag}}, nearTiles(c)...) {
		b, err := iconPNG(t.tile, t.tag, 16, "")
		if err != nil {
			if i == 0 {
				return "", nil, err
			}
			continue // a neighbour gone since the check: left out
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 16 {
			return "", nil, fmt.Errorf("bx icon: %s's 16 px picture is unreadable", t.tile)
		}
		pics = append(pics, img)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, lookSheet(pics)); err != nil {
		return "", nil, err
	}
	if err := writeNew(filepath.Join(dir, "look-16.png"), out.Bytes()); err != nil {
		return "", nil, err
	}
	return dir, append([]string{"look-16.png"}, files...), nil
}

func nearTiles(c iconCheckAnswer) []struct{ tile, tag string } {
	var out []struct{ tile, tag string }
	for _, n := range c.Neighbours {
		if len(out) == lookNear {
			break
		}
		out = append(out, struct{ tile, tag string }{n.Tile, n.Tag})
	}
	return out
}

// lookSheet lays the 16 px pictures out enlarged with hard pixels, one row
// per ground.
func lookSheet(pics []image.Image) *image.NRGBA {
	w := lookGap + len(pics)*(lookCell+lookGap)
	h := lookGap + len(lookGrounds)*(lookCell+lookGap)
	sheet := image.NewNRGBA(image.Rect(0, 0, w, h))
	for j, g := range lookGrounds {
		band := image.Rect(0, j*(lookCell+lookGap)+lookGap/2, w, (j+1)*(lookCell+lookGap)+lookGap/2)
		if j == 0 {
			band.Min.Y = 0
		}
		if j == len(lookGrounds)-1 {
			band.Max.Y = h
		}
		draw.Draw(sheet, band, &image.Uniform{g}, image.Point{}, draw.Src)
		for i, p := range pics {
			x0, y0 := lookGap+i*(lookCell+lookGap), lookGap+j*(lookCell+lookGap)
			for y := range lookCell {
				for x := range lookCell {
					sheet.Set(x0+x, y0+y, p.At(x/lookScale, y/lookScale))
				}
			}
		}
	}
	return sheet
}

// lookDir is this user's directory for a tile's pictures: made 0700 under
// the temporary directory, and used only when it is a real directory of
// this user's (not a link, not someone else's).
func lookDir(tile string) (string, error) {
	slug := strings.NewReplacer("/", "-", "+", "-", ":", "-").Replace(tile)
	dir := filepath.Join(os.TempDir(), "bx-icon-"+strconv.Itoa(os.Getuid())+"-"+slug)
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", fmt.Errorf("bx icon: %v", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("bx icon: %v", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o022 != 0 {
		return "", fmt.Errorf("bx icon: %s isn't a directory of yours: give the pictures another place with --look <dir>", dir)
	}
	return dir, nil
}
