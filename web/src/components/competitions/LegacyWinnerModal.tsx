import React, { useEffect, useState } from 'react';
import { Award, X } from 'lucide-react';
import { apiFetch } from '../../api';
import { GuildMemberOption, PointsCompetitionDTO } from '../../types';
import { useToast } from '../Toast';

interface Props {
  guildId: string;
  open: boolean;
  editing: PointsCompetitionDTO | null;
  onClose: () => void;
  onSaved: () => void;
}

function toDateInputValue(iso?: string | null): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export const LegacyWinnerModal: React.FC<Props> = ({
  guildId,
  open,
  editing,
  onClose,
  onSaved,
}) => {
  const toast = useToast();
  const [members, setMembers] = useState<GuildMemberOption[]>([]);
  const [name, setName] = useState('');
  const [endDate, setEndDate] = useState('');
  const [winnerMode, setWinnerMode] = useState<'member' | 'custom'>('member');
  const [winnerDiscordId, setWinnerDiscordId] = useState('');
  const [winnerNameFallback, setWinnerNameFallback] = useState('');
  const [winnerPoints, setWinnerPoints] = useState('');
  const [notes, setNotes] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (!open) return;
    apiFetch<{ members: GuildMemberOption[] }>(`/api/guilds/${guildId}/members`)
      .then((res) => setMembers(res.members || []))
      .catch(() => setMembers([]));

    if (editing) {
      setName(editing.name || '');
      setEndDate(toDateInputValue(editing.completedAt || editing.endsAt));
      const hasDiscordId = Boolean(editing.winnerDiscordId || editing.winnerDiscordIds?.[0]);
      setWinnerMode(hasDiscordId ? 'member' : 'custom');
      setWinnerDiscordId(editing.winnerDiscordId || editing.winnerDiscordIds?.[0] || '');
      setWinnerNameFallback(editing.winnerNameFallback || '');
      setWinnerPoints(editing.winnerPoints ? String(editing.winnerPoints) : '');
      setNotes(editing.notes || '');
    } else {
      setName('');
      setEndDate('');
      setWinnerMode('member');
      setWinnerDiscordId('');
      setWinnerNameFallback('');
      setWinnerPoints('');
      setNotes('');
    }
  }, [open, guildId, editing]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) {
      toast.error('Competition name is required.');
      return;
    }
    if (winnerMode === 'member' && !winnerDiscordId) {
      toast.error('Select a Discord member or switch to Custom Name.');
      return;
    }
    if (winnerMode === 'custom' && !winnerNameFallback.trim()) {
      toast.error('Enter the winner name.');
      return;
    }

    const ptsNum = winnerPoints.trim() ? Number(winnerPoints) : 0;
    if (Number.isNaN(ptsNum) || ptsNum < 0) {
      toast.error('Winning points must be 0 or greater.');
      return;
    }

    setSubmitting(true);
    try {
      const payload = {
        name: name.trim(),
        periodLabel: '',
        completedAt: endDate.trim(),
        winnerDiscordId: winnerMode === 'member' ? winnerDiscordId : '',
        winnerNameFallback: winnerMode === 'custom' ? winnerNameFallback.trim() : '',
        winnerPoints: ptsNum,
        notes: notes.trim(),
      };
      if (editing) {
        await apiFetch(`/api/guilds/${guildId}/competitions/legacy/${editing.id}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        toast.success('Updated past competition winner!');
      } else {
        await apiFetch(`/api/guilds/${guildId}/competitions/legacy`, {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast.success('Added past competition winner!');
      }
      onSaved();
      onClose();
    } catch (err: any) {
      toast.error(err?.message || 'Failed to save past winner');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 backdrop-blur-xs p-4">
      <div className="pf-card w-full max-w-md max-h-[90vh] overflow-y-auto p-5 sm:p-6 space-y-4">
        <div className="flex items-start justify-between gap-3">
          <div>
            <div className="pf-micro text-secondary-600 dark:text-secondary-300">Hall of Fame History</div>
            <h3 className="text-lg font-bold flex items-center gap-2 mt-0.5">
              <Award className="w-5 h-5 text-secondary-600 dark:text-secondary-300" />
              {editing ? 'Edit Past Winner' : 'Add Past Winner'}
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="text-xs font-medium block mb-1">Competition / Season Name *</label>
            <input
              type="text"
              required
              maxLength={120}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g., Pre-Bot Season 1"
              className="pf-input w-full px-3 py-2 text-sm"
            />
          </div>

          <div>
            <label className="text-xs font-medium block mb-1">End Date (optional)</label>
            <input
              type="date"
              value={endDate}
              onChange={(e) => setEndDate(e.target.value)}
              className="pf-input w-full px-3 py-2 text-sm"
            />
            <p className="text-[11px] text-[var(--pf-muted)] mt-1">
              Used to sort Past Competitions newest to oldest (defaults to today if left blank).
            </p>
          </div>

          <div>
            <label className="text-xs font-medium block mb-1.5">Winner *</label>
            <div className="inline-flex rounded-md border border-[var(--pf-border)] overflow-hidden mb-2">
              <button
                type="button"
                onClick={() => setWinnerMode('member')}
                className={`px-3 py-1 text-xs font-medium cursor-pointer ${
                  winnerMode === 'member'
                    ? 'bg-primary-100 dark:bg-primary-500/20 text-primary-800 dark:text-primary-200'
                    : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                Discord Member
              </button>
              <button
                type="button"
                onClick={() => setWinnerMode('custom')}
                className={`px-3 py-1 text-xs font-medium cursor-pointer ${
                  winnerMode === 'custom'
                    ? 'bg-primary-100 dark:bg-primary-500/20 text-primary-800 dark:text-primary-200'
                    : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                Custom / Former Member
              </button>
            </div>

            {winnerMode === 'member' ? (
              <select
                value={winnerDiscordId}
                onChange={(e) => setWinnerDiscordId(e.target.value)}
                className="pf-input w-full px-3 py-2 text-sm"
              >
                <option value="">-- Select member --</option>
                {members.map((m) => (
                  <option key={m.discordId} value={m.discordId}>
                    {m.username}
                  </option>
                ))}
              </select>
            ) : (
              <input
                type="text"
                maxLength={120}
                value={winnerNameFallback}
                onChange={(e) => setWinnerNameFallback(e.target.value)}
                placeholder="Enter display name"
                className="pf-input w-full px-3 py-2 text-sm"
              />
            )}
          </div>

          <div>
            <label className="text-xs font-medium block mb-1">Winning Score (optional)</label>
            <input
              type="number"
              step="0.1"
              min="0"
              value={winnerPoints}
              onChange={(e) => setWinnerPoints(e.target.value)}
              placeholder="e.g., 14500"
              className="pf-input w-full px-3 py-2 text-sm"
            />
          </div>

          <div>
            <label className="text-xs font-medium block mb-1">Notes (optional)</label>
            <textarea
              rows={2}
              maxLength={500}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="Memorable highlights from that season..."
              className="pf-input w-full px-3 py-2 text-sm"
            />
          </div>

          <div className="flex items-center justify-end gap-2.5 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="px-3.5 py-2 text-sm rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="pf-btn-primary px-4 py-2 text-sm font-semibold rounded-md cursor-pointer disabled:opacity-50"
            >
              {submitting ? 'Saving...' : editing ? 'Save Changes' : 'Add Past Winner'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
