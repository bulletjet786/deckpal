package clash

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestGenerateDefaultConfig(t *testing.T) {
	cfg := GenerateDefaultConfig()
	if !strings.Contains(cfg, "mixed-port: 7890") {
		t.Error("expected mixed-port: 7890 in config")
	}
	if !strings.Contains(cfg, "external-controller: 127.0.0.1:9090") {
		t.Error("expected external-controller: 127.0.0.1:9090 in config")
	}
	if !strings.Contains(cfg, "steamcontent.com,DIRECT") {
		t.Error("expected steam cdn direct rule in config")
	}
	if !strings.Contains(cfg, "steamcommunity.com,PROXY") {
		t.Error("expected steamcommunity proxy rule in config")
	}
}

func TestGenerateServiceUnitContent(t *testing.T) {
	unit := GenerateServiceUnitContent()
	if !strings.Contains(unit, "User=root") {
		t.Error("expected User=root in system service unit")
	}
	if !strings.Contains(unit, GetMihomoBinPath()) {
		t.Errorf("expected mihomo path %s in service unit", GetMihomoBinPath())
	}
	if !strings.Contains(unit, "WantedBy=multi-user.target") {
		t.Error("expected multi-user.target in system service unit")
	}
}

func TestGeneratePolkitAndAtomicKeep(t *testing.T) {
	rule := GeneratePolkitRule()
	if !strings.Contains(rule, ServiceName) {
		t.Errorf("expected %s in polkit rule", ServiceName)
	}
	if !strings.Contains(rule, "org.freedesktop.systemd1.manage-units") {
		t.Error("expected manage-units in polkit rule")
	}
	keep := GenerateAtomicUpdateKeep()
	if strings.TrimSpace(keep) != PolkitRulePath {
		t.Errorf("expected atomic keep path %s, got %q", PolkitRulePath, keep)
	}
}

func TestCheckControllerMock(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"version":"v1.18.0","meta":true,"premium":false}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("failed to parse test server url: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())

	ver, ok := CheckController(u.Hostname(), port, "")
	if !ok {
		t.Fatal("expected CheckController to return true")
	}
	if ver == nil || ver.Version != "v1.18.0" {
		t.Errorf("expected version v1.18.0, got %+v", ver)
	}
}

func TestMergeSubscriptionConfig(t *testing.T) {
	sample := `mixed-port: 9999
external-controller: 0.0.0.0:1234
secret: "old"
proxies:
  - name: "SG-1"
    type: direct
`
	merged, err := MergeSubscriptionConfig(sample)
	if err != nil {
		t.Fatalf("MergeSubscriptionConfig failed: %v", err)
	}
	if !strings.Contains(merged, "external-controller: 127.0.0.1:9090") {
		t.Error("expected DeckHero external-controller")
	}
	if !strings.Contains(merged, `external-ui: "ui"`) {
		t.Error("expected DeckHero external-ui")
	}
	if !strings.Contains(merged, "tun:") {
		t.Error("expected TUN block injected when missing")
	}
	if !strings.Contains(merged, `name: "SG-1"`) {
		t.Error("expected user proxy preserved")
	}
	if strings.Contains(merged, "0.0.0.0:1234") {
		t.Error("expected old external-controller stripped")
	}
}
