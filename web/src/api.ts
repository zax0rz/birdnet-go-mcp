import type {
  Config,
  ConnectionDiagnostic,
  HarnessInfo,
  HarnessMode,
  InstallResult,
  StationSnapshot,
  UpdateApplyResult,
  UpdateStatus,
} from './types';

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      Accept: 'application/json',
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...init?.headers,
    },
  });

  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }

  if (!res.ok) {
    const msg =
      parsed && typeof parsed === 'object' && 'error' in parsed && typeof (parsed as { error?: unknown }).error === 'string'
        ? (parsed as { error: string }).error
        : `Request failed (HTTP ${res.status})`;
    throw new ApiError(res.status, msg);
  }

  return parsed as T;
}

export const api = {
  getConfig: () => request<Config>('/api/config'),
  saveConfig: (cfg: Config) =>
    request<Config>('/api/config', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),
  testConnection: (cfg: Config) =>
    request<ConnectionDiagnostic>('/api/test-connection', {
      method: 'POST',
      body: JSON.stringify(cfg),
    }),
  listHarnesses: (mode: HarnessMode) =>
    request<HarnessInfo[]>(`/api/harnesses?mode=${encodeURIComponent(mode)}`),
  installHarness: (id: string, mode: HarnessMode, confirmedBackup: boolean) =>
    request<InstallResult>('/api/harnesses/install', {
      method: 'POST',
      body: JSON.stringify({ id, mode, confirmedBackup }),
    }),
  getStation: () => request<StationSnapshot>('/api/station'),
  checkUpdate: () => request<UpdateStatus>('/api/update/check'),
  applyUpdate: () =>
    request<UpdateApplyResult>('/api/update/apply', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
};

export function formatUptime(seconds?: number): string {
  if (!seconds || seconds <= 0) return '—';
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h ${mins}m`;
  if (hours > 0) return `${hours}h ${mins}m`;
  return `${mins}m`;
}

export function formatRate(bytesPerSecond?: number): string {
  if (!bytesPerSecond || bytesPerSecond <= 0) return '0 B/s';
  if (bytesPerSecond >= 1024 * 1024) {
    return `${(bytesPerSecond / (1024 * 1024)).toFixed(1)} MB/s`;
  }
  if (bytesPerSecond >= 1024) {
    return `${(bytesPerSecond / 1024).toFixed(1)} KB/s`;
  }
  return `${Math.round(bytesPerSecond)} B/s`;
}
