//go:build linux && amd64

package clash

import (
	_ "embed"
)

// MihomoGz is the compressed Mihomo Linux amd64 binary.
//
//go:embed assets/mihomo.gz
var MihomoGz []byte

// WebUIGz is the compressed Metacubexd WebUI static dist tarball.
//
//go:embed assets/webui.tgz
var WebUIGz []byte

const HasEmbeddedAssets = true
