package metrics

// NetworkAdapterInfo 描述本机单个网络接口摘要，供前端选择监听网卡。
type NetworkAdapterInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Up          bool   `json:"up"`
	Physical    bool   `json:"physical"`
	SpeedMbps   uint64 `json:"speedMbps"`
}

// PortEntry 描述本机监听或绑定中的 TCP/UDP 端口条目。
type PortEntry struct {
	Protocol    string `json:"protocol"`
	LocalAddr   string `json:"localAddr"`
	Port        int    `json:"port"`
	State       string `json:"state"`
	PID         int    `json:"pid"`
	ProcessName string `json:"processName"`
	MemoryKB    int64  `json:"memoryKb"`
	Protected   bool   `json:"protected"`
}
