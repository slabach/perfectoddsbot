import React, { useCallback, useEffect, useState } from 'react';
import {
  BookOpen,
  CalendarClock,
  Check,
  Clock,
  Loader2,
  PlayCircle,
  RefreshCw,
  Scissors,
  Star,
  Tv,
  Users,
} from 'lucide-react';
import { apiFetch } from '../api';
import { resolveImageUrl } from '../discordActivity';
import { ItemClubStateDTO, WatchlistItem, WatchlistMilestoneDTO } from '../types';
import { CurrencyConfig, formatCurrency } from '../utils/currency';
import { useToast } from './Toast';

interface Props {
  guildId: string;
  item: WatchlistItem;
  isAdmin: boolean;
  readOnly?: boolean;
  currency?: CurrencyConfig;
}

const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

export const ClubPanel: React.FC<Props> = ({ guildId, item, isAdmin, readOnly = false, currency }) => {
  const toast = useToast();
  const isBook = item.MediaType === 'book';
  const [state, setState] = useState<ItemClubStateDTO | null>(null);
  const [loading, setLoading] = useState(true);

  // TV Season sync & advance batch count
  const [seasonNum, setSeasonNum] = useState('1');
  const [syncingSeason, setSyncingSeason] = useState(false);
  const [dropCount, setDropCount] = useState(String(item.ClubItemsPerDrop || 1));
  const [advancing, setAdvancing] = useState(false);

  // Weekly schedule config
  const [showSchedule, setShowSchedule] = useState(false);
  const [schedType, setSchedType] = useState<'none' | 'weekly'>(
    item.ClubScheduleType === 'weekly' ? 'weekly' : 'none'
  );
  const [schedDay, setSchedDay] = useState(String(item.ClubScheduleDay ?? 3));
  const [schedHour, setSchedHour] = useState(String(item.ClubScheduleHour ?? 19));
  const [schedTz, setSchedTz] = useState(item.ClubScheduleTimezone || 'America/New_York');
  const [itemsPerDrop, setItemsPerDrop] = useState(String(item.ClubItemsPerDrop || 1));
  const [savingSched, setSavingSched] = useState(false);

  // Book auto-split
  const [showSplit, setShowSplit] = useState(false);
  const [splitParts, setSplitParts] = useState('4');
  const [splitUnit, setSplitUnit] = useState<'page' | 'chapter'>('page');
  const [splitTotal, setSplitTotal] = useState('');
  const [customLabelsText, setCustomLabelsText] = useState('');
  const [splitting, setSplitting] = useState(false);

  // Book reading progress slider
  const [progUnit, setProgUnit] = useState<'page' | 'chapter' | 'percent'>('percent');
  const [progPage, setProgPage] = useState('0');
  const [progChapter, setProgChapter] = useState('0');
  const [progPct, setProgPct] = useState('0');
  const [savingProgress, setSavingProgress] = useState(false);

  // Milestone inline rating
  const [ratingMsId, setRatingMsId] = useState<number | null>(null);
  const [msRatingVal, setMsRatingVal] = useState('8.5');
  const [busyMsId, setBusyMsId] = useState<number | null>(null);

  const loadState = useCallback(async () => {
    if (!guildId || readOnly) {
      setLoading(false);
      return;
    }
    try {
      const res = await apiFetch<ItemClubStateDTO>(`/api/guilds/${guildId}/items/${item.ID}/club`);
      setState(res);
      setDropCount(String(res.item.ClubItemsPerDrop || 1));
      setSchedType(res.item.ClubScheduleType === 'weekly' ? 'weekly' : 'none');
      setSchedDay(String(res.item.ClubScheduleDay ?? 3));
      setSchedHour(String(res.item.ClubScheduleHour ?? 19));
      setSchedTz(res.item.ClubScheduleTimezone || 'America/New_York');
      setItemsPerDrop(String(res.item.ClubItemsPerDrop || 1));

      const metaPages = Number(res.metadata?.pageCount || 0);
      if (metaPages > 0 && !splitTotal) {
        setSplitTotal(String(metaPages));
      }
      if (res.myReading) {
        const u =
          res.myReading.Unit === 'page' || res.myReading.Unit === 'chapter'
            ? res.myReading.Unit
            : 'percent';
        setProgUnit(u);
        setProgPage(String(res.myReading.CurrentPage || 0));
        setProgChapter(String(res.myReading.CurrentChapter || 0));
        setProgPct(String(Math.round(res.myReading.ProgressPct || 0)));
      }
    } catch {
      setState(null);
    } finally {
      setLoading(false);
    }
  }, [guildId, item.ID, readOnly]);

  useEffect(() => {
    setLoading(true);
    void loadState();
  }, [loadState]);

  const handleSyncSeason = async () => {
    setSyncingSeason(true);
    try {
      const res = await apiFetch<ItemClubStateDTO>(`/api/guilds/${guildId}/items/${item.ID}/club/sync-season`, {
        method: 'POST',
        body: JSON.stringify({ seasonNumber: parseInt(seasonNum, 10) || 1 }),
      });
      setState(res);
      toast.success(`Synced Season ${seasonNum} episodes.`);
    } catch (e: any) {
      toast.error(e.message || 'Failed syncing season');
    } finally {
      setSyncingSeason(false);
    }
  };

  const handleAdvance = async () => {
    const count = Math.max(1, Math.min(10, parseInt(dropCount, 10) || 1));
    setAdvancing(true);
    try {
      const res = await apiFetch<{ dropped: WatchlistMilestoneDTO[]; state: ItemClubStateDTO }>(
        `/api/guilds/${guildId}/items/${item.ID}/club/advance`,
        {
          method: 'POST',
          body: JSON.stringify({ count }),
        }
      );
      setState(res.state);
      toast.success(`Dropped ${res.dropped.length} ${isBook ? 'checkpoint' : 'episode'}${res.dropped.length === 1 ? '' : 's'} to Discord!`);
    } catch (e: any) {
      toast.error(e.message || 'Could not advance.');
    } finally {
      setAdvancing(false);
    }
  };

  const handleSaveSchedule = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingSched(true);
    try {
      const parsedHour = parseInt(schedHour, 10);
      const scheduleHour = Number.isNaN(parsedHour) ? 19 : Math.max(0, Math.min(23, parsedHour));
      const payload: Record<string, any> = {
        scheduleType: schedType,
        scheduleDay: parseInt(schedDay, 10) || 0,
        scheduleHour,
        scheduleTimezone: schedTz || 'America/New_York',
        itemsPerDrop: Math.max(1, Math.min(10, parseInt(itemsPerDrop, 10) || 1)),
      };
      if (isBook && splitTotal.trim() !== '') {
        payload.pageCount = Math.max(0, parseInt(splitTotal, 10) || 0);
      }
      const res = await apiFetch<ItemClubStateDTO>(`/api/guilds/${guildId}/items/${item.ID}/club/schedule`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      });
      setState(res);
      setDropCount(String(res.item.ClubItemsPerDrop || 1));
      setShowSchedule(false);
      toast.success('Weekly drop schedule updated.');
    } catch (e: any) {
      toast.error(e.message || 'Failed to save schedule');
    } finally {
      setSavingSched(false);
    }
  };

  const handleAutoSplit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSplitting(true);
    try {
      const customLabels = customLabelsText
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await apiFetch<ItemClubStateDTO>(`/api/guilds/${guildId}/items/${item.ID}/club/checkpoints`, {
        method: 'POST',
        body: JSON.stringify({
          numParts: Math.max(1, parseInt(splitParts, 10) || 4),
          unit: splitUnit,
          totalCount: parseInt(splitTotal, 10) || 0,
          customLabels,
        }),
      });
      setState(res);
      setShowSplit(false);
      toast.success('Created reading checkpoints.');
    } catch (e: any) {
      toast.error(e.message || 'Failed to create checkpoints');
    } finally {
      setSplitting(false);
    }
  };

  const handleToggleMilestone = async (ms: WatchlistMilestoneDTO, nextDone: boolean, rating?: number) => {
    setBusyMsId(ms.ID);
    try {
      const res = await apiFetch<{ pointsAwarded: number; state: ItemClubStateDTO }>(
        `/api/guilds/${guildId}/milestones/${ms.ID}/progress`,
        {
          method: 'POST',
          body: JSON.stringify({
            completed: nextDone,
            ...(rating !== undefined ? { rating } : {}),
          }),
        }
      );
      setState(res.state);
      setRatingMsId(null);
      if (res.pointsAwarded > 0) {
        toast.success(`Completed "${ms.Title}" (+${formatCurrency(res.pointsAwarded, currency)})!`);
      }
    } catch (e: any) {
      toast.error(e.message || 'Failed to save progress');
    } finally {
      setBusyMsId(null);
    }
  };

  const handleSaveReadingProgress = async () => {
    setSavingProgress(true);
    try {
      const res = await apiFetch<{ state: ItemClubStateDTO }>(
        `/api/guilds/${guildId}/items/${item.ID}/reading-progress`,
        {
          method: 'POST',
          body: JSON.stringify({
            unit: progUnit,
            currentPage: parseInt(progPage, 10) || 0,
            currentChapter: parseInt(progChapter, 10) || 0,
            progressPct: parseFloat(progPct) || 0,
          }),
        }
      );
      setState(res.state);
      if (res.state.myReading) {
        const u =
          res.state.myReading.Unit === 'page' || res.state.myReading.Unit === 'chapter'
            ? res.state.myReading.Unit
            : 'percent';
        setProgUnit(u);
        setProgPage(String(res.state.myReading.CurrentPage || 0));
        setProgChapter(String(res.state.myReading.CurrentChapter || 0));
        setProgPct(String(Math.round(res.state.myReading.ProgressPct || 0)));
      }
      toast.success('Reading progress updated!');
    } catch (e: any) {
      toast.error(e.message || 'Failed to update progress');
    } finally {
      setSavingProgress(false);
    }
  };

  if (readOnly) return null;

  if (loading) {
    return (
      <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 flex items-center gap-2 text-xs text-[var(--pf-muted)]">
        <Loader2 className="w-4 h-4 animate-spin text-primary-500" />
        Loading {isBook ? 'Book Club' : 'Episodes'}...
      </div>
    );
  }

  const milestones = state?.milestones || [];
  const meta = state?.metadata || item.metadata || {};
  const totalPages = Number(meta.pageCount || 0);
  const totalSeasons = Number(meta.numberOfSeasons || 0);
  const author = typeof meta.author === 'string' ? meta.author : '';
  const isbn = typeof meta.isbn === 'string' ? meta.isbn : '';
  const arc = (state?.episodeArc || []).filter((p) => p.serverAvg !== undefined || p.externalRating !== undefined);

  return (
    <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-4 space-y-4">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          {isBook ? (
            <BookOpen className="w-4 h-4 text-primary-500" />
          ) : (
            <Tv className="w-4 h-4 text-primary-500" />
          )}
          <h3 className="pf-display text-sm font-bold">
            {isBook ? 'Book Club' : 'TV Watchalong • Episodes'}
          </h3>
          {milestones.length > 0 && (
            <span className="text-[11px] font-mono px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] text-[var(--pf-muted)]">
              {state?.droppedCount ?? 0} dropped • {state?.upcomingCount ?? 0} queued
            </span>
          )}
        </div>

        {!isBook && isAdmin && (
          <div className="flex items-center gap-1.5">
            <select
              value={seasonNum}
              onChange={(e) => setSeasonNum(e.target.value)}
              className="pf-input px-2 py-1 text-xs"
            >
              {Array.from({ length: Math.max(1, totalSeasons || 10) }, (_, i) => i + 1).map((n) => (
                <option key={n} value={String(n)}>
                  Season {n}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={syncingSeason}
              onClick={() => void handleSyncSeason()}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--pf-border)] hover:border-primary-500 bg-[var(--pf-card)] text-xs font-semibold cursor-pointer disabled:opacity-50"
            >
              <RefreshCw className={`w-3 h-3 ${syncingSeason ? 'animate-spin' : ''}`} />
              Sync Season
            </button>
          </div>
        )}
      </div>

      {/* Book Metadata Strip */}
      {isBook && (author || totalPages > 0 || isbn) && (
        <div className="flex flex-wrap gap-2 text-xs text-[var(--pf-muted)]">
          {author && (
            <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)]">
              Author: <strong className="text-[var(--pf-text)]">{author}</strong>
            </span>
          )}
          {totalPages > 0 && (
            <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] font-mono">
              {totalPages} pages
            </span>
          )}
          {isbn && (
            <span className="px-2 py-0.5 rounded bg-[var(--pf-card)] border border-[var(--pf-border)] font-mono">
              ISBN {isbn}
            </span>
          )}
        </div>
      )}

      {/* Admin Pacing & Batch Drop Controls */}
      {isAdmin && (
        <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <div className="inline-flex items-center gap-1.5 text-xs">
                <span className="text-[var(--pf-muted)]">Batch size:</span>
                <select
                  value={dropCount}
                  onChange={(e) => setDropCount(e.target.value)}
                  className="pf-input px-2 py-1 text-xs font-mono"
                >
                  {[1, 2, 3, 4, 5, 6].map((n) => (
                    <option key={n} value={String(n)}>
                      {n} {isBook ? (n === 1 ? 'checkpoint' : 'checkpoints') : n === 1 ? 'episode' : 'episodes'}
                    </option>
                  ))}
                </select>
              </div>
              <button
                type="button"
                disabled={advancing || (state?.upcomingCount ?? 0) === 0}
                onClick={() => void handleAdvance()}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold transition cursor-pointer"
              >
                {advancing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <PlayCircle className="w-3.5 h-3.5" />}
                Drop Next {dropCount}
              </button>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {isBook && (
                <button
                  type="button"
                  onClick={() => setShowSplit((v) => !v)}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold cursor-pointer"
                >
                  <Scissors className="w-3.5 h-3.5" /> Auto-Split Book
                </button>
              )}
              <button
                type="button"
                onClick={() => setShowSchedule((v) => !v)}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--pf-border)] hover:border-primary-500 text-xs font-semibold cursor-pointer"
              >
                <CalendarClock className="w-3.5 h-3.5" />
                {schedType === 'weekly' ? `Weekly (${itemsPerDrop}/wk)` : 'Weekly Schedule'}
              </button>
            </div>
          </div>

          {state?.item.ClubNextDropAt && state.item.ClubScheduleType === 'weekly' && (
            <div className="text-[11px] text-[var(--pf-muted)]">
              Next scheduled drop: <strong className="text-[var(--pf-text)]">{new Date(state.item.ClubNextDropAt).toLocaleString()}</strong> ({state.item.ClubItemsPerDrop} per week)
            </div>
          )}

          {showSchedule && (
            <form onSubmit={handleSaveSchedule} className="pt-2 border-t border-[var(--pf-border)] grid grid-cols-1 sm:grid-cols-4 gap-2.5 items-end text-xs">
              <div>
                <label className="block mb-1 font-medium">Mode</label>
                <select
                  value={schedType}
                  onChange={(e) => setSchedType(e.target.value === 'weekly' ? 'weekly' : 'none')}
                  className="pf-input w-full px-2 py-1 text-xs"
                >
                  <option value="none">Manual only</option>
                  <option value="weekly">Weekly auto-drop</option>
                </select>
              </div>
              <div>
                <label className="block mb-1 font-medium">{isBook ? 'Checkpoints / Wk' : 'Episodes / Wk'}</label>
                <input
                  type="number"
                  min="1"
                  max="10"
                  value={itemsPerDrop}
                  onChange={(e) => setItemsPerDrop(e.target.value)}
                  className="pf-input w-full px-2 py-1 text-xs font-mono"
                />
              </div>
              {schedType === 'weekly' && (
                <>
                  <div>
                    <label className="block mb-1 font-medium">Day</label>
                    <select
                      value={schedDay}
                      onChange={(e) => setSchedDay(e.target.value)}
                      className="pf-input w-full px-2 py-1 text-xs"
                    >
                      {WEEKDAYS.map((d, idx) => (
                        <option key={d} value={String(idx)}>
                          {d}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block mb-1 font-medium">Hour (0–23)</label>
                    <input
                      type="number"
                      min="0"
                      max="23"
                      value={schedHour}
                      onChange={(e) => setSchedHour(e.target.value)}
                      className="pf-input w-full px-2 py-1 text-xs font-mono"
                    />
                  </div>
                </>
              )}
              <div className="sm:col-span-4 flex justify-end">
                <button
                  type="submit"
                  disabled={savingSched}
                  className="px-3 py-1.5 rounded bg-primary-500 hover:bg-primary-600 text-white font-semibold cursor-pointer disabled:opacity-50"
                >
                  {savingSched ? 'Saving...' : 'Save Schedule'}
                </button>
              </div>
            </form>
          )}

          {showSplit && isBook && (
            <form onSubmit={handleAutoSplit} className="pt-2 border-t border-[var(--pf-border)] space-y-2.5 text-xs">
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                <div>
                  <label className="block mb-1 font-medium">Weeks / Checkpoints</label>
                  <input
                    type="number"
                    min="1"
                    max="52"
                    value={splitParts}
                    onChange={(e) => setSplitParts(e.target.value)}
                    className="pf-input w-full px-2 py-1 text-xs font-mono"
                  />
                </div>
                <div>
                  <label className="block mb-1 font-medium">Split By</label>
                  <select
                    value={splitUnit}
                    onChange={(e) => {
                      const nextUnit = e.target.value === 'chapter' ? 'chapter' : 'page';
                      setSplitUnit(nextUnit);
                      const metaCount =
                        nextUnit === 'chapter'
                          ? Number(state?.metadata?.chapterCount || 0)
                          : Number(state?.metadata?.pageCount || 0);
                      setSplitTotal(metaCount > 0 ? String(metaCount) : '');
                    }}
                    className="pf-input w-full px-2 py-1 text-xs"
                  >
                    <option value="page">Pages</option>
                    <option value="chapter">Chapters</option>
                  </select>
                </div>
                <div>
                  <label className="block mb-1 font-medium">
                    Total {splitUnit === 'chapter' ? 'Chapters' : 'Pages'}
                  </label>
                  <input
                    type="number"
                    min="0"
                    placeholder="Auto from metadata"
                    value={splitTotal}
                    onChange={(e) => setSplitTotal(e.target.value)}
                    className="pf-input w-full px-2 py-1 text-xs font-mono"
                  />
                </div>
              </div>
              <div>
                <label className="block mb-1 font-medium">Or custom checkpoints (one per line, optional)</label>
                <textarea
                  rows={2}
                  value={customLabelsText}
                  onChange={(e) => setCustomLabelsText(e.target.value)}
                  placeholder={'Ch. 1–4\nCh. 5–9\nCh. 10–14'}
                  className="pf-input w-full px-2 py-1 text-xs"
                />
              </div>
              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={splitting}
                  className="px-3 py-1.5 rounded bg-primary-500 hover:bg-primary-600 text-white font-semibold cursor-pointer disabled:opacity-50"
                >
                  {splitting ? 'Splitting...' : 'Generate Checkpoints'}
                </button>
              </div>
            </form>
          )}
        </div>
      )}

      {/* Book Club Reading Progress Slider & Group Reading Race */}
      {isBook && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 space-y-2.5">
            <div className="text-xs font-semibold">My Reading Progress</div>
            <div className="flex gap-1">
              {(['percent', 'page', 'chapter'] as const).map((u) => (
                <button
                  key={u}
                  type="button"
                  onClick={() => setProgUnit(u)}
                  className={`px-2 py-0.5 rounded text-[11px] font-semibold capitalize cursor-pointer ${
                    progUnit === u
                      ? 'bg-primary-500 text-white'
                      : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border border-[var(--pf-border)]'
                  }`}
                >
                  {u === 'percent' ? '%' : u}
                </button>
              ))}
            </div>
            {progUnit === 'percent' ? (
              <div className="flex items-center gap-2">
                <input
                  type="range"
                  min="0"
                  max="100"
                  value={progPct}
                  onChange={(e) => setProgPct(e.target.value)}
                  className="flex-1 accent-primary-500"
                />
                <span className="font-mono text-xs font-bold w-10 text-right">{progPct}%</span>
              </div>
            ) : progUnit === 'page' ? (
              <div className="flex items-center gap-2 text-xs">
                <input
                  type="number"
                  min="0"
                  value={progPage}
                  onChange={(e) => setProgPage(e.target.value)}
                  className="pf-input w-24 px-2 py-1 text-xs font-mono"
                />
                {totalPages > 0 && <span className="text-[var(--pf-muted)]">/ {totalPages} pages</span>}
              </div>
            ) : (
              <div className="flex items-center gap-2 text-xs">
                <span>Chapter</span>
                <input
                  type="number"
                  min="0"
                  value={progChapter}
                  onChange={(e) => setProgChapter(e.target.value)}
                  className="pf-input w-24 px-2 py-1 text-xs font-mono"
                />
              </div>
            )}
            <button
              type="button"
              disabled={savingProgress}
              onClick={() => void handleSaveReadingProgress()}
              className="px-3 py-1 rounded bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold cursor-pointer disabled:opacity-50"
            >
              {savingProgress ? 'Saving...' : 'Save Progress'}
            </button>
          </div>

          <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 space-y-2">
            <div className="text-xs font-semibold flex items-center gap-1.5">
              <Users className="w-3.5 h-3.5 text-primary-500" /> Group Reading Race
            </div>
            {(!state?.readingRace || state.readingRace.length === 0) ? (
              <p className="text-xs text-[var(--pf-muted)]">No reading progress logged yet.</p>
            ) : (
              <div className="space-y-2 max-h-32 overflow-y-auto pr-1">
                {state.readingRace.map((rp) => (
                  <div key={rp.ID} className="space-y-0.5">
                    <div className="flex justify-between text-[11px]">
                      <span className="font-medium truncate">{rp.Username || rp.UserDiscordID}</span>
                      <span className="font-mono text-[var(--pf-muted)]">
                        {Math.round(rp.ProgressPct)}%
                        {rp.CurrentPage > 0 ? ` (p.${rp.CurrentPage})` : ''}
                      </span>
                    </div>
                    <div className="h-1.5 rounded-full bg-[var(--pf-divider)] overflow-hidden">
                      <div
                        className="h-full rounded-full bg-emerald-500"
                        style={{ width: `${Math.min(100, Math.max(2, rp.ProgressPct))}%` }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* Episode Quality Arc Mini Chart (TV Shows with >= 2 points) */}
      {!isBook && arc.length >= 2 && (
        <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] p-3 space-y-2">
          <div className="flex items-center justify-between text-xs">
            <span className="font-semibold">Episode Quality Arc</span>
            <span className="text-[11px] text-[var(--pf-muted)]">
              <span className="text-primary-500 font-semibold">● Server</span> •{' '}
              <span className="text-sky-500 font-semibold">● TMDB</span>
            </span>
          </div>
          <div className="grid grid-cols-6 sm:grid-cols-10 gap-1.5 items-end h-16 pt-1">
            {arc.slice(0, 12).map((pt) => {
              const score = pt.serverAvg ?? pt.externalRating ?? 0;
              const hPct = Math.max(12, Math.min(100, Math.round((score / 10) * 100)));
              return (
                <div key={pt.label} className="flex flex-col items-center gap-0.5 h-full justify-end" title={`${pt.label}: Server ${pt.serverAvg ?? '—'} | TMDB ${pt.externalRating ?? '—'}`}>
                  <div
                    className={`w-full rounded-t ${pt.serverAvg !== undefined ? 'bg-primary-500' : 'bg-sky-500/70'}`}
                    style={{ height: `${hPct}%` }}
                  />
                  <span className="text-[9px] font-mono text-[var(--pf-muted)] truncate max-w-full">
                    E{pt.episodeNumber}
                  </span>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* Milestone List (Episodes or Checkpoints) */}
      {milestones.length === 0 ? (
        <p className="text-xs text-[var(--pf-muted)]">
          {isBook
            ? 'No reading checkpoints yet. Admins can click Auto-Split Book to create weekly checkpoints.'
            : 'No episodes synced yet. Click Sync Season above to load episodes.'}
        </p>
      ) : (
        <div className="space-y-2 max-h-72 overflow-y-auto pr-1">
          {milestones.map((ms) => {
            const isDropped = Boolean(ms.DroppedAt);
            const code = ms.Kind === 'episode' ? `S${String(ms.SeasonNumber).padStart(2, '0')}E${String(ms.EpisodeNumber).padStart(2, '0')}` : '';
            return (
              <div
                key={ms.ID}
                className={`rounded-md border p-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 ${
                  isDropped
                    ? 'border-[var(--pf-border)] bg-[var(--pf-card)]'
                    : 'border-dashed border-[var(--pf-border)] bg-[var(--pf-card)]/60 opacity-80'
                }`}
              >
                <div className="flex items-start gap-2.5 min-w-0">
                  {ms.StillURL && (
                    <img
                      src={resolveImageUrl(ms.StillURL)}
                      alt={ms.Title}
                      className="w-16 h-10 object-cover rounded shrink-0 bg-tertiary-950"
                    />
                  )}
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5 text-xs font-semibold">
                      {code && <span className="font-mono text-primary-600 dark:text-primary-400">{code}</span>}
                      <span className="truncate">{ms.Title}</span>
                      {isDropped ? (
                        <span className="text-[10px] px-1.5 py-0.2 rounded bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300">
                          Dropped
                        </span>
                      ) : (
                        <span className="text-[10px] px-1.5 py-0.2 rounded bg-slate-200 text-slate-700 dark:bg-slate-600/30 dark:text-slate-300">
                          Queued
                        </span>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--pf-muted)] mt-0.5">
                      {ms.RuntimeMinutes > 0 && (
                        <span className="inline-flex items-center gap-0.5">
                          <Clock className="w-3 h-3" /> {ms.RuntimeMinutes}m
                        </span>
                      )}
                      {ms.ChapterRange && <span>{ms.ChapterRange}</span>}
                      {ms.completionCount > 0 && (
                        <span>{ms.completionCount} caught up</span>
                      )}
                      {ms.ratingCount > 0 && (
                        <span className="text-primary-600 dark:text-primary-400 font-semibold">
                          Server ★ {ms.serverRating.toFixed(1)}
                        </span>
                      )}
                    </div>
                  </div>
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
                  {ratingMsId === ms.ID ? (
                    <div className="inline-flex items-center gap-1">
                      <input
                        type="number"
                        step="0.5"
                        min="1"
                        max="10"
                        value={msRatingVal}
                        onChange={(e) => setMsRatingVal(e.target.value)}
                        className="pf-input w-14 px-1.5 py-0.5 text-xs font-mono"
                      />
                      <button
                        type="button"
                        disabled={busyMsId === ms.ID}
                        onClick={() => {
                          const parsed = parseFloat(msRatingVal);
                          if (!Number.isFinite(parsed) || parsed < 1 || parsed > 10) {
                            toast.error('Rating must be between 1.0 and 10.0.');
                            return;
                          }
                          void handleToggleMilestone(ms, true, parsed);
                        }}
                        className="px-2 py-1 rounded bg-primary-500 text-white text-[11px] font-semibold cursor-pointer disabled:opacity-50"
                      >
                        Save
                      </button>
                      <button
                        type="button"
                        onClick={() => setRatingMsId(null)}
                        className="px-2 py-1 rounded border border-[var(--pf-border)] text-[11px] font-medium cursor-pointer hover:border-red-500"
                      >
                        Cancel
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      onClick={() => {
                        setRatingMsId(ms.ID);
                        setMsRatingVal(ms.myRating ? String(ms.myRating) : '8.5');
                      }}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded border border-[var(--pf-border)] hover:border-primary-500 text-[11px] font-medium cursor-pointer"
                    >
                      <Star className="w-3 h-3 text-amber-500" />
                      {ms.myRating ? ms.myRating : 'Rate'}
                    </button>
                  )}

                  <button
                    type="button"
                    disabled={busyMsId === ms.ID}
                    onClick={() => void handleToggleMilestone(ms, !ms.completedByMe)}
                    className={`inline-flex items-center gap-1 px-2.5 py-1 rounded text-[11px] font-semibold transition cursor-pointer ${
                      ms.completedByMe
                        ? 'bg-emerald-600 text-white'
                        : 'border border-[var(--pf-border)] hover:border-emerald-500 text-[var(--pf-text)]'
                    }`}
                  >
                    <Check className="w-3 h-3" />
                    {ms.completedByMe ? (isBook ? 'Read' : 'Watched') : isBook ? 'Mark Read' : 'Watched'}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
