import React from "react";

/** 账号详情弹窗中用于展示键值元数据的紧凑行组件。 */
export const DetailMetaRow: React.FC<{
  readonly label: string;
  readonly value?: string;
}> = ({ label, value }) => {
  if (!value) return null;
  return (
    <div className="flex items-center justify-between gap-2 text-xs">
      <span className="shrink-0" style={{ color: "var(--motehalo-text-secondary)" }}>
        {label}
      </span>
      <span className="truncate font-mono text-[11px]" style={{ color: "var(--motehalo-text-primary)" }}>
        {value}
      </span>
    </div>
  );
};
