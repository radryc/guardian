package digest

import "testing"

func TestNormalizedHashRejectsUnmarshalableValue(t *testing.T) {
	if _, err := NormalizedHash(make(chan int)); err == nil {
		t.Fatal("NormalizedHash() error = nil, want marshal error")
	}
}

func TestMustNormalizedHashPanicsOnUnmarshalableValue(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustNormalizedHash() did not panic for unmarshalable value")
		}
	}()
	_ = MustNormalizedHash(make(chan int))
}
