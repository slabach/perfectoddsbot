import React, { useEffect, useState } from 'react';
import { Plus, Save, Trash2 } from 'lucide-react';
import { apiFetch } from '../../api';
import { GuildSettingsPayload, WatchlistList } from '../../types';

interface Props {
  guildId: string;
}

export const SettingsTab: React.FC<Props> = ({ guildId }) => {
  const [data, setData] = useState<GuildSettingsPayload | null>(null);
  const [lists, setLists] = useState<WatchlistList[]>([]);
  const [saving, setSaving] = useState(false);
  const [banner, setBanner] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // New list form
  const [newListName, setNewListName] = useState('');
  const [newListTypes, setNewListTypes] = useState('movie,tv');
  const [newListCap, setNewListCap] = useState('0');
  const [newListSched, setNewListSched] = useState<'none' | 'monthly' | 'weekly'>('none');
  const [newListDay, setNewListDay] = useState('1');
  const [newListHour, setNewListHour] = useState('12');
  const [newListTz, setNewListTz] = useState('America/New_York');

  const load = async () => {
    try {
      const [sRes, lRes] = await Promise.all([
        apiFetch<GuildSettingsPayload>(`/api/guilds/${guildId}/settings`),
        apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`),
      ]);
      setData(sRes);
      setLists(lRes.lists || []);
    } catch (e: any) {
      setError(e.message);
    }
  };

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId]);

  const updateField = (key: string, val: any) => {
    if (!data) return;
    setData({ ...data, settings: { ...data.settings, [key]: val } });
  };

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!data) return;
    setSaving(true);
    setError(null);
    setBanner(null);
    try {
      const updated = await apiFetch<GuildSettingsPayload>(`/api/guilds/${guildId}/settings`, {
        method: 'PATCH',
        body: JSON.stringify(data.settings),
      });
      setData(updated);
      setBanner('Server settings saved.');
    } catch (err: any) {
      setError(err.message);
    } finally {
      setSaving(false);
    }
  };

  const handleCreateList = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setBanner(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/lists`, {
        method: 'POST',
        body: JSON.stringify({
          name: newListName,
          allowedMediaTypes: newListTypes,
          maxItemsPerUser: parseInt(newListCap, 10) || 0,
          scheduleType: newListSched,
          scheduleDay: parseInt(newListDay, 10) || 1,
          scheduleHour: parseInt(newListHour, 10) || 12,
          scheduleTimezone: newListTz,
          channelId: data?.settings.watchlistChannelId || '',
        }),
      });
      setNewListName('');
      setBanner('Named list created.');
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleSetDefault = async (listId: number) => {
    try {
      await apiFetch(`/api/guilds/${guildId}/lists/${listId}`, {
        method: 'PATCH',
        body: JSON.stringify({ isDefault: true }),
      });
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDeleteList = async (list: WatchlistList) => {
    if (!confirm(`Delete list "${list.Name}" and all its items?`)) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/lists/${list.ID}`, { method: 'DELETE' });
      load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  if (!data) return <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading settings...</div>;
  const s = data.settings;

  return (
    <div className="space-y-6">
      {banner && <div className="rounded-md bg-pf-win/15 border border-pf-win/40 px-4 py-2.5 text-sm text-green-400">{banner}</div>}
      {error && <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 px-4 py-2.5 text-sm text-red-400">{error}</div>}

      <form onSubmit={handleSaveSettings} className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Watchlist Settings Card */}
        <div className="pf-card p-5 space-y-3.5">
          <div className="pf-micro text-primary-400">Watchlist Configuration</div>
          <label className="flex items-center justify-between text-sm">
            <span>Enable Watchlist Module</span>
            <input
              type="checkbox"
              checked={s.watchlistExpansion}
              onChange={(e) => updateField('watchlistExpansion', e.target.checked)}
            />
          </label>
          <div>
            <label className="text-xs text-[var(--pf-muted)] block mb-1">Streaming Region (2-letter ISO)</label>
            <input
              maxLength={2}
              value={s.watchlistRegion}
              onChange={(e) => updateField('watchlistRegion', e.target.value.toUpperCase())}
              className="pf-input w-24 px-3 py-1.5 text-sm font-mono uppercase"
            />
          </div>
          <div>
            <label className="text-xs text-[var(--pf-muted)] block mb-1">Default Watchlist Channel</label>
            <select
              value={s.watchlistChannelId}
              onChange={(e) => updateField('watchlistChannelId', e.target.value)}
              className="pf-input w-full px-3 py-1.5 text-sm"
            >
              <option value="">Not set</option>
              {data.channels.map((ch) => (
                <option key={ch.id} value={ch.id}>
                  #{ch.name}
                </option>
              ))}
            </select>
          </div>
          <div className="grid grid-cols-3 gap-2">
            <div>
              <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Add Reward</label>
              <input
                type="number"
                step="1"
                min="0"
                value={s.watchlistRewardAdd}
                onChange={(e) => updateField('watchlistRewardAdd', parseFloat(e.target.value) || 0)}
                className="pf-input w-full px-2.5 py-1.5 text-sm"
              />
            </div>
            <div>
              <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Vote Reward</label>
              <input
                type="number"
                step="1"
                min="0"
                value={s.watchlistRewardVote}
                onChange={(e) => updateField('watchlistRewardVote', parseFloat(e.target.value) || 0)}
                className="pf-input w-full px-2.5 py-1.5 text-sm"
              />
            </div>
            <div>
              <label className="text-[11px] text-[var(--pf-muted)] block mb-1">Rate Reward</label>
              <input
                type="number"
                step="1"
                min="0"
                value={s.watchlistRewardRate}
                onChange={(e) => updateField('watchlistRewardRate', parseFloat(e.target.value) || 0)}
                className="pf-input w-full px-2.5 py-1.5 text-sm"
              />
            </div>
          </div>
        </div>

        {/* PerfectOddsBot Economy & Expansions Card */}
        <div className="pf-card p-5 space-y-3.5">
          <div className="pf-micro text-secondary-400">Economy & Card Expansions</div>
          <div>
            <label className="text-xs text-[var(--pf-muted)] block mb-1">Betting Payout Channel</label>
            <select
              value={s.betChannelId}
              onChange={(e) => updateField('betChannelId', e.target.value)}
              className="pf-input w-full px-3 py-1.5 text-sm"
            >
              <option value="">Not set</option>
              {data.channels.map((ch) => (
                <option key={ch.id} value={ch.id}>
                  #{ch.name}
                </option>
              ))}
            </select>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="text-xs text-[var(--pf-muted)] block mb-1">Points / Message</label>
              <input
                type="number"
                step="0.1"
                min="0"
                value={s.pointsPerMessage}
                onChange={(e) => updateField('pointsPerMessage', parseFloat(e.target.value) || 0)}
                className="pf-input w-full px-3 py-1.5 text-sm"
              />
            </div>
            <div>
              <label className="text-xs text-[var(--pf-muted)] block mb-1">Starting Points</label>
              <input
                type="number"
                step="10"
                min="0"
                value={s.startingPoints}
                onChange={(e) => updateField('startingPoints', parseFloat(e.target.value) || 0)}
                className="pf-input w-full px-3 py-1.5 text-sm"
              />
            </div>
          </div>
          <div className="space-y-2 pt-1 text-sm">
            {[
              { key: 'cardDrawingEnabled', label: 'Card Drawing Enabled' },
              { key: 'tarotExpansion', label: 'Tarot Card Expansion' },
              { key: 'collegiateExpansion', label: 'Collegiate Card Expansion' },
              { key: 'syndicateExpansion', label: 'Syndicate Card Expansion' },
            ].map((t) => (
              <label key={t.key} className="flex items-center justify-between">
                <span>{t.label}</span>
                <input
                  type="checkbox"
                  checked={(s as any)[t.key]}
                  onChange={(e) => updateField(t.key, e.target.checked)}
                />
              </label>
            ))}
          </div>
        </div>

        <div className="lg:col-span-2 flex justify-end">
          <button
            disabled={saving}
            type="submit"
            className="inline-flex items-center gap-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-sm font-semibold px-5 py-2 cursor-pointer"
          >
            <Save className="w-4 h-4" /> {saving ? 'Saving...' : 'Save Server Settings'}
          </button>
        </div>
      </form>

      {/* Named Lists Manager */}
      <div className="pf-card p-5 space-y-4">
        <div>
          <div className="pf-micro text-primary-400">Named Server Lists & Wheel Schedules</div>
          <h3 className="pf-display text-base font-bold mt-0.5">Manage Lists</h3>
        </div>

        <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md">
          {lists.map((l) => (
            <div key={l.ID} className="p-3.5 flex flex-wrap items-center justify-between gap-3 text-sm">
              <div>
                <div className="font-semibold">
                  {l.Name}{' '}
                  {l.IsDefault && (
                    <span className="ml-1.5 text-[10px] uppercase bg-primary-500/20 text-primary-400 px-2 py-0.5 rounded">
                      Default
                    </span>
                  )}
                </div>
                <div className="text-xs text-[var(--pf-muted)]">
                  Types: {l.AllowedMediaTypes} • Cap: {l.MaxItemsPerUser > 0 ? `${l.MaxItemsPerUser}/user` : 'Unlimited'} •
                  Schedule: {l.ScheduleType}
                  {l.NextSpinAt ? ` (Next: ${new Date(l.NextSpinAt).toLocaleString()})` : ''}
                </div>
              </div>
              <div className="flex items-center gap-2">
                {!l.IsDefault && (
                  <button
                    onClick={() => handleSetDefault(l.ID)}
                    className="text-xs border border-[var(--pf-border)] hover:border-primary-500 rounded px-2.5 py-1 cursor-pointer"
                  >
                    Set Default
                  </button>
                )}
                <button
                  onClick={() => handleDeleteList(l)}
                  className="p-1.5 text-red-400 hover:text-red-300 cursor-pointer"
                  title="Delete list"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            </div>
          ))}
        </div>

        <form onSubmit={handleCreateList} className="pt-2 space-y-3 border-t border-[var(--pf-border)]">
          <div className="pf-micro text-[var(--pf-muted)]">Create New Named List</div>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
            <input
              required
              value={newListName}
              onChange={(e) => setNewListName(e.target.value)}
              placeholder="List Name (e.g., Movie Club)"
              className="pf-input px-3 py-2 text-sm"
            />
            <select value={newListTypes} onChange={(e) => setNewListTypes(e.target.value)} className="pf-input px-3 py-2 text-sm">
              <option value="movie,tv">Movies & TV Shows</option>
              <option value="movie">Movies Only</option>
              <option value="tv">TV Shows Only</option>
            </select>
            <input
              type="number"
              min={0}
              value={newListCap}
              onChange={(e) => setNewListCap(e.target.value)}
              placeholder="Max picks/user (0 = unlimited)"
              className="pf-input px-3 py-2 text-sm"
            />
          </div>
          <div className="grid grid-cols-2 md:grid-cols-4 gap-2.5">
            <select
              value={newListSched}
              onChange={(e) => setNewListSched(e.target.value as any)}
              className="pf-input px-3 py-2 text-sm"
            >
              <option value="none">Manual Spin Only</option>
              <option value="monthly">Monthly Spin</option>
              <option value="weekly">Weekly Spin</option>
            </select>
            <input
              type="number"
              min={0}
              max={28}
              value={newListDay}
              onChange={(e) => setNewListDay(e.target.value)}
              placeholder="Day (1-28 or 0-6)"
              className="pf-input px-3 py-2 text-sm"
            />
            <input
              type="number"
              min={0}
              max={23}
              value={newListHour}
              onChange={(e) => setNewListHour(e.target.value)}
              placeholder="Hour (0-23)"
              className="pf-input px-3 py-2 text-sm"
            />
            <input
              value={newListTz}
              onChange={(e) => setNewListTz(e.target.value)}
              placeholder="America/New_York"
              className="pf-input px-3 py-2 text-sm"
            />
          </div>
          <div className="flex justify-end">
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-4 py-2 cursor-pointer"
            >
              <Plus className="w-4 h-4" /> Create List
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
