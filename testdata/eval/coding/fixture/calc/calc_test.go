package calc

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %v, want 5", got)
	}
}

func TestDiv(t *testing.T) {
	for _, tc := range []struct{ a, b, want float64 }{{7, 2, 3.5}, {1, 4, 0.25}, {1, 3, 1.0 / 3}} {
		if got := Div(tc.a, tc.b); got != tc.want {
			t.Errorf("Div(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
