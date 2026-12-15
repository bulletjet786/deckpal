//go:build !linux

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "deckhero-rootctl is only supported on Linux/SteamOS")
	os.Exit(1)
}
