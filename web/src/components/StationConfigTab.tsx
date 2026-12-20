import { useEffect, useState, type FormEvent } from 'react';
import { api, formatRate, formatUptime } from '../api';
import type { AuthMode, Config, ConnectionDiagnostic } from '../types';
import { CopyButton } from './CopyButton';

const CADDY_FIX_CMD = `sudo chmod -R g+rX /var/lib/birdnet-go/clips
sudo usermod -aG birdnet caddy`;

interface StationConfigTabProps {
  onConfigSaved?: (cfg: Config) => void;
}

export function StationConfigTab({ onConfigSaved }: StationConfigTabProps) {
  const [cfg, setCfg] = useState<Config>({
    birdnetUrl: 'http://localhost:8080',
    clipsUrl: 'http://localhost:8091',
    authMode: 'none',
    username: '',
    password: '',
    token: '',
    timeoutSeconds: 5,
    autoUpdateCheck: true,
  });
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [diag, setDiag] = useState<ConnectionDiagnostic | null>(null);

  useEffect(() => {
    let active = true;
    api
      .getConfig()
      .then((loaded) => {
        if (!active) return;
        setCfg({
          ...loaded,
          password: '',
          token: '',
          clearPassword: false,
          clearToken: false,
        });
      })
      .catch((err: Error) => {
        if (!active) return;
        setError(err.message);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const saved = await api.saveConfig(cfg);
      setCfg({
        ...saved,
        password: '',
        token: '',
        clearPassword: false,
        clearToken: false,
      });
      setNotice('Configuration saved locally.');
      onConfigSaved?.(saved);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save configuration.');
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    setTesting(true);
    setError(null);
    setNotice(null);
    try {
      const result = await api.testConnection(cfg);
      setDiag(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connection test failed.');
    } finally {
      setTesting(false);
    }
  };

  const setAuthMode = (authMode: AuthMode) => {
    setCfg((prev) => ({
      ...prev,
      authMode,
      clearPassword: authMode !== 'basic' ? false : prev.clearPassword,
      clearToken: authMode !== 'bearer' ? false : prev.clearToken,
    }));
  };

  const showCaddy403 =
    diag?.errorCode === 'clips_403' || diag?.clipsProbe?.statusCode === 403;

  if (loading) {
    return <p className="muted-note">Loading station configuration...</p>;
  }

  return (
    <div className="panel-stack">
      <section className="section">
        <div className="section__head">
          <h2>Station &amp; Configuration</h2>
          {cfg.configPath && <span className="mono-meta">{cfg.configPath}</span>}
        </div>
        <p className="section__lead">
          Point this local MCP server at your BirdNET-Go v2 API and audio clip server. Credentials
          stay on this machine.
        </p>

        <form className="form-grid" onSubmit={handleSave}>
          <div className="field field--wide">
            <label htmlFor="birdnet-url">BirdNET-Go URL</label>
            <input
              id="birdnet-url"
              type="url"
              required
              placeholder="http://192.0.2.10:8080"
              value={cfg.birdnetUrl}
              onChange={(e) => setCfg((p) => ({ ...p, birdnetUrl: e.target.value }))}
            />
            <span className="field__hint">
              REST API base URL (<code>BIRDNET_BASE_URL</code>).
            </span>
          </div>

          <div className="field field--wide">
            <label htmlFor="clips-url">Clips Server URL</label>
            <input
              id="clips-url"
              type="url"
              placeholder="http://192.0.2.10:8091"
              value={cfg.clipsUrl}
              onChange={(e) => setCfg((p) => ({ ...p, clipsUrl: e.target.value }))}
            />
            <span className="field__hint">
              Caddy or Nginx base URL serving <code>.wav</code> clips (<code>CLIPS_BASE_URL</code>).
            </span>
          </div>

          <div className="field">
            <label htmlFor="auth-mode">Authentication</label>
            <select
              id="auth-mode"
              value={cfg.authMode}
              onChange={(e) => setAuthMode(e.target.value as AuthMode)}
            >
              <option value="none">None</option>
              <option value="basic">HTTP Basic Auth</option>
              <option value="bearer">Bearer Token</option>
            </select>
          </div>

          <div className="field">
            <label htmlFor="timeout-sec">Timeout (seconds)</label>
            <input
              id="timeout-sec"
              type="number"
              min={1}
              max={60}
              value={cfg.timeoutSeconds}
              onChange={(e) =>
                setCfg((p) => ({
                  ...p,
                  timeoutSeconds: Math.max(1, Math.min(60, Number(e.target.value) || 5)),
                }))
              }
            />
          </div>

          {cfg.authMode === 'basic' && (
            <>
              <div className="field">
                <label htmlFor="auth-user">Username</label>
                <input
                  id="auth-user"
                  type="text"
                  autoComplete="username"
                  value={cfg.username ?? ''}
                  onChange={(e) => setCfg((p) => ({ ...p, username: e.target.value }))}
                />
              </div>
              <div className="field">
                <label htmlFor="auth-pass">Password</label>
                <input
                  id="auth-pass"
                  type="password"
                  autoComplete="current-password"
                  placeholder={
                    cfg.hasPassword && !cfg.clearPassword
                      ? 'Saved (leave blank to keep)'
                      : 'Enter password'
                  }
                  value={cfg.password ?? ''}
                  disabled={Boolean(cfg.clearPassword)}
                  onChange={(e) =>
                    setCfg((p) => ({ ...p, password: e.target.value, clearPassword: false }))
                  }
                />
                {cfg.hasPassword && (
                  <label className="check-inline">
                    <input
                      type="checkbox"
                      checked={Boolean(cfg.clearPassword)}
                      onChange={(e) =>
                        setCfg((p) => ({ ...p, clearPassword: e.target.checked, password: '' }))
                      }
                    />
                    <span>Clear saved password</span>
                  </label>
                )}
              </div>
            </>
          )}

          {cfg.authMode === 'bearer' && (
            <div className="field field--wide">
              <label htmlFor="auth-token">Bearer Token</label>
              <input
                id="auth-token"
                type="password"
                autoComplete="off"
                placeholder={
                  cfg.hasToken && !cfg.clearToken
                    ? 'Saved (leave blank to keep)'
                    : 'Enter bearer token'
                }
                value={cfg.token ?? ''}
                disabled={Boolean(cfg.clearToken)}
                onChange={(e) =>
                  setCfg((p) => ({ ...p, token: e.target.value, clearToken: false }))
                }
              />
              {cfg.hasToken && (
                <label className="check-inline">
                  <input
                    type="checkbox"
                    checked={Boolean(cfg.clearToken)}
                    onChange={(e) =>
                      setCfg((p) => ({ ...p, clearToken: e.target.checked, token: '' }))
                    }
                  />
                  <span>Clear saved token</span>
                </label>
              )}
            </div>
          )}

          <div className="field field--wide">
            <label className="check-row">
              <input
                type="checkbox"
                checked={cfg.autoUpdateCheck}
                onChange={(e) => setCfg((p) => ({ ...p, autoUpdateCheck: e.target.checked }))}
              />
              <span>
                Check for <code>birdnet-go-mcp</code> updates automatically on launch
              </span>
            </label>
          </div>

          <div className="actions field--wide">
            <button type="submit" className="btn btn--forest" disabled={saving}>
              {saving ? 'Saving...' : 'Save Configuration'}
            </button>
            <button
              type="button"
              className="btn btn--quiet"
              onClick={handleTest}
              disabled={testing}
            >
              {testing ? 'Testing...' : 'Test Connection'}
            </button>
          </div>
        </form>

        {error && (
          <div className="callout callout--rust" role="alert">
            <p className="callout__title">Error</p>
            <p>{error}</p>
          </div>
        )}
        {notice && (
          <div className="callout callout--forest" role="status">
            <p>{notice}</p>
          </div>
        )}
      </section>

      {diag && (
        <section className="section" aria-live="polite">
          <div className="section__head">
            <h2>Connection Diagnostics</h2>
            <span
              className={`status-tag ${diag.reachable ? 'status-tag--ok' : 'status-tag--err'}`}
            >
              {diag.reachable ? 'Reachable' : 'Offline'}
            </span>
          </div>

          <dl className="metrics-grid">
            <div>
              <dt>Latency</dt>
              <dd>{diag.reachable ? `${diag.latencyMs} ms` : '—'}</dd>
            </div>
            <div>
              <dt>API Status</dt>
              <dd>{diag.statusCode ? `HTTP ${diag.statusCode}` : diag.reachable ? 'OK' : 'Unreachable'}</dd>
            </div>
            <div>
              <dt>Detector Host</dt>
              <dd>{diag.hostname || '—'}</dd>
            </div>
            <div>
              <dt>App Uptime</dt>
              <dd>{formatUptime(diag.appUptimeSeconds)}</dd>
            </div>
          </dl>

          {diag.osDisplay && (
            <p className="mono-note">
              {diag.osDisplay}
              {diag.environment ? ` · ${diag.environment}` : ''}
            </p>
          )}

          {diag.error && (
            <div className="callout callout--rust">
              <p className="callout__title">Connection issue</p>
              <p>{diag.error}</p>
              {diag.hints && diag.hints.length > 0 && (
                <ul className="hint-list">
                  {diag.hints.map((hint, idx) => (
                    <li key={idx}>{hint}</li>
                  ))}
                </ul>
              )}
            </div>
          )}

          {!diag.reachable && !diag.error && (
            <div className="callout callout--rust">
              <p className="callout__title">Station offline — troubleshooting</p>
              <ul className="hint-list">
                <li>Verify BirdNET-Go is running and reachable at {diag.birdnetUrl}.</li>
                <li>Confirm your firewall allows LAN traffic on the BirdNET-Go port (default 8080).</li>
                <li>Check whether HTTP Basic Auth or a Bearer token is required by your proxy.</li>
              </ul>
            </div>
          )}

          {diag.streams && diag.streams.length > 0 && (
            <div className="subblock">
              <h3>Audio Streams</h3>
              <div className="table-wrap">
                <table className="ledger-table">
                  <thead>
                    <tr>
                      <th>Stream</th>
                      <th>Type</th>
                      <th>Health</th>
                      <th>State</th>
                      <th>Throughput</th>
                      <th>Restarts</th>
                    </tr>
                  </thead>
                  <tbody>
                    {diag.streams.map((s) => (
                      <tr key={s.name}>
                        <td>{s.name}</td>
                        <td className="mono">{s.type}</td>
                        <td>
                          <span
                            className={`status-tag ${
                              s.isHealthy ? 'status-tag--ok' : 'status-tag--warn'
                            }`}
                          >
                            {s.isHealthy ? 'Healthy' : 'Degraded'}
                          </span>
                        </td>
                        <td className="mono">{s.processState || '—'}</td>
                        <td className="mono">{formatRate(s.bytesPerSecond)}</td>
                        <td className="mono">{s.restartCount}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {diag.clipsProbe && diag.clipsProbe.checked && (
            <div className="subblock">
              <h3>Clips Server</h3>
              <p className="mono-note">
                {diag.clipsProbe.url} —{' '}
                {diag.clipsProbe.reachable
                  ? `Reachable (HTTP ${diag.clipsProbe.statusCode ?? 200})`
                  : diag.clipsProbe.statusCode
                    ? `HTTP ${diag.clipsProbe.statusCode}`
                    : diag.clipsProbe.error || 'Unreachable'}
              </p>
            </div>
          )}

          {showCaddy403 && (
            <div className="callout callout--gold">
              <div className="callout__head">
                <p className="callout__title">Caddy HTTP 403 — Clip Directory Permissions</p>
                <CopyButton text={CADDY_FIX_CMD} label="Copy Fix" copiedLabel="Copied" small />
              </div>
              <p>
                BirdNET-Go creates monthly clip folders (<code>/clips/YYYY/MM/</code>) with{' '}
                <code>750</code> permissions (<code>drwxr-x---</code>). External web servers such as
                Caddy or Nginx running as their own user receive <strong>HTTP 403 Forbidden</strong>{' '}
                until permissions and group membership are updated on the BirdNET-Go host:
              </p>
              <pre className="code-block">
                <code>{CADDY_FIX_CMD}</code>
              </pre>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
