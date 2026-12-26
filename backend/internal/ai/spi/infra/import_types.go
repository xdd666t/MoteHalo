package infra

// ImportPlatformPreview 描述预览/提交结果中的单平台账号汇总。
type ImportPlatformPreview struct {
	Platform   string   `json:"platform"`
	Label      string   `json:"label"`
	Count      int      `json:"count"`
	NewCount   int      `json:"newCount"`
	MergeCount int      `json:"mergeCount"`
	Samples    []string `json:"samples,omitempty"`
}

// ImportSkippedPlatform 描述被跳过平台的统计信息。
type ImportSkippedPlatform struct {
	Platform string `json:"platform"`
	Count    int    `json:"count"`
	Reason   string `json:"reason"`
}

// ImportFailureSample 描述导入提交阶段被跳过或写入失败的脱敏摘要样本。
type ImportFailureSample struct {
	Platform string `json:"platform,omitempty"`
	Label    string `json:"label,omitempty"`
	Reason   string `json:"reason"`
}

// ImportPreviewResult 描述多文件/文本导入预览结果。
type ImportPreviewResult struct {
	PreviewID        string                  `json:"previewId"`
	DetectedFormat   string                  `json:"detectedFormat"`
	SourceLabel      string                  `json:"sourceLabel"`
	ExportedAt       string                  `json:"exportedAt,omitempty"`
	Encrypted        bool                    `json:"encrypted"`
	NeedsPassphrase  bool                    `json:"needsPassphrase"`
	TotalAccounts    int                     `json:"totalAccounts"`
	GroupCount       int                     `json:"groupCount"`
	Platforms        []ImportPlatformPreview `json:"platforms"`
	SkippedPlatforms []ImportSkippedPlatform `json:"skippedPlatforms,omitempty"`
	Warnings         []string                `json:"warnings,omitempty"`
}

// ImportCommitInput 描述确认导入提交参数。
type ImportCommitInput struct {
	PreviewID    string   `json:"previewId"`
	Platforms    []string `json:"platforms,omitempty"`
	ImportGroups bool     `json:"importGroups"`
	RefreshAfter bool     `json:"refreshAfter"`
}
