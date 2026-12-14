package radar

import "testing"

func TestParseScutilProxyOutput(t *testing.T) {
	raw := `<dictionary> {
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
}`
	enabled, server := parseScutilProxyOutput(raw)
	if !enabled || server != "127.0.0.1:7890" {
		t.Fatalf("unexpected HTTP proxy parse: enabled=%v server=%q", enabled, server)
	}

	socksRaw := `<dictionary> {
  HTTPEnable : 0
  SOCKSEnable : 1
  SOCKSProxy : 127.0.0.1
  SOCKSPort : 1080
}`
	enabled, server = parseScutilProxyOutput(socksRaw)
	if !enabled || server != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected SOCKS proxy parse: enabled=%v server=%q", enabled, server)
	}

	disabledRaw := `<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
}`
	enabled, server = parseScutilProxyOutput(disabledRaw)
	if enabled || server != "" {
		t.Fatalf("expected disabled proxy, got enabled=%v server=%q", enabled, server)
	}
}
