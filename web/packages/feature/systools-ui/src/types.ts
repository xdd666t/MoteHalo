export type TaskbarMonitorStyle = "trio" | "capsule" | "minimal";
export type TaskbarMonitorSurface = "seamless" | "glass";
export type TaskbarAiQuotaMode = "ring" | "compact";
export type TaskbarMonitorDock = "left" | "tray-left" | "floating";
export type TaskbarMonitorTheme = "auto" | "light" | "dark";
export type TaskbarSpeedUnit = "bytes" | "bits";

export interface TaskbarMonitorConfig {
  enabled: boolean;
  style: TaskbarMonitorStyle;
  surface?: TaskbarMonitorSurface;
  showNet?: boolean;
  showCpuRam?: boolean;
  showAiQuota?: boolean;
  aiPlatforms?: string[];
  aiQuotaMode?: TaskbarAiQuotaMode;
  dock: TaskbarMonitorDock;
  theme: TaskbarMonitorTheme;
  unit: TaskbarSpeedUnit;
  adapterName: string;
  offsetX: number;
  floatX: number;
  floatY: number;
  locked: boolean;
  clickThrough: boolean;
  hideOnFullscreen: boolean;
  autoStart: boolean;
}

export interface TaskbarMonitorState {
  config: TaskbarMonitorConfig;
  visible: boolean;
  supported: boolean;
  systemLightTheme: boolean;
  hiddenByFullscreen: boolean;
  ownerBound?: boolean;
}

export interface TaskbarGlyphLayerSpec {
  path: string;
  opacity?: number;
}

export interface TaskbarAIPlatformCatalogEntry {
  platform: string;
  displayName: string;
  shortName: string;
  microCode?: string;
  brandColorLight?: string;
  brandColorDark?: string;
  glyphKind?: string;
  glyphLayers?: TaskbarGlyphLayerSpec[];
  glyphScale?: number;
}

export interface TaskbarAIPlatformQuota {
  platform: string;
  shortName: string;
  microCode?: string;
  brandColorLight?: string;
  brandColorDark?: string;
  glyphKind?: string;
  glyphLayers?: TaskbarGlyphLayerSpec[];
  glyphScale?: number;
  accountId: string;
  accountLabel: string;
  planBadge: string;
  primaryLabel?: string;
  primaryPct: number;
  primaryText: string;
  secondaryLabel?: string;
  secondaryPct?: number;
  secondaryText: string;
  unlimited: boolean;
  accountCount: number;
  hasAlert: boolean;
}

export interface TaskbarAIQuotaSnapshot {
  catalog?: TaskbarAIPlatformCatalogEntry[];
  platforms: TaskbarAIPlatformQuota[];
  updatedAt: number;
}

export interface SystemMetricsSample {
  uploadBps: number;
  downloadBps: number;
  cpuPercent: number;
  memPercent: number;
  memUsedMb: number;
  memTotalMb: number;
  commitUsedMb?: number;
  commitTotalMb?: number;
  sessionRxBytes?: number;
  sessionTxBytes?: number;
  uptimeSec?: number;
  adapterName: string;
  timestampMs: number;
}

export interface ActiveAdapterDetail {
  name: string;
  description: string;
  ipv4: string;
  gateway: string;
  speedMbps: number;
  physical: boolean;
  isWireless: boolean;
}

export interface SystemProxyStatus {
  enabled: boolean;
  server: string;
  bypass: string;
  canToggle: boolean;
  activeTunName: string;
}

export interface ProcessConnSummary {
  processName: string;
  count: number;
  samplePid: number;
  remoteHint: string;
}

export interface HostsProfileSummary {
  id: string;
  name: string;
  enabled: boolean;
  entryCount: number;
}

export interface RadarPortEntry {
  protocol: string;
  localAddr: string;
  port: number;
  state: string;
  pid: number;
  processName: string;
  memoryKb?: number;
}

export interface NetworkRadarSnapshot {
  latest: SystemMetricsSample;
  history: SystemMetricsSample[];
  unit: TaskbarSpeedUnit;
  adapterName: string;
  adapters: NetworkAdapterInfo[];
  activeAdapter: ActiveAdapterDetail;
  proxy: SystemProxyStatus;
  sessionRxBytes: number;
  sessionTxBytes: number;
  peakUpBps: number;
  peakDownBps: number;
  activeConns: ProcessConnSummary[];
  listeningPorts: RadarPortEntry[];
  hostsProfiles: HostsProfileSummary[];
  updatedAtMs: number;
}

