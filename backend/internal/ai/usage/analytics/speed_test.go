package analytics

import "testing"

func TestResolveRequestSpeedAndWallClockBounds(t *testing.T) {
	ttft, dur := 1500.0, 5500.0
	spd := ResolveRequestSpeed(400, &ttft, nil, &dur)
	if spd.TPSMode != "stream" || spd.TPS == nil || *spd.TPS != 100.0 || spd.WholeTPS == nil || *spd.WholeTPS != 72.7 {
		t.Fatalf("expected stream 100.0 tok/s & whole 72.7 tok/s, got %+v", spd)
	}

	// Buffered tail protection: 200ms stream out of 10s with 600 tokens must fall back to whole
	ttft2, stream2, dur2 := 9800.0, 200.0, 10000.0
	spd2 := ResolveRequestSpeed(600, &ttft2, &stream2, &dur2)
	if spd2.TPSMode != "whole" || spd2.TPS == nil || *spd2.TPS != 60.0 {
		t.Fatalf("expected buffered tail fallback to whole 60.0 tok/s, got %+v", spd2)
	}

	// Wall-clock estimation bounds
	wc := ResolveWallClockSpeed(250, 1_000_000, 1_005_000, 50, 600_000)
	if wc.TPSMode != "whole" || wc.DurationMs == nil || *wc.DurationMs != 5000 || wc.TPS == nil || *wc.TPS != 50.0 {
		t.Fatalf("expected wall clock whole 50.0 tok/s (5000ms), got %+v", wc)
	}
	if tooFast := ResolveWallClockSpeed(250, 1_000_000, 1_000_020, 50, 600_000); tooFast.DurationMs != nil {
		t.Fatalf("expected <50ms wall clock rejected, got %+v", tooFast)
	}
	if tooSlow := ResolveWallClockSpeed(250, 1_000_000, 1_700_000, 50, 600_000); tooSlow.DurationMs != nil {
		t.Fatalf("expected >10m wall clock rejected, got %+v", tooSlow)
	}
}
