import React, { useEffect, useState } from 'react';
import { CheckCircle2, Coins, Plus } from 'lucide-react';
import { apiFetch } from '../../api';
import { BetDTO } from '../../types';

interface Props {
  guildId: string;
  isAdmin: boolean;
}

export const BettingTab: React.FC<Props> = ({ guildId, isAdmin }) => {
  const [bets, setBets] = useState<BetDTO[]>([]);
  const [userPoints, setUserPoints] = useState<number>(0);
  const [loading, setLoading] = useState(true);
  const [wagerAmounts, setWagerAmounts] = useState<Record<number, string>>({});
  const [banner, setBanner] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Admin create bet form
  const [desc, setDesc] = useState('');
  const [opt1, setOpt1] = useState('');
  const [opt2, setOpt2] = useState('');
  const [odds1, setOdds1] = useState('-110');
  const [odds2, setOdds2] = useState('-110');

  const load = async () => {
    setLoading(true);
    try {
      const res = await apiFetch<{ bets: BetDTO[]; userPoints: number }>(`/api/guilds/${guildId}/bets`);
      setBets(res.bets || []);
      setUserPoints(res.userPoints || 0);
    } catch (e: any) {
      setError(e.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBanner(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/bets`, {
        method: 'POST',
        body: JSON.stringify({
          description: desc,
          option1: opt1,
          option2: opt2,
          odds1: parseInt(odds1, 10) || -110,
          odds2: parseInt(odds2, 10) || -110,
        }),
      });
      setDesc('');
      setOpt1('');
      setOpt2('');
      setBanner('Bet created and posted to Discord!');
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleWager = async (betId: number, option: 1 | 2) => {
    const amt = parseInt(wagerAmounts[betId] || '0', 10);
    if (!amt || amt < 1) {
      setError('Enter a whole point wager amount first.');
      return;
    }
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ userPoints: number }>(`/api/guilds/${guildId}/bets/${betId}/wager`, {
        method: 'POST',
        body: JSON.stringify({ option, amount: amt }),
      });
      setUserPoints(res.userPoints);
      setWagerAmounts((prev) => ({ ...prev, [betId]: '' }));
      setBanner(`Placed ${amt} pt wager! Remaining balance: ${res.userPoints} pts.`);
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleResolve = async (bet: BetDTO, winningOption: 1 | 2) => {
    const label = winningOption === 1 ? bet.option1 : bet.option2;
    if (!confirm(`Resolve "${bet.description}" with winner "${label}"?`)) return;
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ totalPayout: number }>(`/api/guilds/${guildId}/bets/${bet.id}/resolve`, {
        method: 'POST',
        body: JSON.stringify({ winningOption }),
      });
      setBanner(`Resolved "${bet.description}" — Winner: ${label} (Total payout: ${res.totalPayout} pts).`);
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const formatOdds = (o: number) => (o > 0 ? `+${o}` : `${o}`);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="pf-micro text-[var(--pf-muted)]">PerfectOddsBot Economy</div>
          <h2 className="pf-display text-lg font-bold">Active & Recent Bets</h2>
        </div>
        <div className="pf-card px-4 py-2 flex items-center gap-2 text-sm">
          <Coins className="w-4 h-4 text-primary-500" />
          <span className="text-[var(--pf-muted)]">Your Balance:</span>
          <span className="font-bold font-mono">{userPoints.toFixed(1)} pts</span>
        </div>
      </div>

      {banner && <div className="rounded-md bg-pf-win/15 border border-pf-win/40 px-4 py-2.5 text-sm text-green-400">{banner}</div>}
      {error && <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 px-4 py-2.5 text-sm text-red-400">{error}</div>}

      {isAdmin && (
        <form onSubmit={handleCreate} className="pf-card p-5 space-y-3">
          <div className="pf-micro text-primary-400">Admin Controls</div>
          <h3 className="pf-display text-base font-bold">Create Custom Bet</h3>
          <input
            required
            value={desc}
            onChange={(e) => setDesc(e.target.value)}
            placeholder="Bet description (e.g., Dune 2 server rating Over/Under 8.5)"
            className="pf-input w-full px-3 py-2 text-sm"
          />
          <div className="grid grid-cols-1 md:grid-cols-4 gap-2.5">
            <input required value={opt1} onChange={(e) => setOpt1(e.target.value)} placeholder="Option 1" className="pf-input px-3 py-2 text-sm" />
            <input value={odds1} onChange={(e) => setOdds1(e.target.value)} placeholder="Odds 1 (-110)" className="pf-input px-3 py-2 text-sm" />
            <input required value={opt2} onChange={(e) => setOpt2(e.target.value)} placeholder="Option 2" className="pf-input px-3 py-2 text-sm" />
            <input value={odds2} onChange={(e) => setOdds2(e.target.value)} placeholder="Odds 2 (-110)" className="pf-input px-3 py-2 text-sm" />
          </div>
          <div className="flex justify-end">
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer"
            >
              <Plus className="w-4 h-4" /> Create & Post to Discord
            </button>
          </div>
        </form>
      )}

      {loading ? (
        <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading bets...</div>
      ) : bets.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">No bets found for this server.</div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {bets.map((bet) => (
            <div key={bet.id} className="pf-card p-4 space-y-3 flex flex-col justify-between">
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span
                    className={`text-[10px] font-bold uppercase px-2 py-0.5 rounded ${
                      bet.active && !bet.paid
                        ? 'bg-pf-win/20 text-green-400'
                        : 'bg-tertiary-700 text-tertiary-200'
                    }`}
                  >
                    {bet.active && !bet.paid ? 'Open' : bet.paid ? 'Resolved' : 'Locked'}
                  </span>
                  <span className="text-xs text-[var(--pf-muted)] font-mono">#{bet.id}</span>
                </div>
                <h4 className="font-semibold text-base">{bet.description}</h4>
                <div className="grid grid-cols-2 gap-2.5 text-xs">
                  <div className="rounded border border-[var(--pf-border)] p-2.5 bg-[var(--pf-card-alt)]">
                    <div className="font-semibold">1. {bet.option1}</div>
                    <div className="text-[var(--pf-muted)] mt-0.5">
                      Odds: <span className="font-mono">{formatOdds(bet.odds1)}</span> • {bet.betsOption1} bet(s)
                    </div>
                  </div>
                  <div className="rounded border border-[var(--pf-border)] p-2.5 bg-[var(--pf-card-alt)]">
                    <div className="font-semibold">2. {bet.option2}</div>
                    <div className="text-[var(--pf-muted)] mt-0.5">
                      Odds: <span className="font-mono">{formatOdds(bet.odds2)}</span> • {bet.betsOption2} bet(s)
                    </div>
                  </div>
                </div>

                {bet.myEntries.length > 0 && (
                  <div className="text-xs text-primary-400">
                    Your wagers:{' '}
                    {bet.myEntries.map((e) => `${e.amount} pts on ${e.option === 1 ? bet.option1 : bet.option2}`).join(', ')}
                  </div>
                )}
              </div>

              {bet.active && !bet.paid && (
                <div className="space-y-2 pt-2 border-t border-[var(--pf-border)]">
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      type="number"
                      min={1}
                      value={wagerAmounts[bet.id] || ''}
                      onChange={(e) => setWagerAmounts((prev) => ({ ...prev, [bet.id]: e.target.value }))}
                      placeholder="Points"
                      className="pf-input px-2.5 py-1.5 text-xs w-24"
                    />
                    <button
                      onClick={() => handleWager(bet.id, 1)}
                      className="flex-1 rounded bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold py-1.5 px-2.5 cursor-pointer"
                    >
                      Bet {bet.option1}
                    </button>
                    <button
                      onClick={() => handleWager(bet.id, 2)}
                      className="flex-1 rounded bg-pf-win hover:bg-green-700 text-white text-xs font-semibold py-1.5 px-2.5 cursor-pointer"
                    >
                      Bet {bet.option2}
                    </button>
                  </div>

                  {isAdmin && (
                    <div className="flex items-center justify-end gap-2 pt-1">
                      <button
                        onClick={() => handleResolve(bet, 1)}
                        className="inline-flex items-center gap-1 text-[11px] text-[var(--pf-muted)] hover:text-green-400 cursor-pointer"
                      >
                        <CheckCircle2 className="w-3.5 h-3.5" /> Win: {bet.option1}
                      </button>
                      <button
                        onClick={() => handleResolve(bet, 2)}
                        className="inline-flex items-center gap-1 text-[11px] text-[var(--pf-muted)] hover:text-green-400 cursor-pointer"
                      >
                        <CheckCircle2 className="w-3.5 h-3.5" /> Win: {bet.option2}
                      </button>
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
