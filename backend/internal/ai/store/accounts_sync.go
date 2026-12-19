package store

import (
	"strings"

	"motehalo/backend/internal/ai/spi"
)

func keepLocalSyncRuntime(local spi.StoredAccount, incoming spi.UpsertAccountCmd) bool {
	localAt := max(local.CreatedAt, local.LastUsedAt, local.LastSwitchedAt, local.LastRefreshedAt)
	incomingAt := max(incoming.CreatedAt, incoming.LastUsedAt, incoming.LastSwitchedAt, incoming.LastRefreshedAt)
	if localAt > incomingAt && incomingAt > 0 {
		return true
	}
	return local.MetadataUpdatedAt > incomingAt && localAt >= incomingAt && (incomingAt > 0 || local.MetadataUpdatedAt > 0)
}

func hasLegacySyncMetaBackfill(local spi.StoredAccount, incoming spi.UpsertAccountCmd) bool {
	if local.MetadataUpdatedAt != 0 || incoming.MetadataUpdatedAt != 0 {
		return false
	}
	if strings.TrimSpace(local.GroupID) == "" && strings.TrimSpace(incoming.GroupID) != "" {
		return true
	}
	if strings.TrimSpace(local.Notes) == "" && strings.TrimSpace(incoming.Notes) != "" {
		return true
	}
	return len(local.Tags) == 0 && len(incoming.Tags) > 0
}

func shouldApplyIncomingSyncMeta(local spi.StoredAccount, incoming spi.UpsertAccountCmd) bool {
	if incoming.MetadataUpdatedAt > local.MetadataUpdatedAt {
		return true
	}
	return hasLegacySyncMetaBackfill(local, incoming)
}

// KeepLocalSyncAccount is shared by the restore preview and the transactional write.
func KeepLocalSyncAccount(local spi.StoredAccount, incoming spi.UpsertAccountCmd) bool {
	return keepLocalSyncRuntime(local, incoming) && !shouldApplyIncomingSyncMeta(local, incoming)
}

func mergeSyncedStoredAccount(existing spi.StoredAccount, cmd spi.UpsertAccountCmd, now int64) spi.StoredAccount {
	keepRuntime := keepLocalSyncRuntime(existing, cmd)
	var next spi.StoredAccount
	if keepRuntime {
		next = existing
	} else {
		next = mergeExistingStoredAccount(existing, cmd, now)
	}
	switch {
	case cmd.MetadataUpdatedAt > existing.MetadataUpdatedAt:
		next.GroupID = strings.TrimSpace(cmd.GroupID)
		next.Tags = NormalizeTags(cmd.Tags)
		next.Notes = strings.TrimSpace(cmd.Notes)
		next.MetadataUpdatedAt = cmd.MetadataUpdatedAt
	case existing.MetadataUpdatedAt > cmd.MetadataUpdatedAt:
		next.GroupID = existing.GroupID
		next.Tags = append([]string(nil), existing.Tags...)
		next.Notes = existing.Notes
		next.MetadataUpdatedAt = existing.MetadataUpdatedAt
	case keepRuntime && hasLegacySyncMetaBackfill(existing, cmd):
		if strings.TrimSpace(next.GroupID) == "" {
			next.GroupID = strings.TrimSpace(cmd.GroupID)
		}
		if strings.TrimSpace(next.Notes) == "" {
			next.Notes = strings.TrimSpace(cmd.Notes)
		}
		if len(next.Tags) == 0 && len(cmd.Tags) > 0 {
			next.Tags = NormalizeTags(cmd.Tags)
		}
	}
	return next
}
