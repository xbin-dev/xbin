package picture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
)

// What Small takes: a tile's picture for a notification (D438). Far under
// what Copy takes, for it is made while a tile waits, and a face needs no
// more.
const (
	SmallBytes = 256 << 10
	SmallSide  = 2048
	smallRatio = 16 // the longer side to the shorter, at most
)

// Small is picture src fitted in a square of side pixels, never enlarged:
// always this package's own encoding of its pixels, never src itself. A PNG
// or a JPEG alone, of at most SmallBytes and SmallSide pixels a side by its
// header, which is read before anything decodes it. The error is a sentence
// for whoever sent it.
func Small(ctx context.Context, src []byte, side int) (out []byte, mime string, err error) {
	if len(src) > SmallBytes {
		return nil, "", fmt.Errorf("it is over %d KB", SmallBytes>>10)
	}
	t, ok := Sniff(src)
	switch {
	case ok && t.Mime == WebP:
		return nil, "", errors.New("it is a WebP, which xbind doesn't decode: send a PNG or a JPEG")
	case !ok || t.Mime != PNG && t.Mime != JPEG:
		return nil, "", errors.New("it is neither a PNG nor a JPEG")
	}
	if err := smallEnough(t.W, t.H); err != nil {
		return nil, "", err
	}
	// and what the decoder itself reads as the size, whatever another header says
	cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", errors.New("it is broken: its header can't be read")
	}
	if err := smallEnough(cfg.Width, cfg.Height); err != nil {
		return nil, "", err
	}
	w := side
	sw, sh := cfg.Width, cfg.Height
	if t.Mime == JPEG && readJPEG(src).orient >= 5 {
		sw, sh = sh, sw
	}
	if sh > sw && sh > side { // fit is by the width: a tall one's is less
		w = side * sw / sh
	}
	out, err = scaled(ctx, src, t.Mime, w)
	switch {
	case ctx.Err() != nil:
		return nil, "", ctx.Err()
	case errors.Is(err, ErrTooLong):
		return nil, "", errors.New("decoding it takes too long")
	case err != nil:
		return nil, "", errors.New("it is broken: it can't be decoded")
	}
	made, _ := Sniff(out)
	return out, made.Mime, nil
}

// smallEnough is why a picture of w × h pixels isn't taken (0: not known).
func smallEnough(w, h int) error {
	switch {
	case max(w, h) > SmallSide:
		return fmt.Errorf("it is %d × %d pixels: at most %d a side", w, h, SmallSide)
	case w > 0 && max(w, h) > smallRatio*min(w, h):
		return fmt.Errorf("it is %d × %d pixels: too narrow to show", w, h)
	}
	return nil
}
