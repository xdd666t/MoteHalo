package infra

// CLIStatusItem 描述受平台插件托管的单个官方 CLI 工具状态、版本对比与安装/升级进度。
type CLIStatusItem struct {
	ID                 string `json:"id"`
	Platform           string `json:"platform"`
	DisplayName        string `json:"displayName"`
	PackageName        string `json:"packageName,omitempty"`
	Description        string `json:"description,omitempty"`
	Available          bool   `json:"available"`
	Compatible         bool   `json:"compatible"`
	CompatReason       string `json:"compatReason,omitempty"`
	State              string `json:"state"`
	Version            string `json:"version,omitempty"`
	LatestVersion      string `json:"latestVersion,omitempty"`
	UpdateAvailable    bool   `json:"updateAvailable,omitempty"`
	MinimumVersion     string `json:"minimumVersion,omitempty"`
	BinaryPath         string `json:"binaryPath,omitempty"`
	ConfiguredPath     string `json:"configuredPath,omitempty"`
	UsesConfiguredPath bool   `json:"usesConfiguredPath,omitempty"`
	CustomPathKey      string `json:"customPathKey,omitempty"`
	Source             string `json:"source,omitempty"`
	UpgradeStrategy    string `json:"upgradeStrategy,omitempty"`
	UpgradeCommand     string `json:"upgradeCommand,omitempty"`
	InstallCommand     string `json:"installCommand,omitempty"`
	ReleaseURL         string `json:"releaseUrl,omitempty"`
	InstallDir         string `json:"installDir,omitempty"`
	CanUpgrade         bool   `json:"canUpgrade,omitempty"`
	CanFallbackManaged bool   `json:"canFallbackManaged,omitempty"`
	Installing         bool   `json:"installing,omitempty"`
	InstallPhase       string `json:"installPhase,omitempty"`
	InstallMethod      string `json:"installMethod,omitempty"`
	TargetVersion      string `json:"targetVersion,omitempty"`
	ReceivedBytes      int64  `json:"receivedBytes,omitempty"`
	TotalBytes         int64  `json:"totalBytes,omitempty"`
	InstallError       string `json:"installError,omitempty"`
	Message            string `json:"message,omitempty"`
	CheckedAtMs        int64  `json:"checkedAtMs,omitempty"`
}

// CLIUpgradeOptions 控制单次 CLI 安装或升级行为。
type CLIUpgradeOptions struct {
	PreferManaged bool `json:"preferManaged,omitempty"`
}
