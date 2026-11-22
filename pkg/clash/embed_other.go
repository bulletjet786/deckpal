//go:build !linux || !amd64

package clash

// On macOS or non-Linux/amd64 platforms, embedded Linux assets are completely excluded
// from the binary by the Go compiler. This keeps the macOS binary lightweight (0 MB overhead)
// and ensures no Linux ELF binaries are packed or executed on Darwin.

const HasEmbeddedAssets = false

var MihomoGz []byte = nil
var WebUIGz []byte = nil
