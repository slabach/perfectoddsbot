import React, { useEffect, useState } from 'react';
import { Sparkles } from 'lucide-react';
import { apiFetch } from '../../api';
import { CardHistoryItem, CardInventoryItem } from '../../types';

interface Props {
  guildId: string;
}

function renderInlineMarkdown(text: string): React.ReactNode {
  const parts = text.split(/(\*\*[^*]+\*\*)/g);
  return parts.map((part, idx) => {
    if (part.startsWith('**') && part.endsWith('**') && part.length > 4) {
      return (
        <strong key={idx} className="font-semibold text-[var(--pf-text)]">
          {part.slice(2, -2)}
        </strong>
      );
    }
    return <React.Fragment key={idx}>{part}</React.Fragment>;
  });
}

function formatPts(val: number): string {
  return Number.isInteger(val) ? val.toLocaleString() : val.toLocaleString(undefined, { maximumFractionDigits: 1 });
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
                <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{renderInlineMarkdown(c.description || '')}</p>
                {c.expansion && <div className="text-[11px] text-primary-500 dark:text-primary-400">Expansion: {c.expansion}</div>}
              </div>
            ))}
          </div>
        )}
      </div>

      <div>
        <div className="pf-micro text-[var(--pf-muted)] mb-2">Recent Affecting Card Activity</div>
        {history.length === 0 ? (
          <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">
            No one else&apos;s cards have affected you recently.
          </div>
        ) : (
          <div className="pf-card divide-y divide-[var(--pf-border)]">
            {history.map((h) => (
              <div
                key={h.id}
                className="px-3.5 sm:px-4 py-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs"
              >
                <div className="min-w-0 flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span>
                    <strong className="font-semibold text-[var(--pf-text)]">{h.playedByUsername}</strong>{' '}
                    <span className="text-[var(--pf-muted)]">played</span>{' '}
                    <span className="font-semibold text-primary-600 dark:text-primary-400">{h.cardName}</span>
                  </span>
                  {h.pointsDelta !== 0 && (
                    <span
                      className={`font-mono font-semibold ${
                        h.pointsDelta > 0
                          ? 'text-green-700 dark:text-green-400'
                          : 'text-red-700 dark:text-red-400'
                      }`}
                    >
                      {h.pointsDelta > 0 ? `+${formatPts(h.pointsDelta)}` : formatPts(h.pointsDelta)} pts
                    </span>
                  )}
                  {h.pointsDelta !== 0 && (h.pointsBefore !== 0 || h.pointsAfter !== 0) && (
                    <span className="font-mono text-[11px] text-[var(--pf-muted)]">
                      ({formatPts(h.pointsBefore)} &rarr; {formatPts(h.pointsAfter)})
                    </span>
                  )}
                  {h.handCardsGained && h.handCardsGained.length > 0 && (
                    <span className="text-[11px] px-1.5 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
                      Gained: {h.handCardsGained.join(', ')}
                    </span>
                  )}
                  {h.handCardsLost && h.handCardsLost.length > 0 && (
                    <span className="text-[11px] px-1.5 py-0.5 rounded bg-red-100/80 dark:bg-pf-loss/15 text-red-800 dark:text-red-400 font-medium">
                      Lost: {h.handCardsLost.join(', ')}
                    </span>
                  )}
                  {h.betsResolved && h.betsResolved.length > 0 && (
                    <span className="text-[11px] px-1.5 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400 font-medium">
                      Bets resolved
                    </span>
                  )}
                </div>
                <span className="text-[11px] sm:text-xs text-[var(--pf-muted)] font-mono shrink-0">
                  {new Date(h.createdAt).toLocaleString()}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
