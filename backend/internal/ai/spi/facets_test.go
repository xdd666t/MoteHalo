package spi

import (
	"context"
	"encoding/json"
	"testing"
)

type stubCorePlugin struct {
	caps *PlatformCapabilities
}

func (s *stubCorePlugin) Descriptor() PlatformDescriptor { return PlatformDescriptor{ID: "stub"} }
func (s *stubCorePlugin) Init(RuntimeServices)           {}
func (s *stubCorePlugin) ProjectAccount(StoredAccount, int64) AccountProjection {
	return AccountProjection{}
}
func (s *stubCorePlugin) ProjectSummary([]StoredAccount, string, int64) PlatformSummary {
	return PlatformSummary{}
}
func (s *stubCorePlugin) RefreshAccount(context.Context, StoredAccount, bool) (AccountMutation, error) {
	return AccountMutation{}, nil
}
func (s *stubCorePlugin) SwitchAccount(context.Context, StoredAccount, SwitchOptions) (SwitchResult, error) {
	return SwitchResult{}, nil
}
func (s *stubCorePlugin) ImportLocal(context.Context, string) ([]UpsertAccountCmd, error) {
	return nil, nil
}
func (s *stubCorePlugin) ReconcileClient(context.Context, []StoredAccount, string) (ClientStatus, string) {
	return ClientStatus{}, ""
}
func (s *stubCorePlugin) ResolveExecutable(map[string]string) ExecutableTarget { return ExecutableTarget{} }
func (s *stubCorePlugin) StopClient(context.Context, string) error             { return nil }
func (s *stubCorePlugin) LaunchClient(context.Context, string) error           { return nil }
func (s *stubCorePlugin) DefaultPlatformSettings() json.RawMessage             { return json.RawMessage(`{}`) }
func (s *stubCorePlugin) NormalizePlatformSettings(raw json.RawMessage) json.RawMessage {
	return raw
}

type stubExplicitProvider struct {
	stubCorePlugin
}

func (s *stubExplicitProvider) Capabilities() PlatformCapabilities {
	return PlatformCapabilities{Meta: MetaFacet{Settings: s}}
}

func TestResolveCapabilitiesExplicitAndAuto(t *testing.T) {
	if got := ResolveCapabilities(nil); got.Meta.Settings != nil || got.Usage.Core != nil {
		t.Fatalf("expected empty capabilities for nil plugin")
	}

	auto := ResolveCapabilities(&stubCorePlugin{})
	if auto.Meta.Settings == nil {
		t.Fatalf("expected auto-resolved Meta.Settings facet")
	}
	if auto.LiveQuota.Projector != nil || auto.Checkin.Checkin != nil {
		t.Fatalf("expected unimplemented facets to be nil")
	}

	explicit := ResolveCapabilities(&stubExplicitProvider{})
	if explicit.Meta.Settings == nil {
		t.Fatalf("expected explicit CapabilitiesProvider to populate Meta.Settings")
	}
}
