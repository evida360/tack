package coding

import (
	"testing"

	"github.com/evida360/tack/workspace"
)

func TestOptions_Defaults(t *testing.T) {
	// E14-S01 AC-7
	_, err := Options{}.withDefaults()
	if want := "coding: Options.Workspace is required"; err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}

	w, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Options{Workspace: w}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracker == nil {
		t.Error("Tracker is nil")
	}
	if got.MaxBackground != 8 {
		t.Errorf("MaxBackground = %d, want 8", got.MaxBackground)
	}
	if got.Now == nil {
		t.Error("Now is nil")
	}

	tr := NewReadTracker(1)
	got, err = Options{Workspace: w, Tracker: tr, MaxBackground: 3}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracker != tr || got.MaxBackground != 3 {
		t.Errorf("explicit values were replaced: tracker same=%v, MaxBackground=%d", got.Tracker == tr, got.MaxBackground)
	}
}
