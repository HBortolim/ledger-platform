package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// Lives in the metrics package's own test binary: anywhere else an earlier test would already
// have created the series, and this could never fail.
func TestRebuildsTotal_BothSeriesExistBeforeAnyRebuild(t *testing.T) {
	if n := testutil.CollectAndCount(RebuildsTotal); n != 2 {
		t.Errorf("projection_rebuilds_total has %d series at startup, want exactly 2 (ok, error)", n)
	}
}
