package tileicon

import (
	"bytes"
	"image/color"
	"testing"
)

// TestGroundsAreAlikeToday: ground is in the contract (the route's ground=,
// the cache key, the URL and ETag) but no ground draws differently yet:
// forGround — the one place a per-theme colour mapping will go, taking the
// SVG's bytes and the ground before the renderer sees them — is the
// identity, so day and night are the same bytes at every size. An
// icon.png is the same on every ground by design.
func TestGroundsAreAlikeToday(t *testing.T) {
	svg := svgDoc(`<circle cx="8" cy="8" r="6" fill="#123456"/>`)
	if !bytes.Equal(forGround(svg, Night), svg) || !bytes.Equal(forGround(svg, Day), svg) {
		t.Fatal("forGround changed the SVG: a colour mapping landed — this test and the docs say otherwise")
	}
	s := NewService(shared)
	src := mem(map[string][]byte{SVGName: svg})
	day, _ := s.Make(Key{Tile: "apps/g"}, src, Day)
	night, _ := s.Make(Key{Tile: "apps/g"}, src, Night)
	if day == nil || night == nil || day == night {
		t.Fatal("day and night are one held icon, or none: ground isn't part of the cache key")
	}
	if day.Ground != Day || night.Ground != Night || day.Tag != night.Tag {
		t.Fatalf("grounds %s %s, tags %s %s", day.Ground, night.Ground, day.Tag, night.Tag)
	}
	for _, n := range Sizes {
		if !bytes.Equal(day.PNG[n], night.PNG[n]) {
			t.Fatalf("size %d: day and night differ", n)
		}
	}
	// an icon.png: one icon for every ground
	png := mem(map[string][]byte{PNGName: encode(t, solid(256, color.NRGBA{1, 2, 3, 255}))})
	pd, _ := s.Make(Key{Tile: "apps/p"}, png, Day)
	pn, _ := s.Make(Key{Tile: "apps/p"}, png, Night)
	if pd == nil || pd != pn || pn.Ground != Day {
		t.Fatal("an icon.png varied by ground")
	}
	for in, want := range map[string]Ground{"": Day, "day": Day, "night": Night} {
		if g, ok := ParseGround(in); !ok || g != want {
			t.Fatalf("%q: %v %v", in, g, ok)
		}
	}
	for _, in := range []string{"Day", "dark", "light", "auto", " day"} {
		if _, ok := ParseGround(in); ok {
			t.Fatalf("%q is a ground", in)
		}
	}
}
