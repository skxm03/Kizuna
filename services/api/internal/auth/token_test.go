package auth_test

import (
	"testing"
	"time"

	"github.com/skxm03/kizuna/services/api/internal/auth"
)

func TestTokenSigner_MintAndVerify(t *testing.T) {
	secret := []byte("super-secret-key-at-least-32-bytes-long")
	signer := auth.NewTokenSigner(secret, 15*time.Minute)

	userID := "usr_123456789"
	tokenStr, err := signer.Mint(userID)
	if err != nil {
		t.Fatalf("Mint() unexpected error: %v", err)
	}

	claims, err := signer.Verify(tokenStr)
	if err != nil {
		t.Fatalf("Verify() unexpected error: %v", err)
	}

	if claims.UserID != userID {
		t.Errorf("expected UserID %s, got %s", userID, claims.UserID)
	}
}

func TestTokenSigner_TamperedTokenFails(t *testing.T) {
	secret := []byte("super-secret-key-at-least-32-bytes-long")
	signer := auth.NewTokenSigner(secret, 15*time.Minute)

	tokenStr, err := signer.Mint("usr_123")
	if err != nil {
		t.Fatalf("Mint() failed: %v", err)
	}

	tampered := tokenStr + "tampered"
	_, err = signer.Verify(tampered)
	if err == nil {
		t.Fatal("expected error on tampered token, got nil")
	}
}

func TestTokenSigner_ExpiredTokenFails(t *testing.T) {
	secret := []byte("super-secret-key-at-least-32-bytes-long")
	signer := auth.NewTokenSigner(secret, -1*time.Minute) // expired

	tokenStr, err := signer.Mint("usr_expired")
	if err != nil {
		t.Fatalf("Mint() failed: %v", err)
	}

	_, err = signer.Verify(tokenStr)
	if err == nil {
		t.Fatal("expected error on expired token, got nil")
	}
}

func TestTokenSigner_WrongSecretFails(t *testing.T) {
	signer1 := auth.NewTokenSigner([]byte("secret-key-1-at-least-32-bytes-long"), 15*time.Minute)
	signer2 := auth.NewTokenSigner([]byte("secret-key-2-at-least-32-bytes-long"), 15*time.Minute)

	tokenStr, err := signer1.Mint("usr_123")
	if err != nil {
		t.Fatalf("Mint() failed: %v", err)
	}

	_, err = signer2.Verify(tokenStr)
	if err == nil {
		t.Fatal("expected error verifying with wrong secret, got nil")
	}
}

