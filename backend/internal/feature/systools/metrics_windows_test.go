//go:build windows

package systools

import (
	"testing"
	"unicode/utf16"
)

func makeMibRow(alias, desc string, ifType uint32, flags byte, operStatus uint32, physLen uint32, speedBps uint64) mibIfRow2 {
	var row mibIfRow2
	row.Type = ifType
	row.InterfaceAndOperStatusFlags = flags
	row.OperStatus = operStatus
	row.PhysicalAddressLength = physLen
	row.ReceiveLinkSpeed = speedBps
	copy(row.Alias[:], utf16.Encode([]rune(alias)))
	copy(row.Description[:], utf16.Encode([]rune(desc)))
	return row
}

func TestFilterSelectableAdaptersExcludesNDISFilters(t *testing.T) {
	rows := []mibIfRow2{
		makeMibRow("WLAN", "Intel(R) Wi-Fi 6E AX211", 71, 0x01, ifOperStatusUp, 6, 1_153_000_000),
		makeMibRow("WLAN-QoS Packet Scheduler-0000", "Intel(R) Wi-Fi 6E AX211-QoS Packet Scheduler-0000", 71, 0x02, ifOperStatusUp, 6, 1_153_000_000),
		makeMibRow("WLAN-WFP 802.3 MAC Layer LightWeight Filter-0000", "WFP 802.3 MAC Layer LightWeight Filter", 71, 0x00, ifOperStatusUp, 6, 1_153_000_000),
		makeMibRow("WLAN-Native WiFi Filter Driver-0000", "Native WiFi Filter Driver", 71, 0x00, ifOperStatusUp, 6, 1_153_000_000),
		makeMibRow("Meta", "Meta Tunnel", 53, 0x00, ifOperStatusUp, 0, 100_000_000_000),
		makeMibRow("vEthernet (Default Switch)", "Hyper-V Virtual Ethernet Adapter", 6, 0x00, ifOperStatusUp, 6, 10_000_000_000),
		makeMibRow("Loopback Pseudo-Interface 1", "Software Loopback", ifTypeSoftwareLoopback, 0x00, ifOperStatusUp, 0, 1_073_741_824),
	}

	got := filterSelectableAdapters(rows)
	if len(got) != 3 {
		t.Fatalf("expected 3 selectable adapters (WLAN, Meta, vEthernet), got %d: %+v", len(got), got)
	}
	want := map[string]bool{
		"WLAN":                       true,
		"Meta":                       true,
		"vEthernet (Default Switch)": true,
	}
	for _, a := range got {
		if !want[a.Name] {
			t.Fatalf("unexpected adapter in selectable list: %+v", a)
		}
	}
}
