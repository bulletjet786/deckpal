package clash

import "testing"

func TestEmbeddedAssetsFlag(t *testing.T) {
	if !HasEmbeddedAssets {
		t.Errorf("expected HasEmbeddedAssets to be true")
	}
	if len(MihomoGz) == 0 {
		t.Errorf("expected MihomoGz to be non-empty")
	}
	if len(WebUIGz) == 0 {
		t.Errorf("expected WebUIGz to be non-empty")
	}
}
