package helper

import "testing"

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("RahasiaKue123")
	if err != nil {
		t.Fatalf("HashPassword unexpected error: %v", err)
	}
	if hash == "" || hash == "RahasiaKue123" {
		t.Fatalf("expected non-empty hashed password, got %q", hash)
	}

	if !VerifyPassword(hash, "RahasiaKue123") {
		t.Fatal("expected VerifyPassword to match original password")
	}
	if VerifyPassword(hash, "SalahPassword") {
		t.Fatal("expected VerifyPassword to reject wrong password")
	}
	if VerifyPassword("", "RahasiaKue123") || VerifyPassword(hash, "") {
		t.Fatal("expected VerifyPassword to reject empty hash or password")
	}
}

func TestGenerateRefreshTokenAndHashToken(t *testing.T) {
	plain1, hash1, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken unexpected error: %v", err)
	}
	plain2, hash2, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("GenerateRefreshToken unexpected error: %v", err)
	}

	if plain1 == "" || plain1 == plain2 {
		t.Fatalf("expected unique non-empty refresh tokens, got %q and %q", plain1, plain2)
	}
	if hash1 == "" || hash1 == plain1 || hash1 == hash2 {
		t.Fatalf("expected unique SHA-256 hashes, got %q and %q", hash1, hash2)
	}
	if got := HashToken(plain1); got != hash1 {
		t.Fatalf("HashToken mismatch: got %q, want %q", got, hash1)
	}
}
