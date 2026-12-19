package settings

import "motehalo/backend/internal/core/persistence"

// BuildOfflineDecryptorHTML 生成零 CDN、双击 file:// 即可脱机运行的单文件 AES-256-GCM 备份解密器。
func BuildOfflineDecryptorHTML(embeddedEnvelopeJSON string) string {
	return persistence.BuildOfflineDecryptorHTML(embeddedEnvelopeJSON)
}
