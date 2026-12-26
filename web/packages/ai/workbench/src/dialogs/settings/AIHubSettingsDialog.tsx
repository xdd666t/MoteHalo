import React, { useEffect, useMemo, useRef, useState } from "react";
import { CalendarCheck2, Link2, Settings2 } from "lucide-react";
import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloButton, MoteHaloDialogFrame, MoteHaloSegmentedTabs, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import "../../locales/zh-CN";
import {
  AITraceKeys,
  getAIPlatformPlugin,
  getAllAIPlatformPlugins,
  type CheckinLogRecord,
  type ClientStatus,
  type GlobalAISettings,
  type PlatformDescriptor,
} from "@motehalo/ai-sdk";
import { SettingsCheckinTab, SettingsGeneralTab, type AutoCheckinDraft } from "./AIHubSettingsTabs";

function readAutoCheckinDraft(settings?: Record<string, unknown>): AutoCheckinDraft {
  const raw = settings?.autoCheckin as Partial<AutoCheckinDraft> | undefined;
  return {
    enabled: Boolean(raw?.enabled),
    startTime: typeof raw?.startTime === "string" && raw.startTime ? raw.startTime : "08:30",
    endTime: typeof raw?.endTime === "string" && raw.endTime ? raw.endTime : "10:30",
  };
}

export interface AIHubSettingsDialogProps {
  readonly open: boolean;
  readonly initialTab?: "general" | "linkage" | "checkin";
  readonly initialCheckinPlatform?: string;
  readonly traceManager?: AppEnvironment["traceManager"];
  readonly settings: GlobalAISettings;
  readonly catalog: readonly PlatformDescriptor[];
  readonly clients: readonly ClientStatus[];
  readonly platformSettingsByPlatform: Readonly<Record<string, Record<string, unknown>>>;
  readonly onClose: () => void;
  readonly onSaveGlobal: (next: GlobalAISettings) => Promise<void>;
  readonly onSavePlatformSettings: (platform: string, next: Record<string, unknown>) => Promise<void>;
  readonly onOpenRefreshStrategy?: () => void;
  readonly onPickClientExe: (label: string) => Promise<string | null>;
  readonly onPickDirectory: (title: string) => Promise<string | null>;
  readonly onCheckinAllPlatform: (platform: string) => Promise<void>;
  readonly onListCheckinLogs: (platform: string) => Promise<readonly CheckinLogRecord[]>;
  readonly onClearCheckinLogs: (platform: string) => Promise<boolean>;
}

