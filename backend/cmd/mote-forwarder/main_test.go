package main

import (
	"slices"
	"testing"
)

func TestWithEnvDeduplicatesAndSetsFlag(t *testing.T) {
	got := withEnv([]string{"PATH=/bin", "moteHalo_from_legacy_mote=0", "FOO=bar"}, fromLegacyEnvKey, "1")
	want := []string{"PATH=/bin", "FOO=bar", "MOTEHALO_FROM_LEGACY_MOTE=1"}
	if !slices.Equal(got, want) {
		t.Fatalf("withEnv mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}
