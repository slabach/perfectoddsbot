import React, { useMemo } from 'react';
import { CheckCircle2, Clock, Layers, Shield, Ticket, XCircle } from 'lucide-react';
import { ParlayTicketDTO, StraightTicketDTO } from '../types';
import { CurrencyConfig, formatCurrency } from '../utils/currency';
import { formatAmericanOdds } from '../utils/parlayMath';

export type TicketStatusFilter = 'open' | 'settled' | 'all';
export type TicketTypeFilter = 'all' | 'straight' | 'parlays';

interface MyBetsPanelProps {
  straightBets: StraightTicketDTO[];
  parlays: ParlayTicketDTO[];
  loading: boolean;
  statusFilter: TicketStatusFilter;
  typeFilter: TicketTypeFilter;
  currency?: CurrencyConfig;
  onJumpToBoard: () => void;
}

type UnifiedTicket =
  | { kind: 'parlay'; id: string; createdAt: number; isOpen: boolean; data: ParlayTicketDTO }
  | { kind: 'straight'; id: string; createdAt: number; isOpen: boolean; data: StraightTicketDTO };

export const MyBetsPanel: React.FC<MyBetsPanelProps> = ({
  straightBets,
  parlays,
  loading,
  statusFilter,
  typeFilter,
  currency,
  onJumpToBoard,
}) => {
  const filteredTickets = useMemo<UnifiedTicket[]>(() => {
    const list: UnifiedTicket[] = [];
    for (const p of parlays) {
      const isOpen = p.status === 'pending' || p.status === 'partial';
      list.push({
        kind: 'parlay',
        id: `p-${p.id}`,
        createdAt: new Date(p.createdAt).getTime() || 0,
        isOpen,
        data: p,
      });
    }
    for (const s of straightBets) {
      const isOpen = s.status !== 'resolved';
      list.push({
        kind: 'straight',
        id: `s-${s.id}`,
        createdAt: new Date(s.createdAt).getTime() || 0,
        isOpen,
        data: s,
      });
    }
    list.sort((a, b) => b.createdAt - a.createdAt);

    return list.filter((t) => {
      if (statusFilter === 'open' && !t.isOpen) return false;
      if (statusFilter === 'settled' && t.isOpen) return false;
      if (typeFilter === 'straight' && t.kind !== 'straight') return false;
      if (typeFilter === 'parlays' && t.kind !== 'parlay') return false;
      return true;
    });
  }, [parlays, straightBets, statusFilter, typeFilter]);

  if (loading && straightBets.length === 0 && parlays.length === 0) {
    return (
      <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">
        Loading your bets &amp; parlays...
      </div>
    );
  }

  if (filteredTickets.length === 0) {
    return (
      <div className="pf-card p-10 text-center space-y-3">
        <div className="w-10 h-10 rounded-full bg-[var(--pf-card-alt)] border border-[var(--pf-border)] mx-auto flex items-center justify-center text-[var(--pf-muted)]">
          <Ticket className="w-5 h-5" />
        </div>
        <div className="text-sm font-semibold">
          {statusFilter === 'open'
            ? 'No open bets or parlays right now'
            : 'No matching betting tickets'}
        </div>
        <p className="text-xs text-[var(--pf-muted)]">
          {statusFilter === 'open'
            ? 'Head to the Odds Board to place a straight bet or build a multi-leg parlay.'
            : 'Try switching your status or ticket type filter above.'}
        </p>
        {statusFilter === 'open' && (
          <button
            type="button"
            onClick={onJumpToBoard}
            className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 transition cursor-pointer"
          >
            Browse Odds Board
          </button>
        )}
      </div>
    );
  }

  const renderTicketCard = (ticket: UnifiedTicket) => {
    if (ticket.kind === 'parlay') {
      const p = ticket.data;
      const isWon = p.status === 'won';
      const isLost = p.status === 'lost';
      const isPartial = p.status === 'partial';
      const totalLegs = p.legs.length;

      const statusBadge = isWon
        ? {
            label: 'Won',
            cls: 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400',
            border: 'border-l-pf-win',
          }
        : isLost
        ? {
            label: 'Lost',
            cls: 'bg-red-100 dark:bg-pf-loss/20 text-red-800 dark:text-red-400',
            border: 'border-l-pf-loss',
          }
        : isPartial
        ? {
            label: `${p.wonLegs}/${totalLegs} Won`,
            cls: 'bg-amber-100 dark:bg-pf-heat/20 text-amber-800 dark:text-amber-300',
            border: 'border-l-pf-heat',
          }
        : {
            label: 'Open',
            cls: 'bg-primary-500/15 text-primary-600 dark:text-primary-400',
            border: 'border-l-primary-500',
          };

      return (
        <div
          key={ticket.id}
          className={`pf-card border-l-4 ${statusBadge.border} p-4 flex flex-col gap-3`}
        >
          <div className="space-y-2.5">
            {/* Ticket Header */}
            <div className="flex items-start justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-primary-500/15 text-primary-500">
                  <Layers className="w-3 h-3" /> {totalLegs}-Leg Parlay
                </span>
                <span className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${statusBadge.cls}`}>
                  {statusBadge.label}
                </span>
                {p.insured && (
                  <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-amber-500/15 text-amber-600 dark:text-amber-300">
                    <Shield className="w-3 h-3" /> Insured
                  </span>
                )}
              </div>
              <span className="font-mono text-xs font-bold text-green-700 dark:text-green-400 shrink-0">
                {p.formattedOdds}
              </span>
            </div>

            {/* Progress bar when active */}
            {(p.status === 'pending' || p.status === 'partial') && totalLegs > 0 && (
              <div className="space-y-1">
                <div className="h-1.5 w-full rounded-full bg-[var(--pf-card-alt)] overflow-hidden flex gap-0.5">
                  {p.legs.map((leg) => (
                    <div
                      key={leg.id}
                      className={`flex-1 rounded-full ${
                        leg.resolved
                          ? leg.won
                            ? 'bg-pf-win'
                            : 'bg-pf-loss'
                          : 'bg-[var(--pf-divider)]'
                      }`}
                    />
                  ))}
                </div>
                <div className="text-[11px] text-[var(--pf-muted)]">
                  {p.wonLegs} won • {p.pendingLegs} pending
                  {p.lostLegs > 0 ? ` • ${p.lostLegs} lost` : ''}
                </div>
              </div>
            )}

            {/* Legs checklist */}
            <div className="space-y-1.5">
              {p.legs.map((leg) => {
                const legState = leg.resolved ? (leg.won ? 'won' : 'lost') : 'pending';
                return (
                  <div
                    key={leg.id}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-2.5 py-1.5 flex items-start justify-between gap-2"
                  >
                    <div className="flex items-start gap-2 min-w-0">
                      {legState === 'won' ? (
                        <CheckCircle2 className="w-4 h-4 text-green-500 shrink-0 mt-0.5" />
                      ) : legState === 'lost' ? (
                        <XCircle className="w-4 h-4 text-red-500 shrink-0 mt-0.5" />
                      ) : (
                        <Clock className="w-4 h-4 text-[var(--pf-muted)] shrink-0 mt-0.5" />
                      )}
                      <div className="min-w-0">
                        <div className="text-xs font-bold text-[var(--pf-text)] truncate">
                          {leg.selectedOptionName}
                        </div>
                        <div className="text-[11px] text-[var(--pf-muted)] truncate">
                          {leg.description}
                        </div>
                      </div>
                    </div>
                    <span className="font-mono text-[11px] font-semibold text-[var(--pf-muted)] shrink-0">
                      {formatAmericanOdds(leg.americanOdds)}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>

          {/* Ticket Footer */}
          <div className="pt-2.5 border-t border-[var(--pf-border)] flex items-center justify-between gap-2 text-xs">
            <div>
              <span className="text-[var(--pf-muted)]">Wager: </span>
              <span className="font-mono font-bold">{formatCurrency(p.amount, currency)}</span>
            </div>
            <div className="text-right">
              <span className="text-[var(--pf-muted)]">
                {isWon ? 'Paid: ' : isLost ? 'Payout: ' : 'To Win: '}
              </span>
              <span
                className={`font-mono font-bold ${
                  isLost
                    ? 'text-red-500 line-through'
                    : 'text-green-600 dark:text-green-400'
                }`}
              >
                {formatCurrency(p.potentialPayout, currency)}
              </span>
            </div>
          </div>
        </div>
      );
    }

    // Straight bet ticket
    const s = ticket.data;
    const isOpen = s.status === 'open';
    const isLocked = s.status === 'locked';
    return (
      <div
        key={ticket.id}
        className={`pf-card border-l-4 ${
          isOpen
            ? 'border-l-pf-win'
            : isLocked
            ? 'border-l-pf-heat'
            : 'border-l-tertiary-500'
        } p-4 flex flex-col gap-3`}
      >
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
                Straight
              </span>
              <span
                className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                  isOpen
                    ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                    : isLocked
                    ? 'bg-amber-100 dark:bg-pf-heat/20 text-amber-800 dark:text-amber-300'
                    : 'bg-tertiary-700 text-tertiary-200'
                }`}
              >
                {isOpen ? 'Open' : isLocked ? 'In Progress' : 'Settled'}
              </span>
              {s.betType !== 'custom' && (
                <span className="text-[10px] font-bold uppercase px-2 py-0.5 rounded bg-blue-500/15 text-blue-500 dark:text-blue-400">
                  {s.betType === 'rating-ou' ? 'Rating O/U' : s.betType === 'mma' ? 'UFC' : s.betType.toUpperCase()}
                </span>
              )}
            </div>
            <span className="font-mono text-xs font-bold text-[var(--pf-text)]">
              {formatAmericanOdds(s.odds)}
            </span>
          </div>

          <div>
            <div className="text-sm font-bold text-[var(--pf-text)]">{s.optionName}</div>
            <div className="text-xs text-[var(--pf-muted)] mt-0.5">{s.description}</div>
          </div>
        </div>

        <div className="pt-2.5 border-t border-[var(--pf-border)] flex items-center justify-between gap-2 text-xs">
          <div>
            <span className="text-[var(--pf-muted)]">Wager: </span>
            <span className="font-mono font-bold">{formatCurrency(s.amount, currency)}</span>
          </div>
          <div className="text-right">
            <span className="text-[var(--pf-muted)]">
              {s.status === 'resolved' ? 'Est. Payout: ' : 'To Win: '}
            </span>
            <span className="font-mono font-bold text-green-600 dark:text-green-400">
              {formatCurrency(s.potentialPayout, currency)}
            </span>
          </div>
        </div>
      </div>
    );
  };

  // Balanced 2-column masonry for desktop (xl+) so short straight bets stack cleanly beside tall parlays
  const [leftCol, rightCol] = (() => {
    const left: UnifiedTicket[] = [];
    const right: UnifiedTicket[] = [];
    let leftWeight = 0;
    let rightWeight = 0;
    for (const t of filteredTickets) {
      const weight = t.kind === 'parlay' ? 1.4 + t.data.legs.length * 0.65 : 1.0;
      if (leftWeight <= rightWeight) {
        left.push(t);
        leftWeight += weight;
      } else {
        right.push(t);
        rightWeight += weight;
      }
    }
    return [left, right];
  })();

  return (
    <>
      {/* Mobile / tablet: chronological single-column stack */}
      <div className="xl:hidden space-y-3.5">
        {filteredTickets.map(renderTicketCard)}
      </div>

      {/* Desktop (xl+): balanced 2-column masonry, zero stretched cards */}
      <div className="hidden xl:grid xl:grid-cols-2 gap-4 items-start">
        <div className="space-y-4">{leftCol.map(renderTicketCard)}</div>
        <div className="space-y-4">{rightCol.map(renderTicketCard)}</div>
      </div>
    </>
  );
};
