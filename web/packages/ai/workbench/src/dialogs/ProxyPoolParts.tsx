import React from "react";
import { Activity, CheckCircle2, Edit3, Loader2, Plus, ShieldCheck, Trash2, XCircle } from "lucide-react";
import { MoteBadge, MoteButton, MoteIconButton, MoteInput } from "@mote/core-design-system";
import type { ProxyProfileView } from "@mote/ai-sdk";

const selectStyle: React.CSSProperties = {
  backgroundColor: "var(--mote-surface-subtle)",
  color: "var(--mote-text-primary)",
  border: "1px solid var(--mote-border)",
};

export interface ProxyPoolFormState {
  editingId?: string;
  editingHasPwd: boolean;
  name: string;
  rawUrl: string;
  scheme: string;
  host: string;
  port: string;
  username: string;
  password: string;
  clearPassword: boolean;
  expectedCountry: string;
  bypassList: string;
  notes: string;
}

export interface ProxyProfileListProps {
  readonly proxyProfiles: readonly ProxyProfileView[];
  readonly editingId?: string;
  readonly probingId: string | null;
  readonly onProbe: (id: string) => void;
  readonly onEdit: (p: ProxyProfileView) => void;
  readonly onDelete: (id: string) => void;
}

export const ProxyProfileList: React.FC<ProxyProfileListProps> = ({
  proxyProfiles,
  editingId,
  probingId,
  onProbe,
  onEdit,
  onDelete,
}) => (
  <div className="flex min-h-0 flex-col gap-2 overflow-y-auto pr-1 md:col-span-7">
    {proxyProfiles.length === 0 ? (
      <div
        className="flex flex-1 flex-col items-center justify-center gap-1.5 rounded-[12px] p-6 text-center"
        style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px dashed var(--mote-border-strong)" }}
      >
        <div className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>代理池暂无节点</div>
        <p className="text-[11px]" style={{ color: "var(--mote-text-tertiary)" }}>
          在右侧粘贴代理 URI 或手工填入地址，即可为不同账号与多开实例绑定独立固定出口 IP。
        </p>
      </div>
    ) : (
      proxyProfiles.map((p) => {
        const probe = p.lastProbe;
        const isEditing = editingId === p.id;
        const probing = probingId === p.id;
        return (
          <div
            key={p.id}
            data-testid={`proxy-profile-item-${p.id}`}
            className="flex flex-col gap-1.5 rounded-[11px] p-2.5"
            style={{
              backgroundColor: "var(--mote-surface)",
              border: isEditing ? "1.5px solid var(--mote-accent)" : "1px solid var(--mote-border)",
            }}
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="truncate text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>{p.name}</span>
                  <MoteBadge tone="accent">{p.scheme.toUpperCase()}</MoteBadge>
                  {p.expectedCountry && <MoteBadge tone="neutral">预期 {p.expectedCountry}</MoteBadge>}
                  {p.hasPassword && <MoteBadge tone="purple">已加密鉴权</MoteBadge>}
                </div>
                <div className="mt-0.5 truncate font-mono text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
                  {p.displayEndpoint}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1">
                <MoteIconButton size="sm" title="测试连通性与出口 IP" aria-label={`测试代理 ${p.name}`} disabled={probing} onClick={() => onProbe(p.id)}>
                  {probing ? <Loader2 size={12} className="animate-spin" /> : <Activity size={12} />}
                </MoteIconButton>
                <MoteIconButton size="sm" title="编辑代理节点" aria-label={`编辑代理 ${p.name}`} onClick={() => onEdit(p)}>
                  <Edit3 size={12} />
                </MoteIconButton>
                <MoteIconButton size="sm" variant="danger" title="删除代理节点" aria-label={`删除代理 ${p.name}`} onClick={() => onDelete(p.id)}>
                  <Trash2 size={12} />
                </MoteIconButton>
              </div>
            </div>

            {probe && (
              <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
                {probe.reachable ? (
                  <>
                    <MoteBadge tone={probe.countryMatched ? "success" : "warning"}>
                      <CheckCircle2 size={10} className="mr-0.5 inline" />
                      {probe.exitIp} {probe.countryCode ? `· ${probe.countryCode}` : ""} ({probe.latencyMs}ms)
                    </MoteBadge>
                    {!probe.countryMatched && p.expectedCountry && (
                      <span style={{ color: "var(--mote-warning)" }}>与预期国家 {p.expectedCountry} 不符</span>
                    )}
                    {probe.isp && (
                      <span className="truncate" style={{ color: "var(--mote-text-tertiary)" }}>{probe.isp}</span>
                    )}
                  </>
                ) : (
                  <MoteBadge tone="danger">
                    <XCircle size={10} className="mr-0.5 inline" />
                    不可达：{probe.error || "连接失败"}
                  </MoteBadge>
                )}
              </div>
            )}
          </div>
        );
      })
    )}
  </div>
);

