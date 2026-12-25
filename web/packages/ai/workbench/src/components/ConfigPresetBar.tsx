import React, { useEffect, useRef, useState } from "react";
import { Check, Plus, Save, Settings2, Trash2 } from "lucide-react";
import type { AIConfigPreset } from "@motehalo/ai-sdk";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface ConfigPresetBarProps {
  readonly presets: readonly AIConfigPreset[];
  readonly activePresetId: string;
  readonly isDirty: boolean;
  readonly onSelectPreset: (presetId: string) => void;
  readonly onSavePreset: (name: string, overwriteId?: string) => void;
  readonly onDeletePreset?: (presetId: string) => void;
}

export const ConfigPresetBar: React.FC<ConfigPresetBarProps> = ({
  presets,
  activePresetId,
  isDirty,
  onSelectPreset,
  onSavePreset,
  onDeletePreset,
}) => {
  useAppLocale();
  const [creating, setCreating] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [managing, setManaging] = useState(false);
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (creating) {
      inputRef.current?.focus();
    }
  }, [creating]);

  useEffect(() => {
    if (presets.length === 0) {
      if (managing) setManaging(false);
      if (pendingDeleteId) setPendingDeleteId(null);
      return;
    }
    if (pendingDeleteId && !presets.some((p) => p.id === pendingDeleteId)) {
      setPendingDeleteId(null);
    }
  }, [presets, managing, pendingDeleteId]);

  const activePreset = activePresetId ? presets.find((p) => p.id === activePresetId) : undefined;
  const pendingDeletePreset = pendingDeleteId ? presets.find((p) => p.id === pendingDeleteId) : undefined;
  const canManage = Boolean(onDeletePreset && presets.length > 0);

  const submitNew = () => {
    const clean = draftName.trim();
    if (!clean) return;
    onSavePreset(clean);
    setDraftName("");
    setCreating(false);
  };

  const enterManage = () => {
    setCreating(false);
    setDraftName("");
    setPendingDeleteId(null);
    setManaging(true);
  };

  const exitManage = () => {
    setManaging(false);
    setPendingDeleteId(null);
  };

  const confirmDelete = () => {
    if (!pendingDeletePreset || !onDeletePreset) return;
    onDeletePreset(pendingDeletePreset.id);
    setPendingDeleteId(null);
  };

  return (
    <div className="flex flex-col gap-1.5" data-testid="config-preset-bar">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-semibold" style={{ color: "var(--motehalo-text-secondary)" }}>
          {managing ? t("aiWorkbench:filter.presetManagingTitle") : t("aiWorkbench:filter.presetTitle")}
        </span>
        <div className="flex shrink-0 items-center gap-1.5">
          {managing ? (
            <button
              type="button"
              data-testid="config-preset-manage-done"
              onClick={exitManage}
              className="motehalo-focus-ring inline-flex h-5 items-center gap-1 rounded-[6px] px-2 text-[10px] font-semibold cursor-pointer transition-opacity hover:opacity-90"
              style={{ backgroundColor: "var(--motehalo-accent)", color: "#fff" }}
            >
              <Check size={10} />
              <span>{t("aiWorkbench:filter.presetExitManage")}</span>
            </button>
          ) : (
            <>
              {activePreset && isDirty && (
                <button
                  type="button"
                  data-testid="config-preset-save-current"
                  onClick={() => onSavePreset(activePreset.name, activePreset.id)}
                  className="motehalo-focus-ring inline-flex h-5 items-center gap-1 rounded-[6px] px-2 text-[10px] font-semibold cursor-pointer transition-opacity hover:opacity-90"
                  style={{ backgroundColor: "var(--motehalo-accent)", color: "#fff" }}
                >
                  <Save size={10} />
                  <span>{t("aiWorkbench:filter.presetSave")}</span>
                </button>
              )}
              {canManage && (
                <button
                  type="button"
                  data-testid="config-preset-manage-trigger"
                  onClick={enterManage}
                  className="motehalo-focus-ring inline-flex h-5 items-center gap-0.5 rounded-[6px] px-1.5 text-[10px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                  style={{ color: "var(--motehalo-text-secondary)", border: "1px solid var(--motehalo-border)" }}
                >
                  <Settings2 size={10} />
                  <span>{t("aiWorkbench:filter.presetManage")}</span>
                </button>
              )}
              <button
                type="button"
                data-testid="config-preset-new-trigger"
                onClick={() => {
                  setCreating((v) => !v);
                  setDraftName("");
                }}
                className="motehalo-focus-ring inline-flex h-5 items-center gap-0.5 rounded-[6px] px-1.5 text-[10px] font-medium cursor-pointer transition-colors hover:bg-[var(--motehalo-surface-subtle)]"
                style={{ color: "var(--motehalo-accent-text)", border: "1px solid var(--motehalo-border)" }}
              >
                <Plus size={10} />
                <span>{t("aiWorkbench:filter.presetSaveAs")}</span>
              </button>
            </>
          )}
        </div>
      </div>

      <div
        role="tablist"
        aria-label={t("aiWorkbench:filter.presetTabsAria")}
        data-testid="config-preset-tabs"
        className="flex flex-wrap items-center gap-1"
      >
        <button
          type="button"
          role="tab"
          aria-selected={!activePresetId}
          disabled={managing}
          title={managing ? t("aiWorkbench:filter.presetDefaultLocked") : undefined}
          data-testid="config-preset-tab-default"
          onClick={() => {
            if (!managing) onSelectPreset("");
          }}
          className={`motehalo-focus-ring inline-flex h-6 items-center rounded-[7px] px-2 text-[11px] font-medium transition-colors ${
            managing ? "cursor-not-allowed opacity-50" : "cursor-pointer"
          }`}
          style={{
            backgroundColor: !activePresetId ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
            color: !activePresetId ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
            border: !activePresetId ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
          }}
        >
          {t("aiWorkbench:filter.presetDefault")}
        </button>

        {presets.map((p) => {
          const active = activePresetId === p.id;
          const confirming = pendingDeleteId === p.id;
          if (!managing) {
            return (
              <button
                key={p.id}
                type="button"
                role="tab"
                aria-selected={active}
                data-testid={`config-preset-tab-${p.id}`}
                onClick={() => onSelectPreset(p.id)}
                className="motehalo-focus-ring inline-flex h-6 max-w-[132px] items-center gap-1 rounded-[7px] px-2 text-[11px] font-medium cursor-pointer transition-colors"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface-subtle)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                <span className="truncate">{p.name}</span>
                {active && isDirty && (
                  <span
                    data-testid={`config-preset-dirty-${p.id}`}
                    title={t("aiWorkbench:filter.presetDirtyTitle")}
                    className="h-1.5 w-1.5 shrink-0 rounded-full"
                    style={{ backgroundColor: "var(--motehalo-warning)" }}
                  />
                )}
              </button>
            );
          }

          return (
            <div
              key={p.id}
              data-testid={`config-preset-manage-item-${p.id}`}
              className="inline-flex h-6 max-w-[144px] items-center gap-1 rounded-[7px] pl-2 pr-1 text-[11px] font-medium transition-colors"
              style={{
                backgroundColor: confirming ? "var(--motehalo-danger-soft)" : "var(--motehalo-surface-subtle)",
                color: confirming ? "var(--motehalo-danger)" : "var(--motehalo-text-primary)",
                border: confirming ? "1px solid var(--motehalo-danger)" : "1px dashed var(--motehalo-border)",
              }}
            >
              <span className="truncate">{p.name}</span>
              {onDeletePreset && (
                <button
                  type="button"
                  data-testid={`config-preset-delete-${p.id}`}
                  title={t("aiWorkbench:filter.presetDeleteAria", { name: p.name })}
                  aria-label={t("aiWorkbench:filter.presetDeleteAria", { name: p.name })}
                  onClick={() => setPendingDeleteId(p.id)}
                  className="motehalo-focus-ring inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] cursor-pointer transition-colors hover:bg-[var(--motehalo-danger-soft)]"
                  style={{ color: "var(--motehalo-danger)" }}
                >
                  <Trash2 size={10} />
                </button>
              )}
            </div>
          );
        })}
      </div>

      {managing && pendingDeletePreset && (
        <div
          data-testid="config-preset-delete-confirm-bar"
          className="flex items-center justify-between gap-2 rounded-[8px] px-2.5 py-1.5 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-danger-soft)",
            border: "1px solid var(--motehalo-danger)",
            color: "var(--motehalo-danger)",
          }}
        >
          <span className="min-w-0 truncate font-medium">{t("aiWorkbench:filter.presetDeleteConfirmText", { name: pendingDeletePreset.name })}</span>
          <div className="flex shrink-0 items-center gap-1">
            <button
              type="button"
              data-testid="config-preset-delete-confirm"
              onClick={confirmDelete}
              className="motehalo-focus-ring h-6 rounded-[6px] px-2 text-[10px] font-semibold cursor-pointer transition-opacity hover:opacity-90"
              style={{ backgroundColor: "var(--motehalo-danger)", color: "#fff" }}
            >
              {t("aiWorkbench:filter.presetDeleteConfirmBtn")}
            </button>
            <button
              type="button"
              data-testid="config-preset-delete-cancel"
              onClick={() => setPendingDeleteId(null)}
              className="motehalo-focus-ring h-6 rounded-[6px] px-2 text-[10px] font-medium cursor-pointer"
              style={{
                backgroundColor: "var(--motehalo-surface)",
                color: "var(--motehalo-text-secondary)",
                border: "1px solid var(--motehalo-border)",
              }}
            >
              {t("aiWorkbench:common.cancel")}
            </button>
          </div>
        </div>
      )}

      {!managing && creating && (
        <div className="flex items-center gap-1.5 pt-0.5">
          <input
            ref={inputRef}
            type="text"
            data-testid="config-preset-name-input"
            value={draftName}
            maxLength={24}
            placeholder={t("aiWorkbench:filter.presetNamePlaceholder")}
            onChange={(e) => setDraftName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                submitNew();
              } else if (e.key === "Escape") {
                e.stopPropagation();
                setCreating(false);
                setDraftName("");
              }
            }}
            className="h-7 min-w-0 flex-1 rounded-[7px] px-2 text-[11px] outline-none"
            style={{
              backgroundColor: "var(--motehalo-surface-subtle)",
              color: "var(--motehalo-text-primary)",
              border: "1px solid var(--motehalo-accent)",
            }}
          />
          <button
            type="button"
            data-testid="config-preset-save-confirm"
            disabled={!draftName.trim()}
            onClick={submitNew}
            className="h-7 shrink-0 rounded-[7px] px-2.5 text-[11px] font-semibold cursor-pointer disabled:opacity-45"
            style={{ backgroundColor: "var(--motehalo-accent)", color: "#fff" }}
          >
            {t("aiWorkbench:common.save")}
          </button>
          <button
            type="button"
            onClick={() => {
              setCreating(false);
              setDraftName("");
            }}
            className="h-7 shrink-0 rounded-[7px] px-2 text-[11px] cursor-pointer"
            style={{ color: "var(--motehalo-text-tertiary)", border: "1px solid var(--motehalo-border)" }}
          >
            {t("aiWorkbench:common.cancel")}
          </button>
        </div>
      )}
    </div>
  );
};
