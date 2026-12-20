export type AuthMode = 'none' | 'basic' | 'bearer';
export type HarnessMode = 'npx' | 'binary';

export interface Config {
  birdnetUrl: string;
  clipsUrl: string;
  authMode: AuthMode;
  username?: string;
  password?: string;
  hasPassword?: boolean;
  clearPassword?: boolean;
  token?: string;
  hasToken?: boolean;
  clearToken?: boolean;
  timeoutSeconds: number;
  autoUpdateCheck: boolean;
  configPath?: string;
}

export interface StreamStatus {
  name: string;
  type: string;
  isHealthy: boolean;
  processState: string;
  bytesPerSecond: number;
  lastDataReceived?: string;
  timeSinceDataSeconds?: number;
  isReceivingData: boolean;
  restartCount: number;
}

export interface ClipProbe {
  url: string;
  checked: boolean;
  reachable: boolean;
  statusCode?: number;
  error?: string;
}

export interface ConnectionDiagnostic {
  reachable: boolean;
  latencyMs: number;
  birdnetUrl: string;
  clipsUrl?: string;
  statusCode?: number;
  hostname?: string;
  osDisplay?: string;
  environment?: string;
  appUptimeSeconds?: number;
  streams: StreamStatus[];
  clipsProbe?: ClipProbe;
  error?: string;
  errorCode?: string;
  hints?: string[];
}

export interface HarnessInfo {
  id: string;
  name: string;
  description: string;
  mode: HarnessMode;
  transport: 'stdio' | 'http' | 'cli' | string;
  configPath?: string;
  snippetFormat: 'json' | 'bash' | 'text' | string;
  snippet: string;
  secondarySnippet?: string;
  secondaryLabel?: string;
  canAutoInstall: boolean;
  installed: boolean;
  installNote?: string;
}

export interface InstallResult {
  id: string;
  installed: boolean;
  configPath?: string;
  backupPath?: string;
  message: string;
}

export interface DetectionPreview {
  id: number;
  timestamp: string;
  commonName: string;
  scientificName: string;
  speciesCode: string;
  confidence: number;
  clipUrl?: string;
  clipName?: string;
  isNewSpecies?: boolean;
}

export interface StationSnapshot {
  online: boolean;
  checkedAt: string;
  birdnetUrl: string;
  hostname?: string;
  osDisplay?: string;
  environment?: string;
  uptimeSeconds?: number;
  appUptimeSeconds?: number;
  todayCount?: number | null;
  todaySpeciesCount?: number | null;
  streams: StreamStatus[];
  recentDetections: DetectionPreview[];
  error?: string;
  currentVersion?: string;
  installMethod?: string;
}

export interface UpdateStatus {
  currentVersion: string;
  latestVersion?: string;
  updateAvailable: boolean;
  installMethod: string;
  releaseUrl?: string;
  publishedAt?: string;
  releaseNotes?: string;
  checkedAt: string;
  canApply: boolean;
  manualCommand?: string;
  error?: string;
}

export interface UpdateApplyResult {
  applied: boolean;
  currentVersion: string;
  targetVersion?: string;
  message: string;
  restartNeeded: boolean;
}
