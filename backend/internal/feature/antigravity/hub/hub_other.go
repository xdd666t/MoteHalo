//go:build !darwin

package hub

import "context"

func SnapshotMacSharedHubs(_ string, _ string, _ bool) []Snapshot { return nil }

func StopMacSharedHubs(_ context.Context, _ []Snapshot) ([]Snapshot, []string) { return nil, nil }

func RestartMacSharedHubs(_ context.Context, _ []Snapshot) []string { return nil }
