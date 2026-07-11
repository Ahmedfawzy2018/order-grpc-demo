package reqid

import (
	"context"
	"testing"
)

func TestNew_UniqueAndHex(t *testing.T) {
	a, b := New(), New()
	if a == b {
		t.Fatal("expected two distinct ids")
	}
	if len(a) != 32 { // 16 bytes hex-encoded
		t.Fatalf("expected 32-char id, got %d (%q)", len(a), a)
	}
	for _, c := range a {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Fatalf("non-hex character %q in id %q", c, a)
		}
	}
}

func TestContextRoundTrip(t *testing.T) {
	ctx := NewContext(context.Background(), "abc123")
	got, ok := FromContext(ctx)
	if !ok || got != "abc123" {
		t.Fatalf("round trip failed: got %q ok=%v", got, ok)
	}
}

func TestFromContext_Absent(t *testing.T) {
	if id, ok := FromContext(context.Background()); ok || id != "" {
		t.Fatalf("expected empty/absent, got %q ok=%v", id, ok)
	}
}
