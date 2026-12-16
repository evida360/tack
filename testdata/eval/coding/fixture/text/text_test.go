package text

import "testing"

func TestSumary(t *testing.T) {
	if got, want := Sumary([]string{"a", "b"}), "2 words: a, b"; got != want {
		t.Fatalf("Sumary() = %q, want %q", got, want)
	}
}
