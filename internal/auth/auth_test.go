package auth

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/XAER/orbitale/internal/store"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong horse") || CheckPassword("garbage", "x") {
		t.Fatal("check mismatch")
	}
}

func TestSetupLoginFlow(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	code := a.SetupCode()
	if len(code) != 8 {
		t.Fatalf("setup code %q", code)
	}
	if _, err := a.Setup(ctx, "WRONG000", "longenough1"); err != ErrBadSetupCode {
		t.Fatalf("want bad code, got %v", err)
	}
	if _, err := a.Setup(ctx, code, "short"); err != ErrWeakPassword {
		t.Fatalf("want weak, got %v", err)
	}
	tok, err := a.Setup(ctx, code, "longenough1")
	if err != nil || tok == "" {
		t.Fatalf("setup: %v", err)
	}
	if a.NeedsSetup() {
		t.Fatal("still needs setup")
	}
	r, _ := http.NewRequest("GET", "/", nil)
	r.AddCookie(Cookie(tok, false))
	if !a.Valid(r) {
		t.Fatal("session not valid")
	}
	if _, err := a.Login(ctx, "nope"); err != ErrBadCredentials {
		t.Fatalf("want bad credentials, got %v", err)
	}
	// A restart keeps the password: no new setup code.
	b, _ := New(ctx, st)
	if b.NeedsSetup() {
		t.Fatal("setup code after restart")
	}
	if err := a.ChangePassword(ctx, "longenough1", "evenlonger22"); err != nil {
		t.Fatal(err)
	}
	if a.Valid(r) {
		t.Fatal("old session survived password change")
	}
	if _, err := a.Login(ctx, "evenlonger22"); err != nil {
		t.Fatal(err)
	}
}
