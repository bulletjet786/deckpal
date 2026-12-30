//go:build linux

package flash

import _ "embed"

// RuffleLinuxGz is the gzip-compressed official Ruffle native Linux x86_64 binary.
//
//go:embed assets/ruffle-linux.gz
var RuffleLinuxGz []byte

// HasEmbeddedNativeRuffle reports whether the native Linux Ruffle binary is embedded.
const HasEmbeddedNativeRuffle = true
