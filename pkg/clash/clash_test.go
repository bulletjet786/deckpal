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
	if !strings.Contains(unit, "ExecStart=%h/.local/share/deckhero/bin/mihomo") {
		t.Error("expected mihomo path in service unit")
	}
	if !strings.Contains(unit, "WantedBy=default.target") {
		t.Error("expected default.target in service unit")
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
