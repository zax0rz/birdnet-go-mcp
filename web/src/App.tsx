import { useState } from 'react';
import { ActivityUpdatesTab } from './components/ActivityUpdatesTab';
import { HarnessSetupTab } from './components/HarnessSetupTab';
import { StationConfigTab } from './components/StationConfigTab';

type TabId = 'station' | 'harnesses' | 'activity';

const TABS: { id: TabId; label: string }[] = [
  { id: 'station', label: 'Station & Config' },
  { id: 'harnesses', label: 'Harness Setup' },
  { id: 'activity', label: 'Activity & Updates' },
];

export function App() {
  const [activeTab, setActiveTab] = useState<TabId>('station');

  return (
    <div className="mat">
      <main className="postcard" aria-label="birdnet-go-mcp local console">
        <header className="ledger rise" style={{ '--i': 0 } as React.CSSProperties}>
          <span className="ledger__left">birdnet-go-mcp</span>
          <span className="ledger__right">local field console</span>
        </header>

        <div className="masthead rise" style={{ '--i': 1 } as React.CSSProperties}>
          <img
            src="/icon.svg"
            alt="birdz0rz songbird perched on a waveform beneath a flat gold sun"
            className="masthead__mark"
            width={72}
            height={72}
          />
          <div className="masthead__text">
            <h1 className="wordmark">
              birdz<span className="zero">0</span>rz
            </h1>
            <p className="tagline">a birdnet go mcp server</p>
          </div>
        </div>

        <nav
          className="tabs rise"
          style={{ '--i': 2 } as React.CSSProperties}
          role="tablist"
          aria-label="Console sections"
        >
          {TABS.map((tab) => {
            const selected = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                id={`tab-${tab.id}`}
                aria-selected={selected}
                aria-controls={`panel-${tab.id}`}
                className={`tabs__btn ${selected ? 'is-active' : ''}`}
                onClick={() => setActiveTab(tab.id)}
              >
                {tab.label}
              </button>
            );
          })}
        </nav>

        <div
          className="postcard__body rise"
          style={{ '--i': 3 } as React.CSSProperties}
          role="tabpanel"
          id={`panel-${activeTab}`}
          aria-labelledby={`tab-${activeTab}`}
        >
          {activeTab === 'station' && <StationConfigTab />}
          {activeTab === 'harnesses' && <HarnessSetupTab />}
          {activeTab === 'activity' && <ActivityUpdatesTab />}
        </div>

        <footer className="postcard__foot">
          <span>Bound to localhost · Read-only MCP tools</span>
          <a
            href="https://github.com/zax0rz/birdnet-go-mcp"
            target="_blank"
            rel="noopener noreferrer"
            className="text-link"
          >
            zax0rz/birdnet-go-mcp
          </a>
        </footer>
      </main>
    </div>
  );
}
