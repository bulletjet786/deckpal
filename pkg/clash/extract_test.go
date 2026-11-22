package clash

import (
	"runtime"
	"testing"
)

func TestEmbeddedAssetsFlag(t *testing.T) {
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		if !HasEmbeddedAssets {
			t.Errorf("expected HasEmbeddedAssets to be true on linux/amd64")
		}
		if len(MihomoGz) == 0 {
			t.Errorf("expected MihomoGz to be non-empty on linux/amd64")
		}
		if len(WebUIGz) == 0 {
			t.Errorf("expected WebUIGz to be non-empty on linux/amd64")
		}
	} else {
		if HasEmbeddedAssets {
			t.Errorf("expected HasEmbeddedAssets to be false on %s/%s", runtime.GOOS, runtime.GOARCH)
		}
		if MihomoGz != nil {
			t.Errorf("expected MihomoGz to be nil on non-linux")
		}
		if WebUIGz != nil {
			t.Errorf("expected WebUIGz to be nil on non-linux")
		}
	}
}
