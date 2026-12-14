import React, { useEffect, useMemo, useState } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Layers,
  Receipt,
  Ticket,
  Trash2,
  X,
} from 'lucide-react';
import { SlipLeg } from '../types';
import {
  MAX_PARLAY_LEGS,
  MIN_PARLAY_LEGS,
  calculateParlayMultiplier,
  calculateParlayPayout,
  calculateSinglePayout,
  formatAmericanOdds,
  formatParlayOdds,
  multiplierToAmerican,
} from '../utils/parlayMath';
import { CurrencyConfig, formatCurrency } from '../utils/currency';
import { useToast } from './Toast';

export interface SlipReceipt {
  kind: 'parlay' | 'straight';
  ticketId?: number;
  totalWager: number;
  potentialPayout: number;
  formattedOdds?: string;
  remainingBalance: number;
  legs: Array<{
    optionName: string;
    description: string;
    odds: number;
    wager?: number;
  }>;
}

interface BetSlipProps {
  legs: SlipLeg[];
  receipt: SlipReceipt | null;
  userPoints: number;
  submitting: boolean;
  currency?: CurrencyConfig;
  onRemoveLeg: (betId: number) => void;
  onClearAll: () => void;
  onDismissReceipt: () => void;
  onViewMyBets: () => void;
  onPlaceParlay: (amount: number) => Promise<boolean>;
  onPlaceStraightBets: (wagers: Array<{ betId: number; option: number; amount: number }>) => Promise<boolean>;
}

const QUICK_STAKES = [10, 25, 50, 100];

