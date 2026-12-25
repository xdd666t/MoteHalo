import React, { useMemo, useState } from "react";
import { Check, Plus, Tags } from "lucide-react";
import { MoteHaloButton, MoteHaloInput } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";

export interface TagSelectorProps {
  readonly availableTags: readonly string[];
  readonly selectedTags: readonly string[];
  readonly onChangeSelected: (next: string[]) => void;
  readonly onCreateTag?: (name: string) => Promise<string | null>;
  readonly onOpenTagManager?: () => void;
  readonly allowCreate?: boolean;
  readonly compact?: boolean;
  readonly disabled?: boolean;
  readonly emptyHint?: string;
  readonly placeholder?: string;
  readonly testIdPrefix?: string;
}

function normalizeClientTag(raw: string): string {
  return raw.trim().replace(/^#+/, "").trim();
}

export const TagSelector: React.FC<TagSelectorProps> = ({
  availableTags,
  selectedTags,
  onChangeSelected,
  onCreateTag,
  onOpenTagManager,
  allowCreate = true,
  compact = false,
  disabled = false,
  emptyHint,
  placeholder,
  testIdPrefix = "tag-selector",
}) => {
  useAppLocale();
  const resolvedEmptyHint = emptyHint ?? t("aiWorkbench:filter.selectorEmptyDefault");
  const resolvedPlaceholder = placeholder ?? t("aiWorkbench:filter.selectorPlaceholderDefault");
  const [draft, setDraft] = useState("");
  const [creating, setCreating] = useState(false);

  const allOptions = useMemo(() => {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const raw of [...availableTags, ...selectedTags]) {
      const clean = normalizeClientTag(raw);
      if (!clean) continue;
      const lower = clean.toLowerCase();
      if (seen.has(lower)) continue;
      seen.add(lower);
      out.push(clean);
    }
    return out;
  }, [availableTags, selectedTags]);

  const selectedLowerSet = useMemo(
    () => new Set(selectedTags.map((t) => normalizeClientTag(t).toLowerCase()).filter(Boolean)),
    [selectedTags],
  );

  const toggleTag = (tag: string) => {
    if (disabled) return;
    const lower = tag.toLowerCase();
    if (selectedLowerSet.has(lower)) {
      onChangeSelected(selectedTags.filter((t) => normalizeClientTag(t).toLowerCase() !== lower));
    } else {
      onChangeSelected([...selectedTags, tag]);
    }
  };

  const handleCreate = async () => {
    if (disabled || creating) return;
    const clean = normalizeClientTag(draft);
    if (!clean) return;
    const existing = allOptions.find((t) => t.toLowerCase() === clean.toLowerCase());
    if (existing) {
      if (!selectedLowerSet.has(existing.toLowerCase())) {
        onChangeSelected([...selectedTags, existing]);
      }
      setDraft("");
      return;
    }
    setCreating(true);
    try {
      let createdName: string | null = clean;
      if (onCreateTag) {
        createdName = await onCreateTag(clean);
      }
      if (createdName) {
        const finalClean = normalizeClientTag(createdName);
        if (finalClean && !selectedLowerSet.has(finalClean.toLowerCase())) {
          onChangeSelected([...selectedTags, finalClean]);
        }
        setDraft("");
      }
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="flex flex-col gap-2" data-testid={testIdPrefix}>
      {allOptions.length > 0 ? (
        <div
          className={`flex flex-wrap gap-1.5 rounded-[10px] ${compact ? "p-1.5" : "p-2.5"}`}
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            border: "1px solid var(--motehalo-border)",
          }}
        >
          {allOptions.map((tag) => {
            const active = selectedLowerSet.has(tag.toLowerCase());
            return (
              <button
                key={tag}
                type="button"
                disabled={disabled}
                aria-pressed={active}
                data-testid={`${testIdPrefix}-chip-${tag}`}
                onClick={() => toggleTag(tag)}
                className="motehalo-focus-ring inline-flex h-[26px] items-center gap-1 rounded-full px-2.5 text-[11px] font-medium cursor-pointer transition-colors disabled:opacity-50"
                style={{
                  backgroundColor: active ? "var(--motehalo-accent-soft)" : "var(--motehalo-surface)",
                  color: active ? "var(--motehalo-accent-text)" : "var(--motehalo-text-secondary)",
                  border: active ? "1px solid var(--motehalo-accent)" : "1px solid var(--motehalo-border)",
                }}
              >
                {active && <Check size={11} className="shrink-0" />}
                <span>#{tag}</span>
              </button>
            );
          })}
        </div>
      ) : (
        <div
          className="rounded-[10px] px-3 py-2 text-[11px]"
          style={{
            backgroundColor: "var(--motehalo-surface-subtle)",
            color: "var(--motehalo-text-tertiary)",
            border: "1px dashed var(--motehalo-border)",
          }}
        >
          {resolvedEmptyHint}
        </div>
      )}

      {allowCreate && (
        <div className="flex items-center gap-1.5">
          <div className="min-w-0 flex-1">
            <MoteHaloInput
              data-testid={`${testIdPrefix}-new-input`}
              value={draft}
              disabled={disabled || creating}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void handleCreate();
                }
              }}
              placeholder={resolvedPlaceholder}
            />
          </div>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            data-testid={`${testIdPrefix}-create-btn`}
            disabled={disabled || creating || !normalizeClientTag(draft)}
            icon={<Plus size={12} />}
            onClick={() => void handleCreate()}
          >
            {t("aiWorkbench:filter.selectorAddBtn")}
          </MoteHaloButton>
          {onOpenTagManager && (
            <button
              type="button"
              data-testid={`${testIdPrefix}-open-manager`}
              onClick={onOpenTagManager}
              className="inline-flex h-7 shrink-0 items-center gap-1 rounded-[8px] px-2 text-[11px] font-medium cursor-pointer hover:underline"
              style={{ color: "var(--motehalo-accent-text)" }}
            >
              <Tags size={12} />
              <span>{t("aiWorkbench:filter.selectorManageBtn")}</span>
            </button>
          )}
        </div>
      )}
    </div>
  );
};
