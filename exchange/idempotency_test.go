package exchange

import "testing"

func TestNewIdempotencyKeyUnique(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		key, err := newIdempotencyKey()
		if err != nil {
			t.Fatalf("newIdempotencyKey: %v", err)
		}
		if len(key) != 32 {
			t.Fatalf("unexpected key length %d", len(key))
		}
		if seen[key] {
			t.Fatalf("duplicate idempotency key %q", key)
		}
		seen[key] = true
	}
}
