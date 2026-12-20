import { useCallback, useEffect, useState } from 'react';
import { api, formatRate, formatUptime } from '../api';
import type { StationSnapshot, UpdateApplyResult, UpdateStatus } from '../types';
import { CopyButton } from './CopyButton';

export function ActivityUpdatesTab() {
  const [snapshot, setSnapshot] = useState<StationSnapshot | null>(null);
  const [loadingStation, setLoadingStation] = useState(true);
  const [stationError, setStationError] = useState<string | null>(null);

  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [applyingUpdate, setApplyingUpdate] = useState(false);
  const [applyResult, setApplyResult] = useState<UpdateApplyResult | null>(null);
  const [updateError, setUpdateError] = useState<string | null>(null);

  const loadStation = useCallback(async () => {
    setLoadingStation(true);
    setStationError(null);
    try {
      const data = await api.getStation();
      setSnapshot(data);
    } catch (err) {
      setStationError(err instanceof Error ? err.message : 'Unable to reach local UI backend.');
    } finally {
      setLoadingStation(false);
    }
  }, []);

  useEffect(() => {
    void loadStation();
  }, [loadStation]);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    setUpdateError(null);
    setApplyResult(null);
    try {
      const status = await api.checkUpdate();
      setUpdate(status);
    } catch (err) {
      setUpdateError(err instanceof Error ? err.message : 'Update check failed.');
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleApplyUpdate = async () => {
    setApplyingUpdate(true);
    setUpdateError(null);
    try {
      const res = await api.applyUpdate();
      setApplyResult(res);
      if (res.applied) {
        setUpdate((prev) =>
          prev
            ? {
                ...prev,
                updateAvailable: false,
                currentVersion: res.currentVersion,
              }
            : prev,
        );
      }
    } catch (err) {
      setUpdateError(err instanceof Error ? err.message : 'Failed to install update.');
    } finally {
      setApplyingUpdate(false);
    }
  };

  return (
    <div className="panel-stack">
      <section className="section">
        <div className="section__head">
          <h2>Live Station Health &amp; Recent Detections</h2>
          <button
            type="button"
            className="btn btn--quiet btn--compact"
            onClick={() => void loadStation()}
            disabled={loadingStation}
          >
            {loadingStation ? 'Refreshing...' : 'Refresh'}
          </button>
        </div>

        {stationError && (
          <div className="callout callout--rust" role="alert">
            <p className="callout__title">Status unavailable</p>
            <p>{stationError}</p>
          </div>
        )}

        {loadingStation && !snapshot && <p className="muted-note">Querying station...</p>}

        {snapshot && (
          <>
            <div className="status-banner">
              <span
                className={`status-tag ${snapshot.online ? 'status-tag--ok' : 'status-tag--err'}`}
              >
                {snapshot.online ? 'Online' : 'Offline'}
              </span>
              <span className="mono-note">{snapshot.birdnetUrl}</span>
              {snapshot.checkedAt && (
                <span className="mono-note">Checked {snapshot.checkedAt}</span>
              )}
            </div>

            {!snapshot.online ? (
              <div className="callout callout--rust">
                <p className="callout__title">Station is offline or unreachable</p>
                <p>
                  {snapshot.error ||
                    'No live data could be retrieved from BirdNET-Go. No detections are shown while offline.'}
                </p>
              </div>
            ) : (
              <>
                <dl className="metrics-grid">
                  <div>
                    <dt>Today&apos;s Detections</dt>
                    <dd>{snapshot.todayCount != null ? snapshot.todayCount : '—'}</dd>
                  </div>
                  <div>
                    <dt>Species Today</dt>
                    <dd>{snapshot.todaySpeciesCount != null ? snapshot.todaySpeciesCount : '—'}</dd>
                  </div>
                  <div>
                    <dt>Host Uptime</dt>
                    <dd>{formatUptime(snapshot.uptimeSeconds)}</dd>
                  </div>
                  <div>
                    <dt>BirdNET-Go Uptime</dt>
                    <dd>{formatUptime(snapshot.appUptimeSeconds)}</dd>
                  </div>
                </dl>

                {snapshot.streams && snapshot.streams.length > 0 && (
                  <div className="subblock">
                    <h3>Audio Streams</h3>
                    <div className="table-wrap">
                      <table className="ledger-table">
                        <thead>
                          <tr>
                            <th>Name</th>
                            <th>Health</th>
                            <th>State</th>
                            <th>Throughput</th>
                          </tr>
                        </thead>
                        <tbody>
                          {snapshot.streams.map((s) => (
                            <tr key={s.name}>
                              <td>{s.name}</td>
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
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}

                <div className="subblock">
                  <h3>Recent Detections</h3>
                  {!snapshot.recentDetections || snapshot.recentDetections.length === 0 ? (
                    <p className="muted-note">
                      The station is online, and no recent detections were returned.
                    </p>
                  ) : (
                    <div className="table-wrap">
                      <table className="ledger-table">
                        <thead>
                          <tr>
                            <th>Time</th>
                            <th>Species</th>
                            <th>Confidence</th>
                            <th>Clip</th>
                          </tr>
                        </thead>
                        <tbody>
                          {snapshot.recentDetections.map((d) => (
                            <tr key={d.id}>
                              <td className="mono nowrap">{d.timestamp}</td>
                              <td>
                                <span className="species-common">{d.commonName}</span>{' '}
                                <em className="species-sci">{d.scientificName}</em>
                                {d.isNewSpecies && (
                                  <span className="status-tag status-tag--gold">New</span>
                                )}
                              </td>
                              <td className="mono">{Math.round(d.confidence * 100)}%</td>
                              <td className="mono">
                                {d.clipUrl ? (
                                  <a
                                    href={d.clipUrl}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="text-link"
                                  >
                                    WAV
                                  </a>
                                ) : (
                                  '—'
                                )}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              </>
            )}
          </>
        )}
      </section>

      <section className="section">
        <div className="section__head">
          <h2>Version &amp; Updates</h2>
          <span className="mono-meta">
            {update?.currentVersion || snapshot?.currentVersion || 'unknown'}
          </span>
        </div>

        <dl className="metrics-grid metrics-grid--two">
          <div>
            <dt>Current Version</dt>
            <dd>{update?.currentVersion || snapshot?.currentVersion || '—'}</dd>
          </div>
          <div>
            <dt>Install Method</dt>
            <dd>{update?.installMethod || snapshot?.installMethod || '—'}</dd>
          </div>
        </dl>

        <div className="actions">
          <button
            type="button"
            className="btn btn--forest"
            onClick={handleCheckUpdate}
            disabled={checkingUpdate || applyingUpdate}
          >
            {checkingUpdate ? 'Checking...' : 'Check for Updates'}
          </button>
          {update?.updateAvailable && update.canApply && (
            <button
              type="button"
              className="btn btn--olive"
              onClick={handleApplyUpdate}
              disabled={applyingUpdate}
            >
              {applyingUpdate ? 'Installing...' : `Install Update (${update.latestVersion})`}
            </button>
          )}
        </div>

        {updateError && (
          <div className="callout callout--rust" role="alert">
            <p>{updateError}</p>
          </div>
        )}

        {update && update.error && (
          <div className="callout callout--rust">
            <p>{update.error}</p>
          </div>
        )}

        {update && !update.error && !update.updateAvailable && (
          <div className="callout callout--forest" role="status">
            <p>
              Up to date on <strong>{update.currentVersion}</strong>
              {update.latestVersion ? ` (latest: ${update.latestVersion})` : ''}.
            </p>
          </div>
        )}

        {update && update.updateAvailable && (
          <div className="callout callout--gold" role="status">
            <p className="callout__title">
              Update available: {update.currentVersion} → {update.latestVersion}
            </p>
            {update.publishedAt && (
              <p className="mono-note">Published {update.publishedAt}</p>
            )}
            {update.releaseNotes && <p className="release-notes">{update.releaseNotes}</p>}
            {!update.canApply && update.manualCommand && (
              <div className="subblock subblock--tight">
                <div className="subblock__head">
                  <span className="mono-meta">Update manually</span>
                  <CopyButton text={update.manualCommand} label="Copy" copiedLabel="Copied" small />
                </div>
                <pre className="code-block">
                  <code>{update.manualCommand}</code>
                </pre>
              </div>
            )}
            {update.releaseUrl &&
              (() => {
                try {
                  const u = new URL(update.releaseUrl);
                  return u.protocol === 'https:' && u.hostname === 'github.com';
                } catch {
                  return false;
                }
              })() && (
              <p className="mono-note">
                <a
                  href={update.releaseUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-link"
                >
                  View release notes on GitHub
                </a>
              </p>
            )}
          </div>
        )}

        {applyResult && (
          <div
            className={`callout ${applyResult.applied ? 'callout--forest' : 'callout--rust'}`}
            role="status"
          >
            <p>{applyResult.message}</p>
            {applyResult.restartNeeded && (
              <p className="mono-note">Restart birdnet-mcp and connected MCP clients to use the new binary.</p>
            )}
          </div>
        )}
      </section>
    </div>
  );
}