export interface LatencyProbeItem {
  id: string;
  label: string;
  target: string;
  latencyMs: number;
  ok: boolean;
  error?: string;
}

export interface LatencyProbeReport {
  items: LatencyProbeItem[];
  checkedAt: number;
}

export interface ProcessPIDDetail {
  pid: number;
  cpuPercent: number;
  memoryMb: number;
}

export interface ProcessGroupEntry {
  name: string;
  displayName: string;
  count: number;
  cpuPercent: number;
  memoryMb: number;
  exePath?: string;
  protected: boolean;
  primaryPid: number;
  pids: ProcessPIDDetail[];
}

export interface DiskSpaceEntry {
  drive: string;
  label: string;
  usedGb: number;
  freeGb: number;
  totalGb: number;
  usedPercent: number;
}

export interface PerfRadarSnapshot {
  latest: SystemMetricsSample;
  history: SystemMetricsSample[];
  logicalCores: number;
  totalProcesses: number;
  uptimeSec: number;
  perCoreCpu: number[];
  sortBy: "cpu" | "mem";
  processGroups: ProcessGroupEntry[];
  disks: DiskSpaceEntry[];
  updatedAtMs: number;
}

export interface MemoryTrimResult {
  trimmedCount: number;
  freedMb: number;
  beforeAvailMb: number;
  afterAvailMb: number;
}

export interface NetworkAdapterInfo {
  name: string;
  description: string;
  up: boolean;
  physical: boolean;
  speedMbps: number;
}

export interface TaskbarMonitorSnapshot {
  state: TaskbarMonitorState;
  latest: SystemMetricsSample;
  history: SystemMetricsSample[];
  adapters: NetworkAdapterInfo[];
  aiQuota?: TaskbarAIQuotaSnapshot;
}

export interface ContextMenuStatus {
  supported: boolean;
  registered: boolean;
  pathMatches: boolean;
  currentExePath: string;
  registeredExePath: string;
  scope: string;
  win11Hint: string;
}

export interface LockedHandleInfo {
  handleValue: number;
  objectPath: string;
  accessMask: number;
  canCloseDirectly: boolean;
}

export interface LockingProcessInfo {
  pid: number;
  name: string;
  displayName?: string;
  exePath?: string;
  appType: "application" | "service" | "explorer" | "system" | "console" | string;
  memoryKb?: number;
  handles: LockedHandleInfo[];
  handleCount: number;
  canUnlockWithoutAdmin: boolean;
  requiresAdmin: boolean;
  isCriticalSystem: boolean;
  isExplorer: boolean;
  source: string;
}

export interface UnlockerScanResult {
  targetPath: string;
  exists: boolean;
  isDir: boolean;
  isReadOnly: boolean;
  sizeBytes: number;
  isElevated: boolean;
  hasProtectedLocks: boolean;
  scanDurationMs: number;
  processes: LockingProcessInfo[];
  notice?: string;
}

export interface UnlockerActionResult {
  success: boolean;
  message: string;
  closedHandles: number;
  terminatedPids?: number[];
  remainingLockedPids?: number[];
  needsAdminForResidual: boolean;
  usedElevation: boolean;
  deleted: boolean;
  scheduledRebootDelete: boolean;
  newPath?: string;
  warnings?: string[];
}

export interface HostsProfile {
  id: string;
  name: string;
  content: string;
  enabled: boolean;
  updatedAt: number;
}

export interface HostsSnapshot {
  systemPath: string;
  systemContent: string;
  profiles: HostsProfile[];
}

export interface EnvSnapshot {
  userPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  systemPathEntries: Array<{ path: string; exists: boolean; scope?: string }>;
  userVariables: Array<{ key: string; value: string; scope?: string }>;
  systemVariables: Array<{ key: string; value: string; scope?: string }>;
  userDeadCount: number;
  systemDeadCount: number;
  variables: Array<{ key: string; value: string; scope?: string }>;
}

export const DEFAULT_TASKBAR_CONFIG: TaskbarMonitorConfig = {
  enabled: false,
  style: "trio",
  surface: "seamless",
  showNet: true,
  showCpuRam: true,
  showAiQuota: true,
  aiPlatforms: [],
  aiQuotaMode: "compact",
  dock: "left",
  theme: "auto",
  unit: "bytes",
  adapterName: "",
  offsetX: 10,
  floatX: 0,
  floatY: 0,
  locked: false,
  clickThrough: false,
  hideOnFullscreen: true,
  autoStart: true,
};
