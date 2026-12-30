//go:build !linux

package flash

// RuffleLinuxGz is empty on non-Linux builds; macOS dev uses the embedded WASM player.
var RuffleLinuxGz []byte

// HasEmbeddedNativeRuffle is false on non-Linux builds.
const HasEmbeddedNativeRuffle = false
