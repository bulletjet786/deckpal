//go:build linux && amd64

package rootctl

import (
	_ "embed"
	"strings"
)

//go:embed assets/rootctl.gz
var embeddedRootctlGZ []byte

//go:embed assets/rootctl.sig
var embeddedRootctlSigRaw string

// HasEmbeddedBinary reports whether this build bundles deckhero-rootctl.
const HasEmbeddedBinary = true

func embeddedSigHex() string {
	return strings.TrimSpace(embeddedRootctlSigRaw)
}
