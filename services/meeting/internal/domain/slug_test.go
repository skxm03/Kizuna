package domain_test

import (
	"regexp"
	"testing"

	"kizuna/meeting/internal/domain"
)

func TestGenerateRoomSlug(t *testing.T) {
	slugPattern := regexp.MustCompile(`^[a-z]{3}-[a-z]{4}-[a-z]{3}$`)

	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		slug := domain.GenerateRoomSlug()
		if !slugPattern.MatchString(slug) {
			t.Fatalf("slug %q does not match Google Meet pattern ^[a-z]{3}-[a-z]{4}-[a-z]{3}$", slug)
		}
		if seen[slug] {
			t.Fatalf("duplicate slug generated: %s", slug)
		}
		seen[slug] = true

		if !domain.IsValidRoomSlug(slug) {
			t.Errorf("IsValidRoomSlug(%q) should be true", slug)
		}
	}

	invalidSlugs := []string{
		"",
		"abc-def-ghi",
		"abcd-defg-hijk",
		"ABC-DEFG-HIJ",
		"abc_defg_hij",
		"123-4567-890",
	}

	for _, s := range invalidSlugs {
		if domain.IsValidRoomSlug(s) {
			t.Errorf("IsValidRoomSlug(%q) should be false", s)
		}
	}
}
