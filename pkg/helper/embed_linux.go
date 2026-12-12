//go:build linux && amd64

package helper

import (
	_ "embed"
	"strings"
)

//go:embed assets/helper.gz
var embeddedHelperGZ []byte

//go:embed assets/helper.sig
var embeddedHelperSigRaw string

// HasEmbeddedHelper reports whether this build bundles deckhero-helper.
const HasEmbeddedHelper = true

func embeddedSigHex() string {
	return strings.TrimSpace(embeddedHelperSigRaw)
}
