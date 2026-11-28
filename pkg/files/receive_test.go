package files

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStartReceiveServerAndUpload(t *testing.T) {
	dstDir := t.TempDir()
	gotCh := make(chan string, 1)

	rs, err := StartReceiveServer(dstDir, func(name string, size int64) {
		gotCh <- name
	})
	if err != nil {
		t.Skipf("skipping LAN receive server test (no LAN IP): %v", err)
	}
	defer rs.Close()

	// 1. Check landing page
	resp, err := http.Get(rs.URL)
	if err != nil {
		t.Fatalf("GET %s failed: %v", rs.URL, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d", resp.StatusCode)
	}

	// 2. Upload a file via multipart POST
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "game_patch.zip")
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	_, _ = fw.Write([]byte("streaming-payload"))
	_ = mw.Close()

	upResp, err := http.Post(rs.URL+"/upload", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatalf("POST /upload failed: %v", err)
	}
	upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 on upload, got %d", upResp.StatusCode)
	}

	select {
	case name := <-gotCh:
		if name != "game_patch.zip" {
			t.Errorf("expected callback name game_patch.zip, got %q", name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for onReceived callback")
	}

	saved, err := os.ReadFile(filepath.Join(dstDir, "game_patch.zip"))
	if err != nil {
		t.Fatalf("expected uploaded file on disk: %v", err)
	}
	if string(saved) != "streaming-payload" {
		t.Errorf("unexpected uploaded content: %q", string(saved))
	}
}
