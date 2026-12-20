package schema

import (
	"database/sql"
	"fmt"

	"motehalo/backend/internal/core/i18n"
)

func coreTableDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ai_accounts (
			id TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			identity TEXT NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			partition_key TEXT NOT NULL DEFAULT '',
			group_id TEXT NOT NULL DEFAULT '',
			tags_json TEXT NOT NULL DEFAULT '[]',
			notes TEXT NOT NULL DEFAULT '',
			priority INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'active',
			requires_reauth INTEGER NOT NULL DEFAULT 0,
			reauth_reason TEXT NOT NULL DEFAULT '',
			quota_error TEXT NOT NULL DEFAULT '',
			credentials_sealed TEXT NOT NULL DEFAULT '',
			payload_json TEXT NOT NULL DEFAULT '{}',
			quota_json TEXT NOT NULL DEFAULT 'null',
			created_at INTEGER NOT NULL,
			last_used_at INTEGER NOT NULL,
			last_switched_at INTEGER NOT NULL DEFAULT 0,
			last_refreshed_at INTEGER NOT NULL DEFAULT 0,
			metadata_updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_accounts_platform_prio ON ai_accounts(platform, priority, created_at);`,
		`CREATE TABLE IF NOT EXISTS ai_active_accounts (platform TEXT PRIMARY KEY, account_id TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_platform_settings (platform TEXT PRIMARY KEY, settings_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_groups (id TEXT PRIMARY KEY, platform TEXT NOT NULL, name TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_groups_platform ON ai_groups(platform, sort_order);`,
		`CREATE TABLE IF NOT EXISTS ai_tags (id TEXT PRIMARY KEY, platform TEXT NOT NULL, name TEXT NOT NULL, sort_order INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_tags_platform ON ai_tags(platform, sort_order);`,
		`CREATE TABLE IF NOT EXISTS ai_recycle_bin (
			recycle_id TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			account_id TEXT NOT NULL,
			label TEXT NOT NULL,
			plan_label TEXT NOT NULL DEFAULT '',
			account_snapshot_json TEXT NOT NULL,
			deleted_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_recycle_platform ON ai_recycle_bin(platform, deleted_at DESC);`,
		`CREATE TABLE IF NOT EXISTS ai_account_risk_events (
			id TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			account_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			reason_code TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			raw_detail TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT 'auto',
			note TEXT NOT NULL DEFAULT '',
			occurred_at INTEGER NOT NULL,
			last_observed_at INTEGER NOT NULL DEFAULT 0,
			resolved_at INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_risk_events_acct ON ai_account_risk_events(platform, account_id, occurred_at DESC);`,
	}
}

func infraTableDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ai_instances (
			id TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			name TEXT NOT NULL,
			bind_account_id TEXT NOT NULL DEFAULT '',
			profile_dir TEXT NOT NULL,
			config_json TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_instances_platform ON ai_instances(platform, created_at);`,
		`CREATE TABLE IF NOT EXISTS ai_proxies (id TEXT PRIMARY KEY, name TEXT NOT NULL, profile_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_proxy_bindings (scope_key TEXT PRIMARY KEY, config_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_fingerprints (id TEXT PRIMARY KEY, name TEXT NOT NULL, profile_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_fingerprint_bindings (account_key TEXT PRIMARY KEY, fingerprint_id TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_local_switch_guard (platform TEXT PRIMARY KEY, state TEXT NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_switch_history (
			id TEXT PRIMARY KEY,
			platform TEXT NOT NULL,
			account_id TEXT NOT NULL,
			account_label TEXT NOT NULL,
			trigger_kind TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			written_target TEXT NOT NULL DEFAULT '',
			snapshot_id TEXT NOT NULL DEFAULT '',
			snapshot_sealed TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_switch_history_platform ON ai_switch_history(platform, created_at DESC);`,
	}
}

func automationAndUsageTableDDL() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ai_checkin_logs (id TEXT PRIMARY KEY, platform TEXT NOT NULL, record_json TEXT NOT NULL, created_at INTEGER NOT NULL);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_checkin_logs_platform ON ai_checkin_logs(platform, created_at DESC);`,
		`CREATE TABLE IF NOT EXISTS ai_checkin_schedules (platform TEXT PRIMARY KEY, schedule_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_wakeup_tasks (id TEXT PRIMARY KEY, platform TEXT NOT NULL, task_json TEXT NOT NULL, created_at INTEGER NOT NULL);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_wakeup_tasks_platform ON ai_wakeup_tasks(platform, created_at);`,
		`CREATE TABLE IF NOT EXISTS ai_wakeup_history (id TEXT PRIMARY KEY, task_id TEXT NOT NULL, platform TEXT NOT NULL, entry_json TEXT NOT NULL, executed_at INTEGER NOT NULL);`,
		`CREATE INDEX IF NOT EXISTS idx_ai_wakeup_history_platform ON ai_wakeup_history(platform, executed_at DESC);`,
		`CREATE TABLE IF NOT EXISTS ai_account_usage_prefs (platform TEXT NOT NULL, account_key TEXT NOT NULL, pref_json TEXT NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY (platform, account_key));`,
		`CREATE INDEX IF NOT EXISTS idx_ai_usage_prefs_platform ON ai_account_usage_prefs(platform);`,
		`CREATE TABLE IF NOT EXISTS ai_usage_recovery_state (platform TEXT PRIMARY KEY, state_json TEXT NOT NULL, updated_at INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS ai_usage_manual_attributions (platform TEXT NOT NULL, conversation_id TEXT NOT NULL, account_key TEXT NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY (platform, conversation_id));`,
		`CREATE INDEX IF NOT EXISTS idx_ai_usage_manual_attr_platform ON ai_usage_manual_attributions(platform);`,
	}
}

// InitSchema 初始化 AI 微内核 SQLite 表与索引并补齐存量数据库的字段。
func InitSchema(db *sql.DB) error {
	var stmts []string
	stmts = append(stmts, coreTableDDL()...)
	stmts = append(stmts, infraTableDDL()...)
	stmts = append(stmts, automationAndUsageTableDDL()...)
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("%s", i18n.T("ai.store.initSchemaErr", i18n.Vars{"err": err}))
		}
	}
	var metadataColumn int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('ai_accounts') WHERE name = 'metadata_updated_at'`).Scan(&metadataColumn); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.store.checkAccountsTableErr", i18n.Vars{"err": err}))
	}
	if metadataColumn == 0 {
		if _, err := db.Exec(`ALTER TABLE ai_accounts ADD COLUMN metadata_updated_at INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("%s", i18n.T("ai.store.migrateAccountsTableErr", i18n.Vars{"err": err}))
		}
	}
	var outcomeCol int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('ai_switch_history') WHERE name='outcome'`).Scan(&outcomeCol); err != nil {
		return err
	}
	if outcomeCol == 0 {
		if _, err := db.Exec(`ALTER TABLE ai_switch_history ADD COLUMN outcome TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	var historyReasonCol int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('ai_switch_history') WHERE name = 'reason'`).Scan(&historyReasonCol); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.store.checkHistoryTableErr", i18n.Vars{"err": err}))
	}
	if historyReasonCol == 0 {
		if _, err := db.Exec(`ALTER TABLE ai_switch_history ADD COLUMN reason TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("%s", i18n.T("ai.store.migrateHistoryTableErr", i18n.Vars{"err": err}))
		}
	}
	return nil
}
