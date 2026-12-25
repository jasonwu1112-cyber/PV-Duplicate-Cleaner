package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingDirOrFallback(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "Google 相簿", "Darts")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"existing dir unchanged", sub, sub},
		{"moved leaf falls to parent", filepath.Join(sub, "gone"), sub},
		{"moved subtree falls to ancestor", filepath.Join(base, "nope", "deeper", "x"), base},
		{"empty falls home", "", home},
	}
	for _, c := range cases {
		if got := existingDirOrFallback(c.in); got != c.want {
			t.Errorf("%s: existingDirOrFallback(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}

	// Nonexistent drive / root: must fall back to home, never error path.
	for _, in := range []string{`Z:\GoogleTakeouts1210\Takeout\Google 相簿\Darts`, "/nonexistent-root-xyz/a/b"} {
		got := existingDirOrFallback(in)
		if got == in {
			t.Errorf("nonexistent %q returned unchanged", in)
		}
		if got != "" {
			if fi, err := os.Stat(got); err != nil || !fi.IsDir() {
				t.Errorf("fallback for %q = %q, not an existing dir", in, got)
			}
		}
	}

	// A file path is not a directory: falls to its parent.
	f := filepath.Join(base, "file.jpg")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := existingDirOrFallback(f); got != base {
		t.Errorf("file path: got %q, want %q", got, base)
	}
}
