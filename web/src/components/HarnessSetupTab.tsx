import { useEffect, useState } from 'react';
import { api } from '../api';
import type { HarnessInfo, HarnessMode, InstallResult } from '../types';
import { CopyButton } from './CopyButton';

const MODE_LABELS: Record<HarnessMode, string> = {
  npx: 'npx (zero-install)',
  binary: 'Native binary',
};

export function HarnessSetupTab() {
  const [mode, setMode] = useState<HarnessMode>('npx');
  const [harnesses, setHarnesses] = useState<HarnessInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<string | null>(null);
  const [installingId, setInstallingId] = useState<string | null>(null);
  const [results, setResults] = useState<Record<string, InstallResult>>({});

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError(null);
    setPendingConfirm(null);
    api
      .listHarnesses(mode)
      .then((list) => {
        if (!active) return;
        setHarnesses(list);
      })
      .catch((err: Error) => {
        if (!active) return;
        setError(err.message);
        setHarnesses([]);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [mode]);

  const handleInstall = async (harness: HarnessInfo) => {
    setInstallingId(harness.id);
    setError(null);
    try {
      const res = await api.installHarness(harness.id, mode, true);
      setResults((prev) => ({ ...prev, [harness.id]: res }));
      setPendingConfirm(null);
      if (res.installed) {
        setHarnesses((prev) =>
          prev.map((h) => (h.id === harness.id ? { ...h, installed: true } : h)),
        );
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to install for ${harness.name}.`);
    } finally {
      setInstallingId(null);
    }
  };

  return (
    <div className="panel-stack">
      <section className="section">
        <div className="section__head">
          <h2>Harness Setup</h2>
          <div className="segmented" role="group" aria-label="Launch mode">
            {(['npx', 'binary'] as HarnessMode[]).map((m) => (
              <button
                key={m}
                type="button"
                className={`segmented__btn ${mode === m ? 'is-active' : ''}`}
                aria-pressed={mode === m}
                onClick={() => setMode(m)}
              >
                {MODE_LABELS[m]}
              </button>
            ))}
          </div>
        </div>
        <p className="section__lead">
          Choose how AI clients launch <code>birdnet-go-mcp</code>. Copy the config snippet for any
          client, or auto-install with an automatic backup where supported.
        </p>

        {error && (
          <div className="callout callout--rust" role="alert">
            <p className="callout__title">Error</p>
            <p>{error}</p>
          </div>
        )}

        {loading ? (
          <p className="muted-note">Generating client snippets...</p>
        ) : harnesses.length === 0 ? (
          <p className="muted-note">No client configurations returned by the server.</p>
        ) : (
          <div className="harness-grid">
            {harnesses.map((h) => {
              const result = results[h.id];
              const isConfirming = pendingConfirm === h.id;
              const isBusy = installingId === h.id;

              return (
                <article key={h.id} className="harness-card">
                  <header className="harness-card__head">
                    <div>
                      <h3>{h.name}</h3>
                      <p className="harness-card__desc">{h.description}</p>
                    </div>
                    <div className="harness-card__badges">
                      <span className="mono-badge">{h.transport}</span>
                      {h.installed && (
                        <span className="status-tag status-tag--ok">Installed</span>
                      )}
                    </div>
                  </header>

                  {h.configPath && (
                    <p className="harness-card__path">
                      <span>Target:</span> <code>{h.configPath}</code>
                    </p>
                  )}

                  <pre className="code-block">
                    <code>{h.snippet}</code>
                  </pre>

                  {h.secondarySnippet && (
                    <div className="subblock subblock--tight">
                      <div className="subblock__head">
                        <span className="mono-meta">
                          {h.secondaryLabel || 'Additional snippet'}
                        </span>
                        <CopyButton
                          text={h.secondarySnippet}
                          label="Copy"
                          copiedLabel="Copied"
                          small
                        />
                      </div>
                      <pre className="code-block">
                        <code>{h.secondarySnippet}</code>
                      </pre>
                    </div>
                  )}

                  <div className="harness-card__actions">
                    <CopyButton text={h.snippet} label="Copy Config" copiedLabel="Copied" />
                    {h.canAutoInstall && !isConfirming && (
                      <button
                        type="button"
                        className="btn btn--olive"
                        onClick={() => setPendingConfirm(h.id)}
                        disabled={isBusy}
                      >
                        {h.installed ? 'Re-install' : 'Auto-Install'}
                      </button>
                    )}
                  </div>

                  {isConfirming && (
                    <div className="confirm-bar" role="region" aria-label={`Confirm install for ${h.name}`}>
                      <p>
                        Back up the existing config file (if present) and write the{' '}
                        <strong>{h.name}</strong> entry?
                      </p>
                      <div className="actions">
                        <button
                          type="button"
                          className="btn btn--forest btn--compact"
                          onClick={() => handleInstall(h)}
                          disabled={isBusy}
                        >
                          {isBusy ? 'Installing...' : 'Back Up & Install'}
                        </button>
                        <button
                          type="button"
                          className="btn btn--quiet btn--compact"
                          onClick={() => setPendingConfirm(null)}
                          disabled={isBusy}
                        >
                          Cancel
                        </button>
                      </div>
                    </div>
                  )}

                  {h.installNote && !result && (
                    <p className="harness-card__note">{h.installNote}</p>
                  )}

                  {result && (
                    <div
                      className={`callout callout--compact ${
                        result.installed ? 'callout--forest' : 'callout--rust'
                      }`}
                      role="status"
                    >
                      <p>{result.message}</p>
                      {result.backupPath && (
                        <p className="mono-note">Backup saved to {result.backupPath}</p>
                      )}
                    </div>
                  )}
                </article>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
}