export const BetSlip: React.FC<BetSlipProps> = ({
  legs,
  receipt,
  userPoints,
  submitting,
  currency,
  onRemoveLeg,
  onClearAll,
  onDismissReceipt,
  onViewMyBets,
  onPlaceParlay,
  onPlaceStraightBets,
}) => {
  const toast = useToast();
  const [mode, setMode] = useState<'parlay' | 'straight'>('straight');
  const [parlayWager, setParlayWager] = useState<string>('');
  const [straightWagers, setStraightWagers] = useState<Record<number, string>>({});
  const [mobileOpen, setMobileOpen] = useState(false);

  const hasMultiOptionLeg = useMemo(
    () => legs.some((l) => l.isMultiOption),
    [legs]
  );

  // Auto-switch between Straight (1 leg) and Parlay (2+ legs) like DraftKings/FanDuel
  const prevLenRef = React.useRef(legs.length);
  useEffect(() => {
    const prev = prevLenRef.current;
    prevLenRef.current = legs.length;
    if (legs.length <= 1 || hasMultiOptionLeg) {
      setMode('straight');
    } else if (prev <= 1 && legs.length >= 2) {
      setMode('parlay');
    }
    if (legs.length === 0 && !receipt) {
      setMobileOpen(false);
    }
  }, [legs.length, receipt, hasMultiOptionLeg]);

  const maxWholePoints = Math.max(0, Math.floor(userPoints));

  const parlayMultiplier = useMemo(
    () => calculateParlayMultiplier(legs.map((l) => l.odds)),
    [legs]
  );
  const parlayAmerican = useMemo(
    () => multiplierToAmerican(parlayMultiplier),
    [parlayMultiplier]
  );

  const parsedParlayWager = parseInt(parlayWager || '0', 10) || 0;
  const parlayTotalPayout = calculateParlayPayout(parsedParlayWager, parlayMultiplier);
  const parlayProfit = Math.max(0, parlayTotalPayout - parsedParlayWager);

  const straightSummary = useMemo(() => {
    let totalWager = 0;
    let totalPayout = 0;
    let fundedCount = 0;
    for (const leg of legs) {
      const amt = parseInt(straightWagers[leg.betId] || '0', 10) || 0;
      if (amt > 0) {
        fundedCount++;
        totalWager += amt;
        totalPayout += calculateSinglePayout(amt, leg.odds);
      }
    }
    return {
      totalWager,
      totalPayout,
      totalProfit: Math.max(0, totalPayout - totalWager),
      fundedCount,
    };
  }, [legs, straightWagers]);

  const applyQuickParlayStake = (val: number) => {
    const clamped = Math.max(1, Math.min(maxWholePoints, val));
    setParlayWager(String(clamped));
  };

  const applyQuickStraightStake = (betId: number, val: number) => {
    const clamped = Math.max(1, Math.min(maxWholePoints, val));
    setStraightWagers((prev) => ({ ...prev, [betId]: String(clamped) }));
  };

  const handleSubmitParlay = async () => {
    if (legs.length < MIN_PARLAY_LEGS || legs.length > MAX_PARLAY_LEGS) {
      toast.error(`Select between ${MIN_PARLAY_LEGS} and ${MAX_PARLAY_LEGS} legs.`);
      return;
    }
    if (parsedParlayWager < 1) {
      toast.error('Enter a whole point wager amount.');
      return;
    }
    if (parsedParlayWager > userPoints) {
      toast.error(`Insufficient balance (available: ${formatCurrency(userPoints, currency)}).`);
      return;
    }
    const ok = await onPlaceParlay(parsedParlayWager);
    if (ok) {
      setParlayWager('');
      setStraightWagers({});
      // Keep mobile drawer open on the confirmation receipt!
    }
  };

  const handleSubmitStraight = async () => {
    const funded = legs
      .map((l) => ({
        betId: l.betId,
        option: l.option,
        amount: parseInt(straightWagers[l.betId] || '0', 10) || 0,
      }))
      .filter((w) => w.amount > 0);

    if (funded.length === 0) {
      toast.error('Enter a wager amount on at least one pick.');
      return;
    }
    const total = funded.reduce((s, w) => s + w.amount, 0);
    if (total > userPoints) {
      toast.error(`Total wager (${formatCurrency(total, currency)}) exceeds your balance (${formatCurrency(userPoints, currency)}).`);
      return;
    }
    const ok = await onPlaceStraightBets(funded);
    if (ok) {
      setStraightWagers({});
      setParlayWager('');
      // Keep mobile drawer open on the confirmation receipt!
    }
  };

  const showReceipt = Boolean(receipt && legs.length === 0);

  const slipBody = (
    <div className="pf-card overflow-hidden flex flex-col border border-[var(--pf-border)] shadow-sm">
      {/* Header */}
      <div
        className={`px-4 py-3 border-b border-[var(--pf-border)] flex items-center justify-between gap-2 ${
          showReceipt ? 'bg-green-50 dark:bg-pf-win/15' : 'bg-[var(--pf-card-alt)]'
        }`}
      >
        <div className="flex items-center gap-2 min-w-0">
          <div
            className={`w-7 h-7 rounded-md flex items-center justify-center shrink-0 ${
              showReceipt
                ? 'bg-pf-win text-white'
                : 'bg-primary-500/15 text-primary-500'
            }`}
          >
            {showReceipt ? <CheckCircle2 className="w-4 h-4" /> : <Receipt className="w-4 h-4" />}
          </div>
          <div className="flex items-center gap-2 min-w-0">
            <h3 className="pf-display text-sm font-bold tracking-wider truncate">
              {showReceipt
                ? receipt!.kind === 'parlay'
                  ? 'Parlay Placed!'
                  : receipt!.legs.length > 1
                  ? 'Bets Placed!'
                  : 'Bet Placed!'
                : 'Bet Slip'}
            </h3>
            {!showReceipt && (
              <span
                className={`px-1.5 py-0.5 rounded-full text-[11px] font-bold font-mono ${
                  legs.length > 0
                    ? 'bg-primary-500 text-white'
                    : 'bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]'
                }`}
              >
                {legs.length}
              </span>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {!showReceipt && legs.length > 0 && (
            <button
              type="button"
              onClick={() => {
                setParlayWager('');
                setStraightWagers({});
                onClearAll();
              }}
              className="inline-flex items-center gap-1 text-[11px] font-semibold text-[var(--pf-muted)] hover:text-red-500 transition cursor-pointer"
            >
              <Trash2 className="w-3 h-3" /> Clear
            </button>
          )}
          {showReceipt && (
            <button
              type="button"
              onClick={() => {
                setMobileOpen(false);
                onDismissReceipt();
              }}
              className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/10 text-[var(--pf-muted)] cursor-pointer"
              aria-label="Dismiss receipt"
            >
              <X className="w-4 h-4" />
            </button>
          )}
          {mobileOpen && !showReceipt && (
            <button
              type="button"
              onClick={() => setMobileOpen(false)}
              className="lg:hidden p-1 rounded hover:bg-[var(--pf-card)] text-[var(--pf-muted)] cursor-pointer"
              aria-label="Close bet slip"
            >
              <ChevronDown className="w-4 h-4" />
            </button>
          )}
        </div>
      </div>

      {showReceipt && receipt ? (
        <div className="p-4 space-y-3.5">
          <div className="rounded-lg border border-green-500/35 bg-green-50/70 dark:bg-pf-win/10 p-3 space-y-2.5">
            <div className="flex items-center justify-between gap-2 text-xs">
              <span className="font-bold text-green-800 dark:text-green-400">
                {receipt.kind === 'parlay'
                  ? `${receipt.legs.length}-Leg Parlay${receipt.ticketId ? ` #${receipt.ticketId}` : ''}`
                  : `${receipt.legs.length} Bet${receipt.legs.length === 1 ? '' : 's'}`}
              </span>
              {receipt.formattedOdds && (
                <span className="font-mono font-bold text-green-700 dark:text-green-400">
                  {receipt.formattedOdds}
                </span>
              )}
            </div>

            <div className="space-y-1.5 max-h-[210px] overflow-y-auto pr-0.5">
              {receipt.legs.map((leg, i) => (
                <div
                  key={`${leg.optionName}-${i}`}
                  className="rounded-md bg-[var(--pf-card)] border border-[var(--pf-border)] px-2.5 py-2 flex items-start justify-between gap-2"
                >
                  <div className="min-w-0">
                    <div className="text-xs font-bold text-[var(--pf-text)] truncate">
                      {leg.optionName}
                    </div>
                    <div className="text-[11px] text-[var(--pf-muted)] truncate">
                      {leg.description}
                    </div>
                  </div>
                  <div className="text-right shrink-0">
                    <div className="font-mono text-[11px] font-bold">
                      {formatAmericanOdds(leg.odds)}
                    </div>
                    {leg.wager != null && (
                      <div className="font-mono text-[10px] text-[var(--pf-muted)]">
                        {formatCurrency(leg.wager, currency)}
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>

            <div className="pt-2 border-t border-green-500/20 space-y-1 text-xs">
              <div className="flex items-center justify-between text-[var(--pf-muted)]">
                <span>Total Wagered</span>
                <span className="font-mono font-semibold text-[var(--pf-text)]">
                  {formatCurrency(receipt.totalWager, currency)}
                </span>
              </div>
              <div className="flex items-center justify-between font-bold text-sm">
                <span>Potential Payout</span>
                <span className="font-mono text-green-700 dark:text-green-400">
                  {formatCurrency(receipt.potentialPayout, currency)}
                </span>
              </div>
              <div className="flex items-center justify-between text-[11px] text-[var(--pf-muted)] pt-0.5">
                <span>Updated Balance</span>
                <span className="font-mono font-semibold text-[var(--pf-text)]">
                  {formatCurrency(receipt.remainingBalance, currency)}
                </span>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => {
                setMobileOpen(false);
                onDismissReceipt();
                onViewMyBets();
              }}
              className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-primary-500 hover:bg-primary-600 text-white text-xs font-bold py-2.5 px-3 transition cursor-pointer"
            >
              <Ticket className="w-3.5 h-3.5" /> View in My Bets
            </button>
            <button
              type="button"
              onClick={() => {
                setMobileOpen(false);
                onDismissReceipt();
              }}
              className="inline-flex items-center justify-center rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-xs font-bold py-2.5 px-3 transition cursor-pointer"
            >
              Keep Betting
            </button>
          </div>
        </div>
      ) : legs.length === 0 ? (
        <div className="p-6 text-center space-y-2">
          <div className="w-10 h-10 rounded-full bg-[var(--pf-card-alt)] border border-[var(--pf-border)] mx-auto flex items-center justify-center text-[var(--pf-muted)]">
            <Layers className="w-5 h-5" />
          </div>
          <div className="text-sm font-semibold">Your bet slip is empty</div>
          <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
            Click any odds tile on the board to place a <strong className="text-[var(--pf-text)]">Straight</strong> bet or combine{' '}
            <strong className="text-[var(--pf-text)]">2–{MAX_PARLAY_LEGS} picks</strong> into a{' '}
            <strong className="text-primary-500">Parlay</strong>.
          </p>
        </div>
      ) : (
        <div className="p-4 space-y-3.5">
          {/* Mode switcher when 2+ legs */}
          {legs.length >= MIN_PARLAY_LEGS && (
            <div className="space-y-2">
              <div className="grid grid-cols-2 rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs gap-0.5">
                <button
                  type="button"
                  disabled={hasMultiOptionLeg}
                  onClick={() => {
                    if (!hasMultiOptionLeg) setMode('parlay');
                  }}
                  className={`py-1.5 px-2.5 rounded-md font-bold transition ${
                    hasMultiOptionLeg
                      ? 'opacity-45 cursor-not-allowed text-[var(--pf-muted)]'
                      : mode === 'parlay'
                      ? 'bg-primary-500 text-white shadow-xs cursor-pointer'
                      : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer'
                  }`}
                >
                  Parlay ({legs.length} Legs)
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setMode('straight');
                  }}
                  className={`py-1.5 px-2.5 rounded-md font-bold transition cursor-pointer ${
                    mode === 'straight'
                      ? 'bg-primary-500 text-white shadow-xs'
                      : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  Straight ({legs.length})
                </button>
              </div>
              {hasMultiOptionLeg && (
                <div className="rounded-md bg-amber-50 dark:bg-amber-500/15 border border-amber-300 dark:border-amber-500/40 px-2.5 py-1.5 text-[11px] font-medium text-amber-900 dark:text-amber-200">
                  Multi-option bets (3+ outcomes) can only be placed as Straight bets.
                </div>
              )}
            </div>
          )}

          {/* Selected legs list */}
          <div className="space-y-2 max-h-[320px] overflow-y-auto pr-0.5">
            {legs.map((leg, idx) => {
              const singleAmt = parseInt(straightWagers[leg.betId] || '0', 10) || 0;
              const singlePayout = calculateSinglePayout(singleAmt, leg.odds);
              return (
                <div
                  key={leg.betId}
                  className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-2.5 space-y-2"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="text-[10px] font-bold font-mono text-[var(--pf-muted)]">
                          {idx + 1}.
                        </span>
                        <span className="text-xs font-bold text-[var(--pf-text)] truncate">
                          {leg.optionName}
                        </span>
                      </div>
                      <div className="text-[11px] text-[var(--pf-muted)] line-clamp-2 mt-0.5">
                        {leg.description}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <span
                        className={`px-1.5 py-0.5 rounded font-mono text-[11px] font-bold ${
                          leg.odds > 0
                            ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                            : 'bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-text)]'
                        }`}
                      >
                        {formatAmericanOdds(leg.odds)}
                      </span>
                      <button
                        type="button"
                        onClick={() => onRemoveLeg(leg.betId)}
                        className="p-0.5 rounded text-[var(--pf-muted)] hover:text-red-500 hover:bg-red-500/10 transition cursor-pointer"
                        aria-label={`Remove ${leg.optionName}`}
                      >
                        <X className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>

                  {mode === 'straight' && (
                    <div className="space-y-1.5 pt-1 border-t border-[var(--pf-border)]">
                      <div className="flex items-center gap-2">
                        <div className="relative flex-1">
                          <input
                            type="number"
                            min={1}
                            step={1}
                            value={straightWagers[leg.betId] || ''}
                            onChange={(e) => {
                              setStraightWagers((prev) => ({ ...prev, [leg.betId]: e.target.value }));
                            }}
                            placeholder={`Wager (${currency?.currencyName?.trim() || 'pts'})`}
                            className="pf-input w-full px-2.5 py-1.5 text-xs font-mono"
                          />
                        </div>
                        <div className="text-right shrink-0 min-w-[82px]">
                          <div className="text-[10px] uppercase tracking-wider text-[var(--pf-muted)]">
                            Payout
                          </div>
                          <div className="text-xs font-bold font-mono text-green-600 dark:text-green-400">
                            {singlePayout > 0 ? formatCurrency(singlePayout, currency) : '—'}
                          </div>
                        </div>
                      </div>
                      {legs.length === 1 && (
                        <div className="flex flex-wrap gap-1">
                          {QUICK_STAKES.map((amt) => (
                            <button
                              key={amt}
                              type="button"
                              disabled={maxWholePoints < 1}
                              onClick={() => applyQuickStraightStake(leg.betId, amt)}
                              className="px-2 py-0.5 rounded text-[10px] font-mono font-semibold border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 hover:text-primary-500 transition cursor-pointer disabled:opacity-40"
                            >
                              {amt}
                            </button>
                          ))}
                          <button
                            type="button"
                            disabled={maxWholePoints < 1}
                            onClick={() => applyQuickStraightStake(leg.betId, maxWholePoints)}
                            className="px-2 py-0.5 rounded text-[10px] font-mono font-semibold border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 hover:text-primary-500 transition cursor-pointer disabled:opacity-40"
                          >
                            MAX
                          </button>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>

          {legs.length === 1 && (
            <div className="rounded-md bg-primary-500/8 border border-primary-500/20 px-3 py-2 text-[11px] text-[var(--pf-muted)]">
              Pick <strong className="text-primary-500">1+ more bet</strong> on the board to unlock a{' '}
              <strong className="text-[var(--pf-text)]">Parlay</strong> with multiplied odds.
            </div>
          )}

          {/* Parlay odds & unified wager box */}
          {mode === 'parlay' && legs.length >= MIN_PARLAY_LEGS && (
            <div className="rounded-lg border border-primary-500/35 bg-primary-500/5 p-3 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <span className="pf-micro text-primary-500">
                  {legs.length}-Leg Parlay Odds
                </span>
                <span className="font-mono text-sm font-bold text-green-700 dark:text-green-400">
                  {formatParlayOdds(parlayMultiplier)}
                </span>
              </div>

              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-[11px]">
                  <label className="font-semibold text-[var(--pf-muted)]">Wager Amount</label>
                  <span className="font-mono text-[var(--pf-muted)]">
                    Bal: {formatCurrency(userPoints, currency)}
                  </span>
                </div>
                <input
                  type="number"
                  min={1}
                  step={1}
                  value={parlayWager}
                  onChange={(e) => {
                    setParlayWager(e.target.value);
                  }}
                  placeholder={`Enter ${currency?.currencyName?.trim() || 'points'} to wager...`}
                  className="pf-input w-full px-3 py-2 text-sm font-mono font-semibold"
                />
                <div className="grid grid-cols-6 gap-1">
                  {QUICK_STAKES.map((amt) => (
                    <button
                      key={amt}
                      type="button"
                      disabled={maxWholePoints < 1}
                      onClick={() => applyQuickParlayStake(amt)}
                      className="py-1 rounded text-[10px] font-mono font-semibold border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 hover:text-primary-500 transition cursor-pointer disabled:opacity-40"
                    >
                      {amt}
                    </button>
                  ))}
                  <button
                    type="button"
                    disabled={maxWholePoints < 4}
                    onClick={() => applyQuickParlayStake(Math.floor(maxWholePoints * 0.25))}
                    className="py-1 rounded text-[10px] font-mono font-semibold border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 hover:text-primary-500 transition cursor-pointer disabled:opacity-40"
                  >
                    25%
                  </button>
                  <button
                    type="button"
                    disabled={maxWholePoints < 1}
                    onClick={() => applyQuickParlayStake(maxWholePoints)}
                    className="py-1 rounded text-[10px] font-mono font-semibold border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 hover:text-primary-500 transition cursor-pointer disabled:opacity-40"
                  >
                    MAX
                  </button>
                </div>
              </div>

              <div className="pt-2 border-t border-[var(--pf-border)] space-y-1 text-xs">
                <div className="flex items-center justify-between text-[var(--pf-muted)]">
                  <span>Est. Profit</span>
                  <span className="font-mono">
                    {parsedParlayWager > 0
                      ? `+${formatCurrency(parlayProfit, currency)}`
                      : '—'}
                  </span>
                </div>
                <div className="flex items-center justify-between font-bold text-sm">
                  <span>Total Payout</span>
                  <span className="font-mono text-green-600 dark:text-green-400">
                    {parsedParlayWager > 0
                      ? formatCurrency(parlayTotalPayout, currency)
                      : '—'}
                  </span>
                </div>
              </div>
            </div>
          )}

          {/* Straight summary */}
          {mode === 'straight' && (
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-1 text-xs">
              <div className="flex items-center justify-between text-[var(--pf-muted)]">
                <span>Total Wager ({straightSummary.fundedCount} bet{straightSummary.fundedCount === 1 ? '' : 's'})</span>
                <span className="font-mono font-semibold text-[var(--pf-text)]">
                  {formatCurrency(straightSummary.totalWager, currency)}
                </span>
              </div>
              <div className="flex items-center justify-between font-bold text-sm">
                <span>Est. Total Payout</span>
                <span className="font-mono text-green-600 dark:text-green-400">
                  {straightSummary.totalPayout > 0
                    ? formatCurrency(straightSummary.totalPayout, currency)
                    : '—'}
                </span>
              </div>
            </div>
          )}

          {/* Primary Submit CTA */}
          {mode === 'parlay' && legs.length >= MIN_PARLAY_LEGS ? (
            <button
              type="button"
              disabled={submitting || parsedParlayWager < 1 || parsedParlayWager > userPoints}
              onClick={handleSubmitParlay}
              className="w-full rounded-lg bg-primary-500 hover:bg-primary-600 text-white text-sm font-bold py-2.5 px-4 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed shadow-xs"
            >
              {submitting
                ? 'Placing Parlay...'
                : parsedParlayWager > 0
                ? `Place ${legs.length}-Leg Parlay • Win ${formatCurrency(parlayTotalPayout, currency)}`
                : `Place ${legs.length}-Leg Parlay`}
            </button>
          ) : (
            <button
              type="button"
              disabled={
                submitting ||
                straightSummary.fundedCount === 0 ||
                straightSummary.totalWager > userPoints
              }
              onClick={handleSubmitStraight}
              className="w-full rounded-lg bg-pf-win hover:bg-green-700 text-white text-sm font-bold py-2.5 px-4 transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed shadow-xs"
            >
              {submitting
                ? 'Placing Wager...'
                : straightSummary.fundedCount > 1
                ? `Place ${straightSummary.fundedCount} Bets (${formatCurrency(straightSummary.totalWager, currency)})`
                : straightSummary.fundedCount === 1
                ? `Place Bet (${formatCurrency(straightSummary.totalWager, currency)})`
                : 'Enter Wager to Place Bet'}
            </button>
          )}
        </div>
      )}
    </div>
  );

  const showMobileBar = legs.length > 0 || showReceipt;

  return (
    <>
      {/* Desktop sticky sidebar */}
      <div className="hidden lg:block lg:sticky lg:top-4">{slipBody}</div>

      {/* Mobile floating sticky bar + expandable bottom drawer */}
      {showMobileBar && (
        <div className="lg:hidden">
          {mobileOpen && (
            <div
              className="fixed inset-0 z-40 bg-black/60 backdrop-blur-[1px]"
              onClick={() => {
                setMobileOpen(false);
                if (showReceipt) onDismissReceipt();
              }}
            />
          )}
          <div className="fixed bottom-0 inset-x-0 z-50 px-3 pb-3 pt-1 pointer-events-none">
            <div className="max-w-lg mx-auto pointer-events-auto">
              {mobileOpen ? (
                <div className="max-h-[82vh] overflow-y-auto rounded-xl shadow-2xl">
                  {slipBody}
                </div>
              ) : showReceipt && receipt ? (
                <button
                  type="button"
                  onClick={() => setMobileOpen(true)}
                  className="w-full rounded-xl bg-pf-win hover:bg-green-700 text-white px-4 py-3 shadow-xl flex items-center justify-between gap-3 cursor-pointer"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <CheckCircle2 className="w-5 h-5 shrink-0" />
                    <div className="text-left min-w-0">
                      <div className="text-xs font-bold uppercase tracking-wider">
                        {receipt.kind === 'parlay' ? 'Parlay Placed!' : 'Bet Placed!'}
                      </div>
                      <div className="text-[11px] text-white/90 truncate">
                        Wagered {formatCurrency(receipt.totalWager, currency)} • To Win{' '}
                        {formatCurrency(receipt.potentialPayout, currency)}
                      </div>
                    </div>
                  </div>
                  <span className="text-xs font-bold shrink-0">View Receipt</span>
                </button>
              ) : (
                <button
                  type="button"
                  onClick={() => setMobileOpen(true)}
                  className="w-full rounded-xl bg-primary-500 hover:bg-primary-600 text-white px-4 py-3 shadow-xl flex items-center justify-between gap-3 cursor-pointer"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <span className="w-6 h-6 rounded-full bg-white/20 font-mono text-xs font-bold flex items-center justify-center shrink-0">
                      {legs.length}
                    </span>
                    <div className="text-left min-w-0">
                      <div className="text-xs font-bold uppercase tracking-wider">
                        {legs.length >= MIN_PARLAY_LEGS ? `${legs.length}-Leg Parlay Slip` : 'Bet Slip'}
                      </div>
                      <div className="text-[11px] text-white/85 truncate">
                        {legs.length >= MIN_PARLAY_LEGS
                          ? `Combined: ${parlayAmerican > 0 ? `+${parlayAmerican}` : parlayAmerican} (${parlayMultiplier.toFixed(2)}x)`
                          : `${legs[0].optionName} (${formatAmericanOdds(legs[0].odds)})`}
                      </div>
                    </div>
                  </div>
                  <div className="inline-flex items-center gap-1 text-xs font-bold shrink-0">
                    Open Slip <ChevronUp className="w-4 h-4" />
                  </div>
                </button>
              )}
            </div>
          </div>
        </div>
      )}
    </>
  );
};
