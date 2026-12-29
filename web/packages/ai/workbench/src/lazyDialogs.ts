import React from "react";

export const AccountDetailDialog = React.lazy(() => import("./dialogs/account/AccountDetailDialog").then((m) => ({ default: m.AccountDetailDialog })));
export const AccountLaunchDialog = React.lazy(() => import("./dialogs/account/AccountLaunchDialog").then((m) => ({ default: m.AccountLaunchDialog })));
export const AccountMetaDialog = React.lazy(() => import("./dialogs/account/AccountMetaDialog").then((m) => ({ default: m.AccountMetaDialog })));
export const AIHubSettingsDialog = React.lazy(() => import("./dialogs/settings/AIHubSettingsDialog").then((m) => ({ default: m.AIHubSettingsDialog })));
export const BackupExportDialog = React.lazy(() => import("./dialogs/import-export/BackupExportDialog").then((m) => ({ default: m.BackupExportDialog })));
export const CLIManagerDialog = React.lazy(() => import("./dialogs/cli/CLIManagerDialog").then((m) => ({ default: m.CLIManagerDialog })));
export const FingerprintVaultDialog = React.lazy(() => import("./dialogs/infra/FingerprintVaultDialog").then((m) => ({ default: m.FingerprintVaultDialog })));
export const GroupTagManagerDialog = React.lazy(() => import("./dialogs/account/GroupTagManagerDialog").then((m) => ({ default: m.GroupTagManagerDialog })));
export const ImportWizardDialog = React.lazy(() => import("./dialogs/import-export/ImportWizardDialog").then((m) => ({ default: m.ImportWizardDialog })));
export const InstanceEditorDialog = React.lazy(() => import("./dialogs/infra/InstanceEditorDialog").then((m) => ({ default: m.InstanceEditorDialog })));
export const LocalUsageScanDialog = React.lazy(() => import("./dialogs/settings/LocalUsageScanDialog").then((m) => ({ default: m.LocalUsageScanDialog })));
export const ProxyPoolDialog = React.lazy(() => import("./dialogs/infra/ProxyPoolDialog").then((m) => ({ default: m.ProxyPoolDialog })));
export const QuotaRefreshStrategyDialog = React.lazy(() => import("./dialogs/settings/QuotaRefreshStrategyDialog").then((m) => ({ default: m.QuotaRefreshStrategyDialog })));
export const RecycleBinDialog = React.lazy(() => import("./dialogs/account/RecycleBinDialog").then((m) => ({ default: m.RecycleBinDialog })));
export const SwitchHistoryDialog = React.lazy(() => import("./dialogs/account/SwitchHistoryDialog").then((m) => ({ default: m.SwitchHistoryDialog })));
