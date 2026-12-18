//go:build race

package main

// raceOn: this test binary is built with -race, which runs the code several
// times slower: a wall-clock budget asserts nothing about the code there.
const raceOn = true
