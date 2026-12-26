package clash

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStartPushServerAndQR(t *testing.T) {
	ps, err := StartPushServer(nil)
	if err != nil {
		t.Skipf("skipping LAN push server test (no LAN IP in test env): %v", err)
	}
	defer ps.Close()

	if len(ps.QRPng) < 100 {
		t.Fatalf("expected valid QR PNG bytes, got %d bytes", len(ps.QRPng))
	}
	if !strings.HasPrefix(ps.URL, "http://") {
		t.Fatalf("unexpected push URL: %s", ps.URL)
	}

	resp, err := http.Get(ps.URL)
	if err != nil {
		t.Fatalf("GET %s failed: %v", ps.URL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Deck 搭子 订阅推送") {
		t.Error("expected Deck 搭子 mobile push page title in response")
	}
}
