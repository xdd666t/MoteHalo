//go:build !windows

package radar

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/systools/metrics"
)

func ReadActiveAdapterDetail(selectedName string, adapters []metrics.NetworkAdapterInfo) ActiveAdapterDetail {
	name := selectedName
	if name == "" && len(adapters) > 0 {
		name = adapters[0].Name
	}
	if name == "" {
		name = i18n.T("systools.autoAggregate")
	}
	return ActiveAdapterDetail{Name: name}
}

func ReadSystemProxyStatus(adapters []metrics.NetworkAdapterInfo) SystemProxyStatus {
	st := SystemProxyStatus{ActiveTunName: DetectTunAdapterName(adapters)}
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if res, err := process.RunCaptured(ctx, process.CaptureOptions{
			Name:           "scutil-proxy",
			Executable:     "/usr/sbin/scutil",
			Args:           []string{"--proxy"},
			MaxOutputBytes: 16 * 1024,
		}); err == nil && res.ExitCode == 0 {
			st.Enabled, st.Server = parseScutilProxyOutput(string(res.Stdout))
			if st.Enabled {
				return st
			}
		}
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			st.Enabled = true
			st.Server = v
			break
		}
	}
	return st
}

func SetSystemProxyEnabled(_ bool, adapters []metrics.NetworkAdapterInfo) (SystemProxyStatus, error) {
	return ReadSystemProxyStatus(adapters), fmt.Errorf("%s", i18n.T("systools.proxySwitchUnsupported"))
}

func CollectFastTCPRadar() ([]ProcessConnSummary, []metrics.PortEntry) {
	return []ProcessConnSummary{}, []metrics.PortEntry{}
}
