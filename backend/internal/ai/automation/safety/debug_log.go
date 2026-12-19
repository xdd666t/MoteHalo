package safety

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
)

const (
	AutoSwitchDebugLogFileName = "ai-autoswitch-debug.jsonl"
	autoSwitchDebugLogMaxBytes = 10 * 1024 * 1024 // 10 MB 单文件轮转上限
)

// AutoSwitchDebugRecord 是自动切号排障日志的单条结构化 JSONL 记录（严禁包含凭据或敏感密钥）。
type AutoSwitchDebugRecord struct {
	OperationID   string `json:"operationId,omitempty"`
	DurationMs    int64  `json:"durationMs,omitempty"`
	Ts            string `json:"ts"`
	TsMs          int64  `json:"tsMs"`
	Platform      string `json:"platform"`
	Event         string `json:"event"` // evaluate | signal_verify | turn_defer | turn_release | turn_timeout | candidate_verify_ok | candidate_verify_fail | switch_start | switch_ok | switch_fail | post_reconcile_ok | post_reconcile_bounce | storm_tripped | blocked_cooldown | blocked_storm | guard_reset
	ActiveID      string `json:"activeId,omitempty"`
	ActiveLabel   string `json:"activeLabel,omitempty"`
	TargetID      string `json:"targetId,omitempty"`
	TargetLabel   string `json:"targetLabel,omitempty"`
	ExecutionMode string `json:"executionMode,omitempty"`
	GUIRunning    *bool  `json:"guiRunning,omitempty"`
	Restarted     *bool  `json:"restarted,omitempty"`
	Urgent        bool   `json:"urgent,omitempty"`
	StormLevel    int    `json:"stormLevel,omitempty"`
	CooldownSec   int    `json:"cooldownSec,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Error         string `json:"error,omitempty"`
}

// ResolveAutoSwitchDebugLogPath 返回自动切号排障日志的绝对路径。
func ResolveAutoSwitchDebugLogPath(paths foundation.AppPaths) string {
	dir := strings.TrimSpace(paths.LogsDir)
	if dir == "" && strings.TrimSpace(paths.DataDir) != "" {
		dir = filepath.Join(strings.TrimSpace(paths.DataDir), "logs")
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, AutoSwitchDebugLogFileName)
}

// AutoSwitchDebugLogger 按需将自动切号全链路决策与重启事件写入 10MB 自动轮转的 JSONL 文件（默认关闭零 I/O）。
type AutoSwitchDebugLogger struct {
	mu       sync.Mutex
	logPath  string
	maxBytes int64
}

func NewAutoSwitchDebugLogger(paths foundation.AppPaths) *AutoSwitchDebugLogger {
	return NewAutoSwitchDebugLoggerWithPath(ResolveAutoSwitchDebugLogPath(paths))
}

func NewAutoSwitchDebugLoggerWithPath(logPath string) *AutoSwitchDebugLogger {
	return &AutoSwitchDebugLogger{
		logPath:  strings.TrimSpace(logPath),
		maxBytes: autoSwitchDebugLogMaxBytes,
	}
}

func (l *AutoSwitchDebugLogger) LogPath() string {
	if l == nil {
		return ""
	}
	return l.logPath
}

func (l *AutoSwitchDebugLogger) Emit(enabled bool, rec AutoSwitchDebugRecord) {
	if l == nil || !enabled || l.logPath == "" {
		return
	}
	if rec.TsMs <= 0 {
		rec.TsMs = time.Now().UnixMilli()
	}
	rec.Ts = time.UnixMilli(rec.TsMs).Format("2006-01-02T15:04:05.000Z07:00")
	rec.TargetLabel = ""
	rec.ActiveID = logging.RedactSecrets(rec.ActiveID)
	rec.TargetID = logging.RedactSecrets(rec.TargetID)
	rec.Reason = logging.RedactSecrets(strings.TrimSpace(rec.Reason))
	rec.Detail = logging.RedactSecrets(strings.TrimSpace(rec.Detail))
	rec.Error = logging.RedactSecrets(strings.TrimSpace(rec.Error))

	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')

	maxBytes := l.maxBytes
	if maxBytes <= 0 {
		maxBytes = autoSwitchDebugLogMaxBytes
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.logPath), 0o755); err != nil {
		return
	}
	if fi, statErr := os.Stat(l.logPath); statErr == nil && fi.Size() >= maxBytes {
		backup := strings.TrimSuffix(l.logPath, ".jsonl") + ".1.jsonl"
		_ = os.Remove(backup)
		_ = os.Rename(l.logPath, backup)
	}
	f, err := os.OpenFile(l.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()
}
