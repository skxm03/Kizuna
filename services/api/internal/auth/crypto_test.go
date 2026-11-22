package auth_test

import (
	"testing"

	"github.com/skxm03/kizuna/services/api/internal/auth"
)

func TestGenerateRandomToken(t *testing.T) {
	tok1, err := auth.GenerateRandomToken(32)
	if err != nil {
		t.Fatalf("GenerateRandomToken unexpected error: %v", err)
	}

	tok2, err := auth.GenerateRandomToken(32)
	if err != nil {
		t.Fatalf("GenerateRandomToken unexpected error: %v", err)
	}

	if tok1 == tok2 {
		t.Fatal("expected unique random tokens, got identical")
	}

	if len(tok1) == 0 {
		t.Fatal("expected non-empty token")
	}
}

func TestHashToken(t *testing.T) {
	tok := "test-token-123"
	hash1 := auth.HashToken(tok)
	hash2 := auth.HashToken(tok)

	if hash1 != hash2 {
		t.Fatalf("expected identical hash for same token, got %s and %s", hash1, hash2)
	}

	if len(hash1) != 64 {
		t.Fatalf("expected 64 character hex string for SHA256, got len %d", len(hash1))
	}

	otherHash := auth.HashToken("different-token")
	if hash1 == otherHash {
		t.Fatal("expected different hashes for different tokens")
	}
}

