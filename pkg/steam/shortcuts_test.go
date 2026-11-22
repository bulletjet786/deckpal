package steam

import (
	"strings"
	"testing"
)

func TestBuildAddNonSteamGameURL(t *testing.T) {
	got := BuildAddNonSteamGameURL("/home/deck/.local/share/applications/deckhero.desktop")
	if !strings.HasPrefix(got, "steam://addnonsteamgame/") {
		t.Fatalf("unexpected prefix: %s", got)
	}
	if !strings.Contains(got, "%2Fhome%2Fdeck%2F") {
		t.Errorf("expected URL-encoded path, got %s", got)
	}
}
