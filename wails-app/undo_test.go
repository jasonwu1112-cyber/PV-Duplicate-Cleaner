package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUndoLastMove(t *testing.T) {
	root := t.TempDir()
	origDir := filepath.Join(root, "Photos")
	review := filepath.Join(root, "待刪除_20261211_Photos")
	os.MkdirAll(origDir, 0o755)
	os.MkdirAll(review, 0o755)
	moved := filepath.Join(review, "IMG_1.jpg")
	os.WriteFile(moved, []byte("x"), 0o644)
	orig := filepath.Join(origDir, "IMG_1.jpg")

	app := NewApp()
	app.lastMove = map[string]string{orig: moved}
	app.lastReviewFolder = review
	res, err := app.UndoLastMove()
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || len(res.Failed) != 0 {
		t.Fatalf("restored=%d failed=%v", res.Restored, res.Failed)
	}
	if _, err := os.Stat(orig); err != nil {
		t.Fatal("file not restored:", err)
	}
	if _, err := os.Stat(review); !os.IsNotExist(err) {
		t.Fatal("empty review folder should be removed")
	}
	// Second undo: nothing left.
	if _, err := app.UndoLastMove(); err == nil {
		t.Fatal("expected error when nothing to undo")
	}

	// No-overwrite: original path occupied again.
	os.MkdirAll(review, 0o755)
	os.WriteFile(moved, []byte("y"), 0o644)
	app.lastMove = map[string]string{orig: moved}
	res, err = app.UndoLastMove()
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 0 || len(res.Failed) != 1 {
		t.Fatalf("restored=%d failed=%v", res.Restored, res.Failed)
	}
	if len(app.lastMove) != 1 {
		t.Fatal("failed entry should stay in undo record")
	}
}
