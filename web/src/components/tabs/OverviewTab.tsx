import React, { useEffect, useState } from 'react';
import { Download, Upload, Link2, Trash2, Copy, Check, ShieldAlert, Settings } from 'lucide-react';
import { apiFetch } from '../../api';
import { GuildOverview } from '../../types';
import { ImportResult, ImportWatchlistModal } from '../ImportWatchlistModal';

interface Props {
  overview: GuildOverview;
  onRefresh: () => void;
  onJumpSettings: () => void;
}

export const OverviewTab: React.FC<Props> = ({ overview, onRefresh, onJumpSettings }) => {
  const { guild, counts } = overview;
  const [shareUrl, setShareUrl] = useState(guild.shareUrl || '');
  const [copied, setCopied] = useState(false);
  const [confirmName, setConfirmName] = useState('');
  const [showImport, setShowImport] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setShareUrl(guild.shareUrl || '');
  }, [guild.shareUrl]);

  const handleGenerateShare = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await apiFetch<{ shareUrl: string }>(`/api/guilds/${guild.id}/share-link`, { method: 'POST' });
      setShareUrl(res.shareUrl);
      setMessage('Public read-only share link generated.');
      onRefresh();
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  const handleRevokeShare = async () => {
    setBusy(true);
    setError(null);
    try {
      await apiFetch(`/api/guilds/${guild.id}/share-link`, { method: 'DELETE' });
      setShareUrl('');
      setMessage('Public share link revoked.');
      onRefresh();
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  const handleCopy = async () => {
    if (!shareUrl) return;
    try {
      await navigator.clipboard.writeText(shareUrl);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setError('Could not copy to clipboard — copy the link manually.');
    }
  };

  const handleDangerWipe = async () => {
    setBusy(true);
    setError(null);
    setMessage(null);
    try {
      await apiFetch(`/api/guilds/${guild.id}/danger/watchlist`, {
        method: 'DELETE',
        body: JSON.stringify({ confirmName }),
      });
      setConfirmName('');
      setMessage('All Watchlist data for this server has been cleared.');
      onRefresh();
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-5">
      {message && (
        <div className="rounded-md bg-green-100 dark:bg-pf-win/15 border border-green-500/40 dark:border-pf-win/40 px-4 py-2.5 text-sm text-green-900 dark:text-green-400">
          {message}
        </div>
      )}
      {error && (
        <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-4 py-2.5 text-sm text-red-800 dark:text-red-400">
          {error}
        </div>
      )}

      {/* Snapshot KPIs */}
      <div className="pf-card p-5">
        <div className="pf-micro text-[var(--pf-muted)] mb-1">Server Snapshot</div>
        <h2 className="pf-display text-lg font-bold mb-4">What PerfectOddsBot Stores Here</h2>
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
          {[
            { label: 'Watchlist Titles', value: counts.titles, accent: 'border-l-primary-500' },
            { label: 'Named Lists', value: counts.lists, accent: 'border-l-tertiary-400' },
            { label: 'Polls Run', value: counts.polls, accent: 'border-l-pf-win' },
            { label: 'Active Bets', value: counts.activeBets, accent: 'border-l-secondary-500' },
          ].map((stat) => (
            <div
              key={stat.label}
              className={`rounded-md border border-[var(--pf-border)] border-l-4 ${stat.accent} bg-[var(--pf-card-alt)] p-4`}
            >
              <div className="text-2xl font-bold">{stat.value}</div>
              <div className="text-xs text-[var(--pf-muted)] mt-0.5">{stat.label}</div>
            </div>
          ))}
        </div>
      </div>

      {/* Admin utilities */}
      {guild.isAdmin && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div className="pf-card p-5 flex flex-col justify-between gap-4">
            <div>
              <h3 className="font-semibold text-base mb-1">Import / Export Watchlist</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Import your existing Watchlist bot JSON export, or download your server&apos;s lists, titles, tags, ratings, and polls as JSON.
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                onClick={() => setShowImport(true)}
                className="flex-1 inline-flex items-center justify-center gap-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 font-medium text-sm px-3.5 py-2 transition cursor-pointer"
              >
                <Upload className="w-4 h-4" /> Import JSON
              </button>
              <a
                href={`/api/guilds/${guild.id}/export`}
                className="flex-1 inline-flex items-center justify-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white font-medium text-sm px-3.5 py-2 transition"
              >
                <Download className="w-4 h-4" /> Export JSON
              </a>
            </div>
          </div>

          <div className="pf-card p-5 flex flex-col justify-between gap-4">
            <div>
              <h3 className="font-semibold text-base mb-1">Public Read-Only Share Link</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Optional read-only link exposing only Watchlist & Insights (no settings, activity log, or write access).
              </p>
            </div>
            {shareUrl ? (
              <div className="space-y-2">
                <div className="flex items-center gap-1.5">
                  <input readOnly value={shareUrl} className="pf-input text-xs px-2.5 py-1.5 flex-1 min-w-0" />
                  <button
                    onClick={handleCopy}
                    className="p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 transition"
                    title="Copy link"
                  >
                    {copied ? <Check className="w-4 h-4 text-green-400" /> : <Copy className="w-4 h-4" />}
                  </button>
                </div>
                <button
                  disabled={busy}
                  onClick={handleRevokeShare}
                  className="text-xs text-red-400 hover:underline cursor-pointer"
                >
                  Revoke public link
                </button>
              </div>
            ) : (
              <button
                disabled={busy}
                onClick={handleGenerateShare}
                className="inline-flex items-center justify-center gap-2 rounded-md bg-tertiary-600 hover:bg-tertiary-500 text-white font-medium text-sm px-4 py-2 transition cursor-pointer"
              >
                <Link2 className="w-4 h-4" /> Generate Share Link
              </button>
            )}
          </div>

          <div className="pf-card p-5 flex flex-col justify-between gap-4">
            <div>
              <h3 className="font-semibold text-base mb-1">Server Settings</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
                Configure streaming region, named lists, per-user caps, automated wheel spin schedules, economy, and card expansions.
              </p>
            </div>
            <button
              onClick={onJumpSettings}
              className="inline-flex items-center justify-center gap-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 font-medium text-sm px-4 py-2 transition cursor-pointer"
            >
              <Settings className="w-4 h-4" /> Open Settings
            </button>
          </div>
        </div>
      )}

      {/* Danger Zone */}
      {guild.isAdmin && (
        <div className="pf-card p-5 border-red-500/35">
          <div className="flex items-center gap-2 text-red-400 pf-micro mb-2">
            <ShieldAlert className="w-4 h-4" /> Danger Zone
          </div>
          <h3 className="font-semibold text-base mb-1">Delete all Watchlist data for this server</h3>
          <p className="text-xs text-[var(--pf-muted)] mb-4">
            Permanently removes this server's watchlists, items, ratings, polls, spin pools, and activity log. Does not affect user points or sports bets. Type{' '}
            <span className="font-mono text-[var(--pf-text)] font-semibold">{guild.name}</span> to confirm.
          </p>
          <div className="flex flex-col sm:flex-row gap-2.5 max-w-lg">
            <input
              value={confirmName}
              onChange={(e) => setConfirmName(e.target.value)}
              placeholder={`Type "${guild.name}" to confirm`}
              className="pf-input text-sm px-3 py-2 flex-1"
            />
            <button
              disabled={busy || confirmName.trim().toLowerCase() !== guild.name.trim().toLowerCase()}
              onClick={handleDangerWipe}
              className="inline-flex items-center justify-center gap-1.5 rounded-md bg-pf-loss disabled:opacity-40 hover:bg-red-700 text-white font-medium text-sm px-4 py-2 transition cursor-pointer"
            >
              <Trash2 className="w-4 h-4" /> Delete All Data
            </button>
          </div>
        </div>
      )}
      {guild.isAdmin && showImport && (
        <ImportWatchlistModal
          guildId={guild.id}
          onClose={() => setShowImport(false)}
          onImported={(res: ImportResult) => {
            setShowImport(false);
            const extras: string[] = [];
            if (res.skipped > 0) extras.push(`${res.skipped} duplicate(s) skipped`);
            if (res.unresolvedUsers > 0) extras.push(`${res.unresolvedUsers} unresolved user(s)`);
            setMessage(
              `Imported ${res.imported} title(s) into "${res.listName}"${extras.length ? ` (${extras.join(', ')})` : ''}.`
            );
            onRefresh();
          }}
        />
      )}
    </div>
  );
};
