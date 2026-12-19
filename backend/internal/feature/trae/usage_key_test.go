package trae

import (
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func TestTraeUsageAccountKeySkipsUnknownIdentity(t *testing.T) {
	p := New()
	acc := spi.StoredAccount{
		ID:       "tr_12345",
		Platform: PlatformID,
		Identity: "unknown",
		Payload:  hostenv.MustMarshalJSON(Payload{UserID: "uid_9876"}),
	}
	if got := p.UsageAccountKey(acc); got != "uid_9876" {
		t.Fatalf("expected fallback to uid_9876 when identity is unknown, got %q", got)
	}

	accNoUID := spi.StoredAccount{
		ID:       "tr_555",
		Platform: PlatformID,
		Identity: "UNKNOWN",
		Payload:  hostenv.MustMarshalJSON(Payload{Nickname: "unknown"}),
	}
	if got := p.UsageAccountKey(accNoUID); got != "tr_555" {
		t.Fatalf("expected fallback to account ID when identity and nickname are unknown, got %q", got)
	}
}
