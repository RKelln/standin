package words

import (
	"testing"

	"github.com/RKelln/standin/internal/scan"
)

// All headers here are invented.

// Question headers from a sign-up form are labels, not names, even when they
// hold capitalised words, places or short forms.
func TestLongQuestionHeadersAreVisible(t *testing.T) {
	for _, h := range []string{
		"Which topics interest you most? (Choose all that apply)",
		"Do you want to join a team with people you already know?",
		"What languages do you speak or would you like to offer on the day?",
		"Have you used Claude or ChatGPT before coming to the Toronto event?",
		"Would you like Zelda Quorn to contact you about next steps?",
		"Please tell us about your Python and JavaScript experience, if any",
		"I agree to the photo and video terms for the Hackathon on Dec 12",
	} {
		if kind, ok := scan.LooksLikeDataHeader(h); ok {
			t.Errorf("long header %q was hidden as %s", h, kind)
		}
	}
}

// Short headers keep the old check, and a long header that holds an email, a
// phone number or a long number is still data.
func TestShortAndEmbeddedStillHidden(t *testing.T) {
	for _, h := range []string{
		"Zelda Quorn",
		"Sean O'Brien",
		"Oksana",
		"zelda.quorn@example.org",
		"Contact zelda.quorn@example.org about the long term plan",
		"Call 416-555-0123 for the next steps today please",
		"Account 123456789 balance for the month of March",
	} {
		if _, ok := scan.LooksLikeDataHeader(h); !ok {
			t.Errorf("header %q should still be hidden", h)
		}
	}
}

func TestReleasedHeaderIsVisible(t *testing.T) {
	defer func() { scan.ReleasedHeader = nil }()
	scan.ReleasedHeader = func(n string) bool { return n == "Zelda Quorn" }
	if _, ok := scan.LooksLikeDataHeader("Zelda Quorn"); ok {
		t.Error("a released header should not be hidden")
	}
	if _, ok := scan.LooksLikeDataHeader("Sean O'Brien"); !ok {
		t.Error("only the released header is let through")
	}
}
