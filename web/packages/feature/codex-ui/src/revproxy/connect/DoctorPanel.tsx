import "../../locales/zh-CN";
import React, { useState } from "react";
import { Activity, AlertTriangle, CheckCircle2, Loader2, RefreshCw, Stethoscope, XCircle } from "lucide-react";
import { useAppEnvironment } from "@motehalo/app-desktop-ipc";
import { MoteHaloBadge, MoteHaloButton, MoteHaloSelect, showMoteHaloToast } from "@motehalo/core-design-system";
import { t, useAppLocale } from "@motehalo/core-i18n";
import type { CodexRevProxySnapshot, RevProxyDoctorReport } from "../types";

export interface DoctorPanelProps {
  readonly snapshot: CodexRevProxySnapshot;
  readonly busyAction: string | null;
  readonly onRunDoctor: () => Promise<RevProxyDoctorReport | null>;
  readonly onReloadEngine: () => Promise<unknown>;
}

export const DoctorPanel: React.FC<DoctorPanelProps> = ({ snapshot, busyAction, onRunDoctor, onReloadEngine }) => {
  useAppLocale();
  const { backend } = useAppEnvironment();
  // @ephemeral-state: 本次体检报告、模型列表与单次冒烟探活反馈
  const [report, setReport] = useState<RevProxyDoctorReport | null>(null);
  const [models, setModels] = useState<string[]>([]);
  const [selectedModel, setSelectedModel] = useState("");
  const [probeText, setProbeText] = useState("");
  const [checking, setChecking] = useState(false);

  const handleDoctor = async () => {
    const res = await onRunDoctor();
    if (res) setReport(res);
  };

  const handleSmokeCheck = async (model?: string) => {
    setChecking(true);
    setProbeText(t("codex:revproxy.connect.probing"));
    try {
      const res = await backend.call("codex.revproxyCheck", { model });
      if (!model) setModels(res.models);
      setProbeText(`${model ? t("codex:revproxy.connect.probeModelOk", { model }) : t("codex:revproxy.connect.probeModelsFound", { count: res.models.length })} · ${res.latency} ms`);
    } catch (e) {
      const msg = e instanceof Error ? e.message : t("codex:revproxy.connect.probeFailed");
      setProbeText(msg);
      showMoteHaloToast(msg);
    } finally {
      setChecking(false);
    }
  };

  const wd = snapshot.watchdog;

  return (
    <section className="rp-panel flex flex-col gap-3">
      <div className="rp-title">
        <div className="flex items-center gap-2">
          <Stethoscope size={14} className="text-accent-ink" />
          <h3>{t("codex:revproxy.connect.doctorTitle")}</h3>
          {report && (
            <MoteHaloBadge tone={report.overall === "ok" ? "success" : report.overall === "warn" ? "warning" : "danger"}>
              {t("codex:revproxy.connect.doctorScore", { score: report.score })}
            </MoteHaloBadge>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={busyAction === "doctor" ? <Loader2 size={12} className="animate-spin" /> : <Stethoscope size={12} />}
            disabled={busyAction !== null}
            onClick={() => void handleDoctor()}
          >
            {t("codex:revproxy.connect.doctorRun")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={checking ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
            disabled={!snapshot.running || checking}
            onClick={() => void handleSmokeCheck()}
          >
            {t("codex:revproxy.connect.fetchModels")}
          </MoteHaloButton>
          <MoteHaloButton
            size="sm"
            variant="secondary"
            icon={busyAction === "reload" ? <Loader2 size={12} className="animate-spin" /> : <RefreshCw size={12} />}
            disabled={!snapshot.running || busyAction !== null}
            onClick={() => void onReloadEngine()}
          >
            {t("codex:revproxy.connect.blueGreen")}
          </MoteHaloButton>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11.5px]" style={{ color: "var(--motehalo-text-secondary)" }}>
        <span>
          {t("codex:revproxy.connect.guardStatus")}<b style={{ color: wd.circuitOpen ? "var(--motehalo-danger-text)" : "var(--motehalo-text-primary)" }}>{wd.circuitOpen ? t("codex:revproxy.connect.circuitOpen") : t("codex:revproxy.connect.guardNormal")}</b>
        </span>
        <span>{t("codex:revproxy.connect.reloadTimes")}<b className="font-mono">{wd.reloadCount}</b></span>
        <span>{t("codex:revproxy.connect.restartTimes")}<b className="font-mono">{wd.restartCount}</b></span>
        {probeText && <span className="font-mono text-accent-ink">{probeText}</span>}
      </div>

      {models.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <MoteHaloSelect
            compact
            aria-label={t("codex:revproxy.connect.smokeAria")}
            value={selectedModel}
            onValueChange={setSelectedModel}
            style={{ backgroundColor: "var(--motehalo-surface)" }}
            className="h-[30px] w-auto min-w-[168px] max-w-56 rounded-[8px] pl-2.5 pr-2 text-xs"
          >
            <option value="">{t("codex:revproxy.connect.smokePlaceholder")}</option>
            {models.map((m) => (
              <option key={m} value={m}>
                {m}
              </option>
            ))}
          </MoteHaloSelect>
          <MoteHaloButton
            size="sm"
            variant="primary"
            disabled={!selectedModel || checking}
            onClick={() => void handleSmokeCheck(selectedModel)}
          >
            {t("codex:revproxy.connect.smokeBtn")}
          </MoteHaloButton>
          <small>{t("codex:revproxy.connect.smokeHint")}</small>
        </div>
      )}

      {report && (
        <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
          {report.items.map((it) => {
            const Icon = it.status === "ok" ? CheckCircle2 : it.status === "warn" ? AlertTriangle : XCircle;
            const toneColor =
              it.status === "ok"
                ? "var(--motehalo-success)"
                : it.status === "warn"
                  ? "var(--motehalo-warning)"
                  : "var(--motehalo-danger)";
            return (
              <div
                key={it.key}
                className="flex items-start gap-2.5 rounded-[10px] p-2.5"
                style={{ backgroundColor: "var(--motehalo-surface-subtle)", border: "1px solid var(--motehalo-border)" }}
              >
                <Icon size={15} className="mt-0.5 shrink-0" style={{ color: toneColor }} />
                <div className="min-w-0 flex-1">
                  <div className="text-xs font-semibold" style={{ color: "var(--motehalo-text-primary)" }}>
                    {it.title}
                  </div>
                  <div className="mt-0.5 text-[11px]" style={{ color: "var(--motehalo-text-secondary)" }}>
                    {it.summary}
                  </div>
                  {it.suggestion && (
                    <div className="mt-1 text-[10.5px] text-accent-ink">
                      {t("codex:revproxy.connect.suggestion", { text: it.suggestion })}
                    </div>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
};
