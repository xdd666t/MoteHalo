import React from "react";

interface IconProps {
  readonly size?: number;
  readonly strokeWidth?: number;
}

/**
 * 「系统工具」主图标：交叉精密扳手 + 螺丝刀（双层景深 + 中心断层镂空，兼顾 16–20px 辨识度）。
 */
export const SysToolsIcon: React.FC<IconProps> = ({ size = 18 }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="currentColor"
    fillRule="evenodd"
    clipRule="evenodd"
    aria-hidden="true"
    data-motehalo-icon="systools"
  >
    {/* 后景：精密螺丝刀（在交叉处自然避让前景扳手） */}
    <path
      opacity="0.4"
      d="M5.18 2.65a1 1 0 0 1 1.15.2l1.86 1.86a1 1 0 0 1 .2 1.15l-.44.88 2.52 2.52-1.41 1.41-2.52-2.52-.88.44a1 1 0 0 1-1.15-.2L2.65 6.53a1 1 0 0 1-.2-1.15l.74-1.48a1 1 0 0 1 .45-.45l1.54-.8Zm9.55 10.67 1.41-1.41 4.78 4.78a2.35 2.35 0 0 1-3.32 3.32l-4.78-4.78 1.91-1.91Z"
    />
    {/* 前景：精密开口扳手（带尾部挂孔镂空） */}
    <path d="M19.86 5.91a.65.65 0 0 1 1.07.28 5.25 5.25 0 0 1-6.59 6.66l-6.48 6.48a2.48 2.48 0 1 1-3.51-3.51l6.48-6.48a5.25 5.25 0 0 1 6.66-6.59.65.65 0 0 1 .28 1.07l-2.32 2.32a.9.9 0 0 0 0 1.27l.82.82a.9.9 0 0 0 1.27 0l2.32-2.32ZM5.95 16.95a.95.95 0 1 0 1.34 1.34.95.95 0 0 0-1.34-1.34Z" />
  </svg>
);

/**
 * 「任务栏监控」子图标：实时网速脉冲视窗 + 底部任务栏状态胶囊。
 */
export const TaskbarMonitorIcon: React.FC<IconProps> = ({ size = 14 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <rect x="2.5" y="3.25" width="19" height="11.5" rx="2.8" fill="currentColor" opacity="0.24" />
    <rect x="2.5" y="16.75" width="19" height="4" rx="2" fill="currentColor" opacity="0.38" />
    <circle cx="6.2" cy="18.75" r="1.15" fill="currentColor" />
    <rect x="13.5" y="17.85" width="5.5" height="1.8" rx="0.9" fill="currentColor" />
    <path
      d="M5.5 9.6h2.6l1.75-3.45 2.65 5.5 1.8-2.05h4.2"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </svg>
);

/**
 * 「文件解除占用」子图标：文档本体 + 右下角打开锁扣。
 */
export const FileUnlockerIcon: React.FC<IconProps> = ({ size = 14 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <path
      d="M5.5 2.75h7.6l4.65 4.65v4.35a4.5 4.5 0 0 0-6.25 4.15v4.6a2 2 0 0 1-1.5.75H5.5a2.25 2.25 0 0 1-2.25-2.25V5A2.25 2.25 0 0 1 5.5 2.75Z"
      fill="currentColor"
      opacity="0.3"
    />
    <path
      d="M14.75 13.5v-1.6a2.35 2.35 0 0 1 4.46-1.02"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
    />
    <rect x="13" y="13.5" width="8.25" height="7.5" rx="2.1" fill="currentColor" />
    <circle cx="17.12" cy="17.25" r="1.1" fill="var(--motehalo-surface, #fff)" />
  </svg>
);

/**
 * 「端口与进程透视」子图标：端口监听雷达环 + 活动连接节点。
 */
export const PortsRadarIcon: React.FC<IconProps> = ({ size = 14 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <circle cx="12" cy="12" r="9" fill="currentColor" opacity="0.18" />
    <circle cx="12" cy="12" r="5.5" stroke="currentColor" strokeWidth="1.6" opacity="0.45" />
    <path
      d="M12 12 17.6 6.4"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
    />
    <circle cx="12" cy="12" r="2.2" fill="currentColor" />
    <circle cx="17.8" cy="6.2" r="1.8" fill="currentColor" />
    <circle cx="6.8" cy="16.2" r="1.5" fill="currentColor" opacity="0.72" />
  </svg>
);

/**
 * 「Hosts 组合方案」子图标：域名解析球体 + 路由映射标记。
 */
export const HostsRouteIcon: React.FC<IconProps> = ({ size = 14 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <circle cx="11" cy="11.5" r="8.25" fill="currentColor" opacity="0.22" />
    <ellipse cx="11" cy="11.5" rx="3.8" ry="8.25" stroke="currentColor" strokeWidth="1.6" opacity="0.55" />
    <path d="M3.2 11.5h15.6" stroke="currentColor" strokeWidth="1.6" opacity="0.55" />
    <rect x="13" y="13.5" width="8.5" height="7" rx="2.2" fill="currentColor" />
    <path
      d="M15.4 17h3.7m-1.5-1.45L19.1 17l-1.5 1.45"
      stroke="var(--motehalo-surface, #fff)"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </svg>
);

/**
 * 「双轨 PATH 环境」子图标：用户/系统双轨环境变量通道终端。
 */
export const EnvPathIcon: React.FC<IconProps> = ({ size = 14 }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
    <rect x="2.5" y="3.5" width="19" height="17" rx="3.2" fill="currentColor" opacity="0.24" />
    <path
      d="M6.5 9.2 9.5 12l-3 2.8"
      stroke="currentColor"
      strokeWidth="2.1"
      strokeLinecap="round"
      strokeLinejoin="round"
    />
    <rect x="12" y="8.6" width="6.5" height="2.2" rx="1.1" fill="currentColor" />
    <rect x="12" y="13.2" width="4.6" height="2.2" rx="1.1" fill="currentColor" opacity="0.68" />
  </svg>
);
