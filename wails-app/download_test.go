package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadZipOnceOK(t *testing.T) {
	payload := []byte("PK-fake-zip-content")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), "Mozilla") {
			t.Errorf("expected browser-like UA, got %q", r.UserAgent())
		}
		w.Header().Set("Content-Length", "19")
		w.Write(payload)
	}))
	defer srv.Close()

	a := &App{}
	zipPath := filepath.Join(t.TempDir(), "dl.zip")
	if err := a.downloadZipOnce(srv.URL, zipPath); err != nil {
		t.Fatalf("downloadZipOnce: %v", err)
	}
	got, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Errorf("downloaded %q, want %q", got, payload)
	}
}

func TestDownloadZipOnce503(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	a := &App{}
	zipPath := filepath.Join(t.TempDir(), "dl.zip")
	err := a.downloadZipOnce(srv.URL, zipPath)
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected HTTP 503 error, got %v", err)
	}
	if _, statErr := os.Stat(zipPath); !os.IsNotExist(statErr) {
		t.Errorf("partial zip should not exist after 503")
	}
}
