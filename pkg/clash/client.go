package clash

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// VersionResponse represents Clash /version response.
type VersionResponse struct {
	Version string `json:"version"`
	Premium bool   `json:"premium"`
	Meta    bool   `json:"meta"`
}

// ConfigResponse represents Clash /configs response.
type ConfigResponse struct {
	Port      int    `json:"port"`
	SocksPort int    `json:"socks-port"`
	MixedPort int    `json:"mixed-port"`
	Mode      string `json:"mode"`
	LogLevel  string `json:"log-level"`
}

// CheckController checks if the Clash External Controller API is accessible.
func CheckController(host string, port int, secret string) (*VersionResponse, bool) {
	if host == "" {
		host = "127.0.0.1"
	}
	if port <= 0 {
		port = 9090
	}

	url := fmt.Sprintf("http://%s:%d/version", host, port)
	client := http.Client{Timeout: 600 * time.Millisecond}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, false
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}

	resp, err := client.Do(req)
	if err != nil || resp == nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var ver VersionResponse
		if err := json.NewDecoder(resp.Body).Decode(&ver); err == nil {
			return &ver, true
		}
		return nil, true
	}

	// 401 Unauthorized also indicates the controller is active and listening
	if resp.StatusCode == http.StatusUnauthorized {
		return &VersionResponse{Version: "Protected (Secret Required)"}, true
	}

	return nil, false
}

// FetchRemoteSubscription downloads a remote YAML subscription.
func FetchRemoteSubscription(subURL string) (string, error) {
	client := http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodGet, subURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "clash.meta/v1.18.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch subscription: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("subscription server returned HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read subscription body: %w", err)
	}

	return string(data), nil
}
