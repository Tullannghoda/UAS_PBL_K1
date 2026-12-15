package helper

import (
	"errors"
	"testing"
	"time"

	"bakeorder/app/model"

	"github.com/golang-jwt/jwt/v5"
)

func TestNewJWTManagerValidation(t *testing.T) {
	if _, err := NewJWTManager("   ", 15*time.Minute); err == nil {
		t.Fatal("expected error for empty secret")
	}
	if _, err := NewJWTManager("super-secret-key", 0); err == nil {
		t.Fatal("expected error for zero TTL")
	}
}

func TestJWTGenerateAndParse(t *testing.T) {
	mgr, err := NewJWTManager("bakeorder-test-secret", 15*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTManager unexpected error: %v", err)
	}

	in := model.AuthUser{
		UserID:   42,
		Username: "alisya",
		Role:     model.RoleStaff,
	}

	token, err := mgr.GenerateAccessToken(in)
	if err != nil {
		t.Fatalf("GenerateAccessToken unexpected error: %v", err)
	}

	got, err := mgr.ParseAccessToken(token)
	if err != nil {
		t.Fatalf("ParseAccessToken unexpected error: %v", err)
	}
	if got != in {
		t.Fatalf("parsed user mismatch: got %+v, want %+v", got, in)
	}
}

func TestJWTRejectsTamperedExpiredAndAlgNone(t *testing.T) {
	mgr, err := NewJWTManager("bakeorder-test-secret", 15*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTManager unexpected error: %v", err)
	}

	otherMgr, _ := NewJWTManager("different-secret", 15*time.Minute)
	otherTok, _ := otherMgr.GenerateAccessToken(model.AuthUser{
		UserID:   1,
		Username: "glen",
		Role:     model.RoleAdmin,
	})
	if _, err := mgr.ParseAccessToken(otherTok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for wrong signature, got %v", err)
	}

	// Algorithm confusion ("none") harus ditolak.
	algNone := jwt.NewWithClaims(jwt.SigningMethodNone, AccessClaims{
		UserID:   1,
		Username: "attacker",
		Role:     model.RoleAdmin,
	})
	unsignedTok, err := algNone.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("failed creating unsigned token: %v", err)
	}
	if _, err := mgr.ParseAccessToken(unsignedTok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for alg=none, got %v", err)
	}

	// Token kedaluwarsa harus mengembalikan ErrExpiredToken.
	expiredMgr := &JWTManager{
		secret:    []byte("bakeorder-test-secret"),
		accessTTL: -1 * time.Minute,
		issuer:    "bakeorder-api",
	}
	expTok, _ := expiredMgr.GenerateAccessToken(model.AuthUser{
		UserID:   7,
		Username: "melinda",
		Role:     model.RoleCustomer,
	})
	if _, err := mgr.ParseAccessToken(expTok); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("expected ErrExpiredToken for expired token, got %v", err)
	}
}
