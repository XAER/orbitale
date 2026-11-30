package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSealOpen(t *testing.T) {
	dir := t.TempDir()
	box, created, err := Load("", dir)
	if err != nil || !created {
		t.Fatalf("load: %v created=%v", err, created)
	}
	fi, err := os.Stat(filepath.Join(dir, "secret.key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v %v", fi, err)
	}
	s, err := box.Seal("hunter2")
	if err != nil || !IsSealed(s) || s == "hunter2" {
		t.Fatalf("seal: %q %v", s, err)
	}
	again, created, err := Load("", dir)
	if err != nil || created {
		t.Fatalf("reload: %v %v", err, created)
	}
	if got, err := again.Open(s); err != nil || got != "hunter2" {
		t.Fatalf("open: %q %v", got, err)
	}
	other, _, _ := Load("", t.TempDir())
	if _, err := other.Open(s); err != ErrWrongKey {
		t.Fatalf("want ErrWrongKey, got %v", err)
	}
	if got, _ := box.Open("plain"); got != "plain" {
		t.Fatalf("plaintext passthrough: %q", got)
	}
}

func TestEnvKey(t *testing.T) {
	if _, _, err := Load("short", t.TempDir()); err == nil {
		t.Fatal("want error for short key")
	}
	if _, _, err := Load("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", t.TempDir()); err != nil {
		t.Fatalf("hex key: %v", err)
	}
}
