package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenFileMissingReportsError(t *testing.T) {
	a := &App{}
	for _, name := range []string{"不存在 照片.JPG", "不存在 影片.MP4"} {
		err := a.OpenFile(filepath.Join(t.TempDir(), "中文 資料夾", name))
		if err == nil || !strings.Contains(err.Error(), "檔案不存在") {
			t.Fatalf("%s: expected 檔案不存在 error, got %v", name, err)
		}
	}
}

func TestOpenFolderMissingReportsError(t *testing.T) {
	a := &App{}
	err := a.OpenFolder(filepath.Join(t.TempDir(), "沒有的 資料夾", "x.jpg"))
	if err == nil || !strings.Contains(err.Error(), "路徑不存在") {
		t.Fatalf("expected 路徑不存在 error, got %v", err)
	}
	_ = os.Args
}
