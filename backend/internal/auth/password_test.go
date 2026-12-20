package auth

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestCheckPassword(t *testing.T) {
	password := "testpassword123"
	wrongPassword := "wrongpassword"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	// Test correct password
	if err := CheckPassword(hash, password); err != nil {
		t.Errorf("CheckPassword should succeed with correct password: %v", err)
	}

	// Test wrong password
	if err := CheckPassword(hash, wrongPassword); err == nil {
		t.Error("CheckPassword should fail with wrong password")
	}
}

// Hashes are what protect the stored password, so pin the cost: a silent drop
// to bcrypt.MinCost would still verify but make brute force far cheaper.
func TestHashPasswordUsesDefaultCost(t *testing.T) {
	hash, err := HashPassword("testpassword123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatalf("bcrypt.Cost failed: %v", err)
	}
	if cost != bcrypt.DefaultCost {
		t.Fatalf("hash cost = %d, want bcrypt.DefaultCost (%d)", cost, bcrypt.DefaultCost)
	}
}
