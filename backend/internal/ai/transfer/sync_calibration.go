package transfer

import (
	"strings"

	"motehalo/backend/internal/ai/spi"
)

func filterCalibrationBundleByPlatforms(b spi.PortableCalibrationBundle, allow map[string]bool) spi.PortableCalibrationBundle {
	if len(allow) == 0 {
		return b
	}
	var out spi.PortableCalibrationBundle
	for _, m := range b.Memories {
		if allow[strings.ToLower(strings.TrimSpace(m.Platform))] {
			out.Memories = append(out.Memories, m)
		}
	}
	for _, d := range b.DeviceLedgers {
		if allow[strings.ToLower(strings.TrimSpace(d.Platform))] {
			out.DeviceLedgers = append(out.DeviceLedgers, d)
		}
	}
	for _, h := range b.WeeklyHistory {
		if allow[strings.ToLower(strings.TrimSpace(h.Platform))] {
			out.WeeklyHistory = append(out.WeeklyHistory, h)
		}
	}
	for _, sh := range b.OfficialShifts {
		if allow[strings.ToLower(strings.TrimSpace(sh.Platform))] {
			out.OfficialShifts = append(out.OfficialShifts, sh)
		}
	}
	return out
}

func (s *Service) importUsageCalibrationBundle(bundle spi.PortableCalibrationBundle, mode string, touched map[string]bool) {
	isEmpty := len(bundle.Memories) == 0 && len(bundle.DeviceLedgers) == 0 && len(bundle.WeeklyHistory) == 0 && len(bundle.OfficialShifts) == 0
	if s.host == nil || (isEmpty && mode != "replace") {
		return
	}
	byPlat := make(map[string]*spi.PortableCalibrationBundle)
	getPlat := func(raw string) *spi.PortableCalibrationBundle {
		pl := strings.ToLower(strings.TrimSpace(raw))
		if pl == "" {
			return nil
		}
		if b, ok := byPlat[pl]; ok {
			return b
		}
		nb := &spi.PortableCalibrationBundle{}
		byPlat[pl] = nb
		return nb
	}
	for _, it := range bundle.Memories {
		if b := getPlat(it.Platform); b != nil {
			b.Memories = append(b.Memories, it)
		}
	}
	for _, it := range bundle.DeviceLedgers {
		if b := getPlat(it.Platform); b != nil {
			b.DeviceLedgers = append(b.DeviceLedgers, it)
		}
	}
	for _, it := range bundle.WeeklyHistory {
		if b := getPlat(it.Platform); b != nil {
			b.WeeklyHistory = append(b.WeeklyHistory, it)
		}
	}
	for _, it := range bundle.OfficialShifts {
		if b := getPlat(it.Platform); b != nil {
			b.OfficialShifts = append(b.OfficialShifts, it)
		}
	}
	for _, plug := range s.host.AllPlugins() {
		cc := spi.ResolveCapabilities(plug).Usage.Calibration
		ok := cc != nil
		if !ok {
			continue
		}
		pid := strings.ToLower(strings.TrimSpace(plug.Descriptor().ID))
		pb := byPlat[pid]
		if pb == nil && mode != "replace" {
			continue
		}
		var arg spi.PortableCalibrationBundle
		if pb != nil {
			arg = *pb
		}
		if applied := cc.ImportUsageCalibrationBundle(arg, mode); applied > 0 && touched != nil {
			touched[pid] = true
		}
	}
}
