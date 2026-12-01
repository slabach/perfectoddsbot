import React, { useEffect, useState } from 'react';
import { Sparkles } from 'lucide-react';
import { apiFetch } from '../../api';
import { CardHistoryItem, CardInventoryItem } from '../../types';

interface Props {
  guildId: string;
}

export const CardsTab: React.FC<Props> = ({ guildId }) => {
  const [inventory, setInventory] = useState<CardInventoryItem[]>([]);
  const [history, setHistory] = useState<CardHistoryItem[]>([]);
  const [config, setConfig] = useState<any>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setLoading(true);
    setError(null);
    apiFetch<{ inventory: CardInventoryItem[]; history: CardHistoryItem[]; config: any }>(
      `/api/guilds/${guildId}/cards`
    )
      .then((res) => {
        setInventory(res.inventory || []);
        setHistory(res.history || []);
        setConfig(res.config || null);
      })
      .catch((e: any) => setError(e.message || 'Failed to load cards'))
      .finally(() => setLoading(false));
  }, [guildId]);

  if (loading) return <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading cards...</div>;
  if (error) return <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">{error}</div>;

  return (
    <div className="space-y-5">
      {config && (
        <div className="pf-card p-4 flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="pf-micro text-[var(--pf-muted)]">Card Deck Status</div>
            <div className="text-sm font-semibold mt-0.5">
              Drawing: {config.cardDrawingEnabled ? 'Enabled' : 'Disabled'} • Base Cost: {config.cardDrawCost} pts •
              Pool: {config.pool} pts
            </div>
          </div>
          <div className="flex flex-wrap gap-2 text-xs">
            {[
              { name: 'Tarot', on: config.tarotExpansion },
              { name: 'Collegiate', on: config.collegiateExpansion },
              { name: 'Syndicate', on: config.syndicateExpansion },
            ].map((exp) => (
              <span
                key={exp.name}
                className={`px-2.5 py-1 rounded font-semibold ${
                  exp.on ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400' : 'bg-tertiary-700 text-tertiary-200 dark:text-[var(--pf-muted)]'
                }`}
              >
                {exp.name}: {exp.on ? 'ON' : 'OFF'}
              </span>
            ))}
          </div>
        </div>
      )}

      <div>
        <div className="pf-micro text-[var(--pf-muted)] mb-2">Your Hand ({inventory.length})</div>
        {inventory.length === 0 ? (
          <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
            <Sparkles className="w-6 h-6 mx-auto mb-2 opacity-50" />
            Your hand is empty. Draw cards in Discord with <code>/draw-card</code> or buy from <code>/store</code>.
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
            {inventory.map((c) => (
              <div key={c.id} className="pf-card p-4 space-y-1.5 border-l-4 border-l-primary-500">
                <div className="flex items-center justify-between gap-2">
                  <h4 className="font-semibold text-sm">{c.name || c.code}</h4>
                  <span className="text-[10px] uppercase font-bold px-2 py-0.5 rounded bg-tertiary-700 text-tertiary-200">
                    {c.rarity || 'Card'}
                  </span>
                </div>
                <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{c.description}</p>
                {c.expansion && <div className="text-[11px] text-primary-400">Expansion: {c.expansion}</div>}
              </div>
            ))}
          </div>
        )}
      </div>

      <div>
        <div className="pf-micro text-[var(--pf-muted)] mb-2">Recent Affecting Card Activity</div>
        {history.length === 0 ? (
          <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">No recent card plays recorded.</div>
        ) : (
          <div className="pf-card divide-y divide-[var(--pf-border)]">
            {history.map((h) => (
              <div key={h.ID} className="px-3.5 sm:px-4 py-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs">
                <div>
                  <span className="font-semibold text-primary-400">{h.CardName}</span>
                  {h.PointsDelta !== 0 && (
                    <span className={`ml-2 font-mono ${h.PointsDelta > 0 ? 'text-green-400' : 'text-red-400'}`}>
                      {h.PointsDelta > 0 ? `+${h.PointsDelta}` : h.PointsDelta} pts
                    </span>
                  )}
                </div>
                <span className="text-[11px] sm:text-xs text-[var(--pf-muted)] font-mono">{new Date(h.CreatedAt).toLocaleString()}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
