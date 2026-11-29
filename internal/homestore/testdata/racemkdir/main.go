// Command racemkdir races a mkdir of a/b/c/log against the creation of
// its parents (os.MkdirAll in another thread), rounds times under base,
// and prints how often the mkdir answered ECHILD (TestHomeOverlayMkdirRace).
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

func main() {
	base := os.Args[1]
	rounds, _ := strconv.Atoi(os.Args[2])
	echild := 0
	for r := 0; r < rounds; r++ {
		root := filepath.Join(base, fmt.Sprintf(".race%d", r))
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() { defer wg.Done(); <-start; _ = os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755) }()
		go func() {
			defer wg.Done()
			<-start
			for k := 0; k < 100000; k++ {
				err := syscall.Mkdir(filepath.Join(root, "a", "b", "c", "log"), 0o755)
				switch {
				case errors.Is(err, syscall.ENOENT):
					continue // (its parent is not there yet)
				case errors.Is(err, syscall.ECHILD):
					echild++
				}
				return
			}
		}()
		close(start)
		wg.Wait()
		_ = os.RemoveAll(root)
	}
	fmt.Printf("ECHILD %d of %d\n", echild, rounds)
}
