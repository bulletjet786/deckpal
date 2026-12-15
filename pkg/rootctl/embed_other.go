//go:build !linux || !amd64

package rootctl

var embeddedRootctlGZ []byte

// HasEmbeddedBinary is false on non-Linux/amd64 builds (e.g. macOS local preview).
const HasEmbeddedBinary = false

func embeddedSigHex() string {
	return ""
}
