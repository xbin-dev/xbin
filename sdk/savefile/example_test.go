package savefile_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/xbin-dev/xbin/sdk/savefile"
)

// A list that people edit in the tile's editor while the backend adds to it.
func ExampleWrite() {
	dir, err := os.MkdirTemp("", "savefile")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "list.md")
	_ = os.WriteFile(p, []byte("- milk\n"), 0o644)

	was, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte("- milk\n- bread\n"), 0o644) // somebody saves it
	for {
		_, err := savefile.Write(p, bytes.NewReader(append(bytes.Clone(was), "- eggs\n"...)), savefile.Options{Check: savefile.Still(was)})
		if !errors.Is(err, savefile.ErrChanged) {
			break
		}
		was, _ = os.ReadFile(p) // read it again, and add to that
	}

	now, _ := os.ReadFile(p)
	fmt.Print(string(now))
	// Output:
	// - milk
	// - bread
	// - eggs
}
