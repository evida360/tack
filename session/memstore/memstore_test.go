package memstore_test

import (
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/session/storetest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var _ session.Store = (*memstore.Store)(nil)

func TestConformance(t *testing.T) {
	// E06-S01 AC-1 AC-2 AC-3 AC-4 AC-5 AC-6 AC-7
	storetest.Run(t, func(*testing.T) session.Store { return memstore.New() })
}
