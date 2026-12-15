//go:build !embed_rootctl

package rootctl

var embeddedRootctlGZ []byte

// HasEmbeddedBinary is false when built without `-tags embed_rootctl`.
const HasEmbeddedBinary = false

func embeddedSigHex() string {
	return ""
}
