package flash

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"path"
	"strings"
)

// RuffleTgz is the embedded official @ruffle-rs/ruffle self-hosted WASM bundle
// (ruffle.js + ruffle_web_bg.*.wasm + licenses), served completely offline.
//
//go:embed assets/ruffle.tgz
var RuffleTgz []byte

// Yanlong1SWF is the embedded built-in Flash ROM: 《炎龙传说 1.0》.
//
//go:embed assets/yanlong1.swf
var Yanlong1SWF []byte

// GoldMinerSWF is the embedded built-in Flash ROM: 《黄金矿工》中文版.
//
//go:embed assets/goldminer.swf
var GoldMinerSWF []byte

// PlayerHTML is the embedded full-viewport Steam Deck Ruffle player & gamepad adapter page.
//
//go:embed player.html
var PlayerHTML []byte

// HasEmbeddedRuffle reports whether the Ruffle WASM bundle is embedded in this binary.
const HasEmbeddedRuffle = true

// loadRuffleFiles unpacks RuffleTgz into an in-memory map keyed by filename.
func loadRuffleFiles() (map[string][]byte, error) {
	if len(RuffleTgz) == 0 {
		return nil, fmt.Errorf("embedded ruffle bundle is empty")
	}

	gz, err := gzip.NewReader(bytes.NewReader(RuffleTgz))
	if err != nil {
		return nil, fmt.Errorf("open ruffle gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	files := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read ruffle tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name == "." || strings.HasPrefix(name, "..") || strings.Contains(name, "/") {
			name = path.Base(name)
		}
		if strings.HasPrefix(name, "._") {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("read ruffle entry %q: %w", name, err)
		}
		files[name] = data
	}

	if _, ok := files["ruffle.js"]; !ok {
		return nil, fmt.Errorf("embedded ruffle bundle missing ruffle.js")
	}
	return files, nil
}
