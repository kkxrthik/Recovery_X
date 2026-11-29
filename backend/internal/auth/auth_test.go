package auth

import (
	"context"
	"testing"
)

func TestPasswordHashingAndRoleHierarchy(t *testing.T) {
	hash, err := HashPassword("RecoverX#2026")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if hash == "RecoverX#2026" {
		t.Fatal("password hash must not equal plaintext")
	}
	if !CheckPassword(hash, "RecoverX#2026") {
		t.Fatal("CheckPassword failed for valid password")
	}
	if CheckPassword(hash, "wrong-password") {
		t.Fatal("CheckPassword succeeded for invalid password")
	}

	if !HasMinimumRole(RoleAdmin, RoleOperator) || !HasMinimumRole(RoleAdmin, RoleViewer) {
		t.Fatal("ADMIN should satisfy OPERATOR and VIEWER")
	}
	if !HasMinimumRole(RoleOperator, RoleViewer) || HasMinimumRole(RoleOperator, RoleAdmin) {
		t.Fatal("OPERATOR role hierarchy mismatch")
	}
	if HasMinimumRole(RoleViewer, RoleOperator) || HasMinimumRole(RoleViewer, RoleAdmin) {
		t.Fatal("VIEWER must not satisfy OPERATOR or ADMIN")
	}
}

func TestJWTGenerateAndValidate(t *testing.T) {
	svc := New(nil, "unit-test-secret-key")
	pair, err := svc.GenerateToken(context.Background(), "user-123", RoleOperator)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	claims, err := svc.ValidateToken(context.Background(), pair.AccessToken)
	if err != nil {
		t.Fatalf("ValidateToken failed: %v", err)
	}
	if claims.UserID != "user-123" || claims.Role != RoleOperator {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	other := New(nil, "wrong-secret")
	if _, err := other.ValidateToken(context.Background(), pair.AccessToken); err == nil {
		t.Fatal("expected tampered/wrong-secret JWT to fail validation")
	}
}
