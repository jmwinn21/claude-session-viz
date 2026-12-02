package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"csviz/internal/vault"
)

// A new process reuses the notes an earlier one stored: same size and mtime means not re-read.
func TestVaultNotesOutliveTheProcess(t *testing.T) {
	dir := t.TempDir()
	root, db := filepath.Join(dir, "vault"), filepath.Join(dir, "csviz.db")
	os.MkdirAll(root, 0o755)
	a, b := filepath.Join(root, "A.md"), filepath.Join(root, "B.md")
	os.WriteFile(a, []byte("#one"), 0o644)
	os.WriteFile(b, []byte("#bee"), 0o644)

	st, err := Open(db, false)
	if err != nil {
		t.Fatal(err)
	}
	v1, _ := vault.Load(root, nil)
	if err := st.SaveVault(v1, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Same size and mtime, different content: only a stored note can still say "one".
	fi, _ := os.Stat(a)
	os.WriteFile(a, []byte("#two"), 0o644)
	os.Chtimes(a, fi.ModTime(), fi.ModTime())
	os.Remove(b)

	st, err = Open(db, false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	prev, err := st.Vault(root)
	if err != nil {
		t.Fatal(err)
	}
	v2, _ := vault.Load(root, prev)
	if n := v2.ByPath(a); n == nil || !slices.Equal(n.Tags, []string{"one"}) {
		t.Fatalf("A was parsed again instead of read from the archive: %+v", n)
	}
	if err := st.SaveVault(v2, prev); err != nil {
		t.Fatal(err)
	}
	if prev, _ = st.Vault(root); prev.ByPath(b) != nil {
		t.Fatal("deleted note still stored")
	}
}
