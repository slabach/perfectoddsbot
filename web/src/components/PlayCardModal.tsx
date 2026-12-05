import React, { useEffect, useMemo, useState } from 'react';
import { CheckCircle2, Eye, Loader2, Search, Sparkles, X } from 'lucide-react';
import { apiFetch } from '../api';
import { PlayCardOptionsResponse, PlayCardResponse } from '../types';

interface Props {
  guildId: string;
  cardId: number | null;
  onClose: () => void;
  onPlayed: () => void;
}

export const PlayCardModal: React.FC<Props> = ({ guildId, cardId, onClose, onPlayed }) => {
  const [options, setOptions] = useState<PlayCardOptionsResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [selectedValue, setSelectedValue] = useState('');
  const [searchQuery, setSearchQuery] = useState('');

  // Two-step play state (Backroom Wiretap mode, Brass Knuckles entryId)
  const [wiretapMode, setWiretapMode] = useState<string>('');
  const [selectedEntryId, setSelectedEntryId] = useState<number>(0);

  const [result, setResult] = useState<PlayCardResponse | null>(null);

  const loadOptions = async (cid: number, mode = '', entryId = 0) => {
    setLoading(true);
    setError(null);
    setSelectedValue('');
    setSearchQuery('');
    try {
      const qs = new URLSearchParams();
      if (mode) qs.set('mode', mode);
      if (entryId > 0) qs.set('entryId', String(entryId));
      const suffix = qs.toString() ? `?${qs.toString()}` : '';
      const res = await apiFetch<PlayCardOptionsResponse>(
        `/api/guilds/${guildId}/cards/play-options/${cid}${suffix}`
      );
      setOptions(res);
    } catch (e: any) {
      setError(e.message || 'Failed to load play options.');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!cardId) return;
    setOptions(null);
    setResult(null);
    setWiretapMode('');
    setSelectedEntryId(0);
    setSelectedValue('');
    setSearchQuery('');
    void loadOptions(cardId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId, cardId]);

  useEffect(() => {
    if (!cardId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [cardId, submitting, onClose]);

  const filteredChoices = useMemo(() => {
    if (!options) return [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return options.choices;
    return options.choices.filter(
      (c) =>
        c.label.toLowerCase().includes(q) ||
        (c.sublabel && c.sublabel.toLowerCase().includes(q))
    );
  }, [options, searchQuery]);

  if (!cardId) return null;

  const handleStepOrPlay = async () => {
    if (!options || submitting) return;

    if (options.stepKind === 'wiretap_mode') {
      if (!selectedValue) {
        setError('Please choose a move.');
        return;
      }
      setWiretapMode(selectedValue);
      await loadOptions(cardId, selectedValue, 0);
      return;
    }

    // Brass Knuckles step 1 (pick entry) -> step 2 (pick opposing bettor)
    if (options.cardId === 10101 && options.stepKind === 'entry') {
      if (!selectedValue) {
        setError('Please select a bet entry.');
        return;
      }
      const eid = parseInt(selectedValue, 10) || 0;
      setSelectedEntryId(eid);
      await loadOptions(cardId, '', eid);
      return;
    }

    if (options.stepKind !== 'immediate' && !selectedValue) {
      setError('Please make a selection.');
      return;
    }

    const payload: Record<string, unknown> = { cardId };
    switch (options.stepKind) {
      case 'user':
        payload.targetUserId = selectedValue;
        break;
      case 'bet':
        payload.betId = parseInt(selectedValue, 10);
        break;
      case 'entry':
        payload.entryId = parseInt(selectedValue, 10);
        if (wiretapMode) payload.mode = wiretapMode;
        break;
      case 'parlay':
        payload.parlayId = parseInt(selectedValue, 10);
        break;
      case 'knuckles_opponent':
        payload.entryId = selectedEntryId;
        payload.targetUserId = selectedValue;
        break;
    }

    setSubmitting(true);
    setError(null);
    try {
      const res = await apiFetch<PlayCardResponse>(`/api/guilds/${guildId}/cards/play`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setResult(res);
      if (!res.fizzled) {
        onPlayed();
      }
    } catch (e: any) {
      setError(e.message || 'Failed to play card.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      className="fixed inset-0 z-[55] bg-black/75 backdrop-blur-sm flex items-center justify-center p-3 sm:p-5"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div className="pf-card w-full max-w-md max-h-[90dvh] overflow-y-auto p-5 space-y-4 shadow-2xl">
        <div className="flex items-start justify-between gap-2">
          <div>
            <div className="pf-micro text-primary-500 flex items-center gap-1.5">
              <Sparkles className="w-3.5 h-3.5" /> Play Held Card
            </div>
            <h3 className="pf-display text-base font-bold mt-0.5">
              {options?.cardName || 'Loading Card...'}
            </h3>
          </div>
          <button
            type="button"
            disabled={submitting}
            onClick={onClose}
            aria-label="Close modal"
            className="p-1.5 -mr-1.5 -mt-1 rounded-md text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {options?.cardDescription && (
          <p className="text-xs text-[var(--pf-muted)] leading-relaxed border-b border-[var(--pf-border)] pb-3">
            {options.cardDescription}
          </p>
        )}

        {loading ? (
          <div className="py-8 flex items-center justify-center gap-2 text-sm text-[var(--pf-muted)]">
            <Loader2 className="w-4 h-4 animate-spin" /> Checking eligible targets...
          </div>
        ) : result ? (
          <div className="space-y-3">
            <div
              className={`rounded-lg border px-3.5 py-3 text-sm ${
                result.fizzled
                  ? 'border-amber-500/40 bg-amber-500/10'
                  : 'border-green-500/40 bg-green-500/10'
              }`}
            >
              {result.message}
            </div>

            {result.privateReveal && (
              <div className="rounded-lg border border-primary-500/30 bg-[var(--pf-card-alt)] p-3.5 space-y-2">
                <div className="flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-primary-500">
                  <Eye className="w-4 h-4" /> {result.privateReveal.title} — {result.privateReveal.targetUsername}
                </div>
                <pre className="text-xs whitespace-pre-wrap font-sans text-[var(--pf-text)] leading-relaxed">
                  {result.privateReveal.summary}
                </pre>
              </div>
            )}

            <div className="flex justify-end pt-1">
              <button
                type="button"
                onClick={onClose}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer"
              >
                <CheckCircle2 className="w-3.5 h-3.5" /> Done
              </button>
            </div>
          </div>
        ) : options?.emptyMessage ? (
          <div className="space-y-4">
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-3 text-sm text-[var(--pf-muted)]">
              {options.emptyMessage}
            </div>
            <div className="flex justify-end">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold transition cursor-pointer"
              >
                Close
              </button>
            </div>
          </div>
        ) : options ? (
          <div className="space-y-3">
            <div className="text-sm font-medium">{options.prompt}</div>

            {options.stepKind !== 'immediate' && options.choices.length > 6 && (
              <div className="relative">
                <Search className="w-4 h-4 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2" />
                <input
                  type="text"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  placeholder="Search..."
                  className="pf-input w-full pl-9 pr-3 py-1.5 text-sm"
                />
              </div>
            )}

            {options.stepKind !== 'immediate' && (
              <div className="max-h-56 overflow-y-auto space-y-1.5 pr-1">
                {filteredChoices.map((choice) => {
                  const selected = selectedValue === choice.value;
                  return (
                    <button
                      key={choice.value}
                      type="button"
                      onClick={() => {
                        setSelectedValue(choice.value);
                        setError(null);
                      }}
                      className={`w-full text-left rounded-lg border px-3 py-2.5 transition cursor-pointer ${
                        selected
                          ? 'border-primary-500 bg-primary-500/12'
                          : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500/60'
                      }`}
                    >
                      <div className="text-sm font-semibold">{choice.label}</div>
                      {choice.sublabel && (
                        <div className="text-xs text-[var(--pf-muted)] mt-0.5">{choice.sublabel}</div>
                      )}
                    </button>
                  );
                })}
              </div>
            )}

            {error && (
              <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-400">
                {error}
              </div>
            )}

            <div className="flex justify-end gap-2 pt-1">
              <button
                type="button"
                disabled={submitting}
                onClick={onClose}
                className="px-4 py-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold transition cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={submitting || (options.stepKind !== 'immediate' && !selectedValue)}
                onClick={handleStepOrPlay}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold transition cursor-pointer"
              >
                {submitting && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                {options.stepKind === 'wiretap_mode' ||
                (options.cardId === 10101 && options.stepKind === 'entry')
                  ? 'Continue'
                  : 'Play Card'}
              </button>
            </div>
          </div>
        ) : (
          error && (
            <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-400">
              {error}
            </div>
          )
        )}
      </div>
    </div>
  );
};