export const AIHubSettingsDialog: React.FC<AIHubSettingsDialogProps> = ({
  open,
  initialTab,
  initialCheckinPlatform,
  traceManager,
  settings,
  catalog,
  clients,
  platformSettingsByPlatform,
  onClose,
  onSaveGlobal,
  onSavePlatformSettings,
  onOpenRefreshStrategy,
  onPickClientExe,
  onPickDirectory,
  onCheckinAllPlatform,
  onListCheckinLogs,
  onClearCheckinLogs,
}) => {
  useAppLocale();
  const plugins = getAllAIPlatformPlugins();

  const pathEntries = useMemo(() => {
    const out: { key: string; label: string; platformId: string }[] = [];
    const seen = new Set<string>();
    const orderedIds = catalog.length > 0 ? catalog.map((c) => c.id) : plugins.map((p) => p.id);
    for (const pid of orderedIds) {
      const plugin = getAIPlatformPlugin(pid);
      const desc = catalog.find((c) => c.id === pid);
      const entries = plugin?.clientPathEntries ?? [
        { key: pid, label: plugin?.displayName ?? desc?.displayName ?? pid },
      ];
      for (const e of entries) {
        if (seen.has(e.key)) continue;
        seen.add(e.key);
        out.push({ key: e.key, label: e.label, platformId: pid });
      }
    }
    return out;
  }, [catalog, plugins]);

  const linkagePlugins = useMemo(
    () => plugins.filter((p) => Boolean(p.renderLinkageSettingsSection)),
    [plugins],
  );

  const checkinPlatforms = useMemo(() => {
    const list: { id: string; label: string }[] = [];
    for (const d of catalog) {
      if (!d.supportsCheckin) continue;
      const plugin = getAIPlatformPlugin(d.id);
      list.push({ id: d.id, label: plugin?.checkinTabLabel ?? plugin?.displayName ?? d.displayName });
    }
    return list;
  }, [catalog]);

  const firstCheckinId = checkinPlatforms[0]?.id ?? "";
  const normalizeSettingsTab = (raw: string | undefined): "general" | "linkage" | "checkin" =>
    raw === "linkage" || raw === "checkin" ? raw : "general";

  const [tab, setTabState] = useState<"general" | "linkage" | "checkin">(() =>
    initialTab ?? normalizeSettingsTab(traceManager?.get(AITraceKeys.aiSettingsActiveTab)),
  );
  const [checkinPlatform, setCheckinPlatformState] = useState<string>(firstCheckinId);
  const setTab = (next: "general" | "linkage" | "checkin") => {
    setTabState(next);
    traceManager?.set(AITraceKeys.aiSettingsActiveTab, next);
  };
  const setCheckinPlatform = (next: string) => {
    setCheckinPlatformState(next);
    if (next) traceManager?.set(AITraceKeys.aiSettingsCheckinPlatform, next);
  };
  const [privacyMode, setPrivacyMode] = useState(settings.privacyMode);
  const [paths, setPaths] = useState<Record<string, string>>({});
  const [draftPlatformSettings, setDraftPlatformSettings] = useState<Record<string, Record<string, unknown>>>({});
  const [dirtyPlatforms, setDirtyPlatforms] = useState<Record<string, boolean>>({});
  const [checkinDrafts, setCheckinDrafts] = useState<Record<string, AutoCheckinDraft>>({});
  const [checkinLogs, setCheckinLogs] = useState<readonly CheckinLogRecord[]>([]);
  const [saving, setSaving] = useState(false);
  const saveBusyRef = useRef(false);

  const reloadLogs = async (plat: string = checkinPlatform) => {
    if (!plat) {
      setCheckinLogs([]);
      return;
    }
    try {
      setCheckinLogs(await onListCheckinLogs(plat));
    } catch {
      // ignore
    }
  };

  const wasOpenRef = useRef(false);
  useEffect(() => {
    const justOpened = open && !wasOpenRef.current;
    wasOpenRef.current = open;
    if (!justOpened) return;
    setTabState(initialTab ?? normalizeSettingsTab(traceManager?.get(AITraceKeys.aiSettingsActiveTab)));
    const savedCheckin = traceManager?.get(AITraceKeys.aiSettingsCheckinPlatform)?.trim();
    const targetCheckin =
      initialCheckinPlatform && checkinPlatforms.some((p) => p.id === initialCheckinPlatform)
        ? initialCheckinPlatform
        : savedCheckin && checkinPlatforms.some((p) => p.id === savedCheckin)
          ? savedCheckin
          : firstCheckinId;
    setCheckinPlatformState(targetCheckin);
    setPrivacyMode(settings.privacyMode);
    setPaths({ ...(settings.customClientPaths ?? {}) });
    const nextDrafts: Record<string, Record<string, unknown>> = {};
    for (const [pid, ps] of Object.entries(platformSettingsByPlatform)) nextDrafts[pid] = { ...(ps ?? {}) };
    setDraftPlatformSettings(nextDrafts);
    setDirtyPlatforms({});
    const nextCheckins: Record<string, AutoCheckinDraft> = {};
    for (const cp of checkinPlatforms) nextCheckins[cp.id] = readAutoCheckinDraft(platformSettingsByPlatform[cp.id]);
    setCheckinDrafts(nextCheckins);
    if (targetCheckin) void reloadLogs(targetCheckin);
  }, [open, initialTab, initialCheckinPlatform, settings, platformSettingsByPlatform, firstCheckinId]);

  useEffect(() => {
    if (!open) return;
    if (!checkinPlatform && firstCheckinId) {
      setCheckinPlatform(firstCheckinId);
      void reloadLogs(firstCheckinId);
    }
    setDraftPlatformSettings((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const [pid, ps] of Object.entries(platformSettingsByPlatform)) {
        if (dirtyPlatforms[pid] || !ps) continue;
        if (!prev[pid] || JSON.stringify(prev[pid]) !== JSON.stringify(ps)) {
          next[pid] = { ...ps };
          changed = true;
        }
      }
      return changed ? next : prev;
    });
    setCheckinDrafts((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const cp of checkinPlatforms) {
        if (dirtyPlatforms[cp.id]) continue;
        const ps = platformSettingsByPlatform[cp.id];
        if (!ps) continue;
        const parsed = readAutoCheckinDraft(ps);
        const cur = prev[cp.id];
        if (!cur || cur.enabled !== parsed.enabled || cur.startTime !== parsed.startTime || cur.endTime !== parsed.endTime) {
          next[cp.id] = parsed;
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [open, platformSettingsByPlatform, checkinPlatforms, dirtyPlatforms, checkinPlatform, firstCheckinId]);

  useEffect(() => {
    if (!open || tab !== "checkin" || !checkinPlatform) return;
    void reloadLogs(checkinPlatform);
  }, [open, tab, checkinPlatform]);

  const updatePlatformDraft = (pid: string, next: Record<string, unknown>) => {
    setDraftPlatformSettings((prev) => ({ ...prev, [pid]: next }));
    setDirtyPlatforms((prev) => ({ ...prev, [pid]: true }));
  };

  const updateCheckinDraft = (pid: string, patch: Partial<AutoCheckinDraft>) => {
    setCheckinDrafts((prev) => {
      const cur = prev[pid] ?? { enabled: false, startTime: "08:30", endTime: "10:30" };
      return { ...prev, [pid]: { ...cur, ...patch } };
    });
    setDirtyPlatforms((prev) => ({ ...prev, [pid]: true }));
  };

  const handleSave = async () => {
    if (saveBusyRef.current) return;
    saveBusyRef.current = true;
    setSaving(true);
    try {
      await onSaveGlobal({ ...settings, privacyMode, customClientPaths: paths });
      const changedPids = Object.keys(dirtyPlatforms).filter((k) => dirtyPlatforms[k]);
      for (const pid of changedPids) {
        const base = draftPlatformSettings[pid] ?? platformSettingsByPlatform[pid] ?? {};
        const next: Record<string, unknown> = { ...base };
        if (checkinDrafts[pid]) {
          const cd = checkinDrafts[pid];
          next.autoCheckin = {
            enabled: cd.enabled,
            startTime: cd.startTime.trim() || "08:30",
            endTime: cd.endTime.trim() || "10:30",
          };
        }
        await onSavePlatformSettings(pid, next);
        setDirtyPlatforms((prev) => {
          const updated = { ...prev };
          delete updated[pid];
          return updated;
        });
      }
      onClose();
    } catch (err) {
      showMoteHaloToast(
        err instanceof Error ? err.message : t("aiWorkbench:aiHubSettings.saveFailedToast"),
        { tone: "error" },
      );
    } finally {
      saveBusyRef.current = false;
      setSaving(false);
    }
  };

  return (
    <MoteHaloDialogFrame
      open={open}
      onClose={onClose}
      title={t("aiWorkbench:aiHubSettings.dialogTitle")}
      size="md"
      fixedHeight="580px"
      scrollResetKey={tab}
      testId="aihub-settings-dialog"
      headerExtra={
        <MoteHaloSegmentedTabs
          variant="subtle"
          size="sm"
          value={tab}
          onChange={setTab}
          items={[
            { id: "general", label: t("aiWorkbench:aiHubSettings.tabGeneral"), icon: <Settings2 size={12} /> },
            { id: "linkage", label: t("aiWorkbench:aiHubSettings.tabLinkage"), icon: <Link2 size={12} /> },
            { id: "checkin", label: t("aiWorkbench:aiHubSettings.tabCheckin"), icon: <CalendarCheck2 size={12} /> },
          ]}
        />
      }
      footer={
        <>
          <MoteHaloButton variant="secondary" onClick={onClose}>{t("aiWorkbench:aiHubSettings.cancel")}</MoteHaloButton>
          <MoteHaloButton variant="primary" disabled={saving} data-testid="aihub-settings-save" onClick={() => void handleSave()}>
            {t("aiWorkbench:aiHubSettings.save")}
          </MoteHaloButton>
        </>
      }
    >
      <div className="flex flex-col gap-3.5">
        {tab === "general" && (
          <SettingsGeneralTab
            privacyMode={privacyMode}
            paths={paths}
            pathEntries={pathEntries}
            clients={clients}
            onChangePrivacyMode={setPrivacyMode}
            onChangePath={(key, val) => setPaths((prev) => ({ ...prev, [key]: val }))}
            onPickClientExe={onPickClientExe}
            onOpenRefreshStrategy={onOpenRefreshStrategy}
          />
        )}

        {tab === "linkage" && (
          <div className="flex flex-col gap-3.5">
            {linkagePlugins.length === 0 ? (
              <div className="py-10 text-center text-xs" style={{ color: "var(--motehalo-text-tertiary)" }}>
                {t("aiWorkbench:aiHubSettings.noLinkageItems")}
              </div>
            ) : (
              linkagePlugins.map((p) => (
                <React.Fragment key={p.id}>
                  {p.renderLinkageSettingsSection?.({
                    platform: p.id,
                    settings: draftPlatformSettings[p.id] ?? platformSettingsByPlatform[p.id] ?? {},
                    onChange: (next) => updatePlatformDraft(p.id, next as Record<string, unknown>),
                    onPickClientExe,
                    onPickDirectory,
                  })}
                </React.Fragment>
              ))
            )}
          </div>
        )}

        {tab === "checkin" && (
          <SettingsCheckinTab
            checkinPlatforms={checkinPlatforms}
            checkinPlatform={checkinPlatform}
            checkinDrafts={checkinDrafts}
            checkinLogs={checkinLogs}
            onSelectPlatform={setCheckinPlatform}
            onUpdateCheckinDraft={updateCheckinDraft}
            onCheckinAll={(pid) => void onCheckinAllPlatform(pid).then(() => reloadLogs(pid))}
            onClearLogs={(pid) => void onClearCheckinLogs(pid).then(() => reloadLogs(pid))}
          />
        )}
      </div>
    </MoteHaloDialogFrame>
  );
};