export interface ProxyProfileEditorFormProps {
  readonly form: ProxyPoolFormState;
  readonly saving: boolean;
  readonly onPatch: (patch: Partial<ProxyPoolFormState>) => void;
  readonly onRawUrlChange: (val: string) => void;
  readonly onReset: () => void;
  readonly onSave: () => void;
}

export const ProxyProfileEditorForm: React.FC<ProxyProfileEditorFormProps> = ({
  form,
  saving,
  onPatch,
  onRawUrlChange,
  onReset,
  onSave,
}) => (
  <div
    className="flex flex-col gap-2 overflow-y-auto rounded-[12px] p-3 md:col-span-5"
    style={{ backgroundColor: "var(--mote-surface-subtle)", border: "1px solid var(--mote-border)" }}
  >
    <div className="flex items-center justify-between">
      <span className="text-xs font-semibold" style={{ color: "var(--mote-text-primary)" }}>
        {form.editingId ? "编辑代理节点" : "新增代理节点"}
      </span>
      {form.editingId && (
        <button type="button" onClick={onReset} className="cursor-pointer text-[11px] hover:underline" style={{ color: "var(--mote-accent)" }}>
          切回新建
        </button>
      )}
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>节点名称</label>
      <MoteInput value={form.name} onChange={(e) => onPatch({ name: e.target.value })} placeholder="如：US 静态家宽 #1" />
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>整串 URI 快速粘贴（可选）</label>
      <MoteInput value={form.rawUrl} onChange={(e) => onRawUrlChange(e.target.value)} placeholder="socks5h://user:pass@1.2.3.4:1080" />
    </div>

    <div className="grid grid-cols-12 gap-1.5">
      <div className="col-span-4">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>协议</label>
        <select
          aria-label="代理协议"
          value={form.scheme}
          onChange={(e) => onPatch({ scheme: e.target.value })}
          className="mote-focus-ring h-8 w-full rounded-[8px] px-2 text-xs outline-none"
          style={selectStyle}
        >
          <option value="socks5h">socks5h</option>
          <option value="socks5">socks5</option>
          <option value="http">http</option>
          <option value="https">https</option>
        </select>
      </div>
      <div className="col-span-5">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>主机 / IP</label>
        <MoteInput value={form.host} onChange={(e) => onPatch({ host: e.target.value })} placeholder="127.0.0.1" />
      </div>
      <div className="col-span-3">
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>端口</label>
        <MoteInput value={form.port} onChange={(e) => onPatch({ port: e.target.value })} placeholder="1080" />
      </div>
    </div>

    <div className="grid grid-cols-2 gap-1.5">
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>用户名（可选）</label>
        <MoteInput value={form.username} onChange={(e) => onPatch({ username: e.target.value })} placeholder="留空无鉴权" />
      </div>
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
          密码{form.editingId && form.editingHasPwd ? "（留空保持）" : "（可选）"}
        </label>
        <MoteInput
          type="password"
          value={form.password}
          onChange={(e) => onPatch({ password: e.target.value, ...(e.target.value ? { clearPassword: false } : {}) })}
          placeholder={form.editingId && form.editingHasPwd ? "••••••••" : "加密存储"}
        />
      </div>
    </div>

    {form.editingId && form.editingHasPwd && (
      <label className="flex items-center gap-1.5 text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>
        <input type="checkbox" checked={form.clearPassword} onChange={(e) => onPatch({ clearPassword: e.target.checked })} />
        清除已保存的代理密码
      </label>
    )}

    <div className="grid grid-cols-2 gap-1.5">
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>预期出口国家码</label>
        <MoteInput
          value={form.expectedCountry}
          onChange={(e) => onPatch({ expectedCountry: e.target.value.toUpperCase() })}
          placeholder="如 US / JP / SG"
          maxLength={2}
        />
      </div>
      <div>
        <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>备注</label>
        <MoteInput value={form.notes} onChange={(e) => onPatch({ notes: e.target.value })} placeholder="静态独享/有效期" />
      </div>
    </div>

    <div>
      <label className="mb-1 block text-[11px]" style={{ color: "var(--mote-text-secondary)" }}>绕过列表 NO_PROXY（可选）</label>
      <MoteInput value={form.bypassList} onChange={(e) => onPatch({ bypassList: e.target.value })} placeholder="localhost,127.0.0.1,::1,.local" />
    </div>

    <div className="mt-auto flex items-center justify-between gap-2 pt-2">
      <span className="flex items-center gap-1 text-[10px]" style={{ color: "var(--mote-text-tertiary)" }}>
        <ShieldCheck size={12} /> 密文落盘 · 零明文参数
      </span>
      <MoteButton
        size="sm"
        variant="primary"
        disabled={saving || !form.name.trim() || (!form.rawUrl.trim() && !form.host.trim())}
        icon={form.editingId ? undefined : <Plus size={12} />}
        data-testid="proxy-save-btn"
        onClick={onSave}
      >
        {form.editingId ? "保存修改" : "添加到代理池"}
      </MoteButton>
    </div>
  </div>
);
