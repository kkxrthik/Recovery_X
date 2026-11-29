package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecretsProviderAESGCM(t *testing.T) {
	p1, err := NewSecretsProvider("dev-secret-1")
	if err != nil {
		t.Fatalf("NewSecretsProvider failed: %v", err)
	}
	cipher, err := p1.Encrypt("super_secret_db_password")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if cipher == "super_secret_db_password" || len(cipher) < 10 {
		t.Fatalf("ciphertext did not encrypt plaintext: %q", cipher)
	}
	plain, err := p1.Decrypt(cipher)
	if err != nil || plain != "super_secret_db_password" {
		t.Fatalf("Decrypt mismatch: got %q, err=%v", plain, err)
	}

	// Wrong key must fail authentication tag check
	p2, _ := NewSecretsProvider("different-secret")
	if _, err := p2.Decrypt(cipher); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestRateLimiterBlocksBurstOverflow(t *testing.T) {
	rl := NewRateLimiter(60, 2)
	h := rl.Middleware("login")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd request expected 429 Too Many Requests, got %d", rec.Code)
	}
}

func TestInputValidation(t *testing.T) {
	if _, err := ValidateEmail("User@Example.COM"); err != nil {
		t.Fatalf("valid email rejected: %v", err)
	}
	if _, err := ValidateEmail("not-an-email"); err == nil {
		t.Fatal("invalid email accepted")
	}
	if _, err := ValidateSlug("acme-prod"); err != nil {
		t.Fatalf("valid slug rejected: %v", err)
	}
	if _, err := ValidateSlug("bad slug!; DROP TABLE"); err == nil {
		t.Fatal("SQLi slug accepted")
	}
	if _, err := ValidateIdentifier("primary-1; rm -rf /"); err == nil {
		t.Fatal("unsafe identifier accepted")
	}
	if err := ValidatePort(5432); err != nil {
		t.Fatalf("valid port rejected: %v", err)
	}
	if err := ValidatePort(70000); err == nil {
		t.Fatal("out-of-range port accepted")
	}
}
