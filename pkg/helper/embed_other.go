//go:build !linux || !amd64

package helper

var embeddedHelperGZ []byte

// HasEmbeddedHelper is false on non-Linux/amd64 builds (e.g. macOS local preview).
const HasEmbeddedHelper = false

func embeddedSigHex() string {
	return ""
}
