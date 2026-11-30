import React, { useEffect, useState } from 'react';
import { Plus, Search, Star, Trash2, ExternalLink, Film, Tv, Sparkles, X } from 'lucide-react';
import { apiFetch } from '../../api';
import { MediaSearchHit, WatchlistItem, WatchlistList } from '../../types';

interface Props {
  guildId: string;
  isAdmin: boolean;
  currentUserId: string;
  readOnly?: boolean;
  initialLists?: WatchlistList[];
  initialItems?: WatchlistItem[];
}

export const WatchlistTab: React.FC<Props> = ({
  guildId,
  isAdmin,
  currentUserId,
  readOnly = false,
  initialLists,
  initialItems,
}) => {
  const [lists, setLists] = useState<WatchlistList[]>(initialLists || []);
  const [selectedListId, setSelectedListId] = useState<string>('all');
  const [statusFilter, setStatusFilter] = useState<string>('unwatched');
  const [typeFilter, setTypeFilter] = useState<string>('all');
  const [searchText, setSearchText] = useState('');
  const [items, setItems] = useState<WatchlistItem[]>(initialItems || []);
  const [loading, setLoading] = useState(!readOnly);
  const [banner, setBanner] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Add modal state
  const [showAdd, setShowAdd] = useState(false);
  const [addListId, setAddListId] = useState<number>(0);
  const [addQuery, setAddQuery] = useState('');
  const [addTags, setAddTags] = useState('');
  const [searchHits, setSearchHits] = useState<MediaSearchHit[]>([]);
  const [searching, setSearching] = useState(false);

  // Rate modal state
  const [ratingItem, setRatingItem] = useState<WatchlistItem | null>(null);
  const [rateScore, setRateScore] = useState('8.0');
  const [rateReview, setRateReview] = useState('');

  // Wheel spin busy state
  const [spinning, setSpinning] = useState(false);

  const loadData = async () => {
    if (readOnly) return;
    setLoading(true);
    setError(null);
    try {
      const [listsRes, itemsRes] = await Promise.all([
        apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`),
        apiFetch<{ items: WatchlistItem[] }>(
          `/api/guilds/${guildId}/items?listId=${selectedListId}&status=${statusFilter}&type=${typeFilter}&q=${encodeURIComponent(searchText)}`
        ),
      ]);
      setLists(listsRes.lists || []);
      setItems(itemsRes.items || []);
      if (addListId === 0 && listsRes.lists?.length) {
        setAddListId(listsRes.lists[0].ID);
      }
    } catch (e: any) {
      setError(e.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId, selectedListId, statusFilter, typeFilter]);

  useEffect(() => {
    if (!showAdd || addQuery.trim().length < 2) {
      setSearchHits([]);
      return;
    }
    const timer = setTimeout(async () => {
      setSearching(true);
      try {
        const target = lists.find((l) => l.ID === addListId);
        const types = target?.AllowedMediaTypes || 'movie,tv';
        const res = await apiFetch<{ results: MediaSearchHit[] }>(
          `/api/search?q=${encodeURIComponent(addQuery)}&types=${encodeURIComponent(types)}`
        );
        setSearchHits(res.results || []);
      } catch {
        setSearchHits([]);
      } finally {
        setSearching(false);
      }
    }, 300);
    return () => clearTimeout(timer);
  }, [addQuery, addListId, showAdd, lists]);

  const displayedItems = readOnly
    ? items.filter((it) => {
        if (selectedListId !== 'all' && String(it.ListID) !== selectedListId) return false;
        if (statusFilter !== 'all' && it.Status !== statusFilter) return false;
        if (typeFilter !== 'all' && it.MediaType !== typeFilter) return false;
        if (searchText && !it.Title.toLowerCase().includes(searchText.toLowerCase())) return false;
        return true;
      })
    : items;

  const handleAddHit = async (hit?: MediaSearchHit) => {
    setError(null);
    setBanner(null);
    try {
      const payload: any = { listId: addListId, tags: addTags };
      if (hit) {
        payload.mediaType = hit.mediaType;
        payload.externalId = hit.externalId;
      } else {
        payload.query = addQuery;
      }
      const res = await apiFetch<{ item: WatchlistItem; pointsAwarded: number }>(`/api/guilds/${guildId}/items`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setShowAdd(false);
      setAddQuery('');
      setAddTags('');
      setSearchHits([]);
      setBanner(
        `Added "${res.item.Title}"${res.pointsAwarded > 0 ? ` (+${res.pointsAwarded} pts)` : ''} and synced to Discord.`
      );
      loadData();
    } catch (e: any) {
      setError(e.message);
    }
  };

  const handleStatusChange = async (item: WatchlistItem, newStatus: string) => {
    try {
      await apiFetch(`/api/guilds/${guildId}/items/${item.ID}`, {
        method: 'PATCH',
        body: JSON.stringify({ status: newStatus }),
      });
      loadData();
    } catch (e: any) {
      setError(e.message);
    }
  };

  const handleDelete = async (item: WatchlistItem) => {
    if (!confirm(`Remove "${item.Title}" from the watchlist?`)) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/items/${item.ID}`, { method: 'DELETE' });
      loadData();
    } catch (e: any) {
      setError(e.message);
    }
  };

  const handleSubmitRating = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ratingItem) return;
    setError(null);
    try {
      const res = await apiFetch<{ averageScore: number; pointsAwarded: number }>(
        `/api/guilds/${guildId}/items/${ratingItem.ID}/rate`,
        {
          method: 'POST',
          body: JSON.stringify({ score: parseFloat(rateScore), review: rateReview }),
        }
      );
      setBanner(
        `Rated "${ratingItem.Title}" (${rateScore}/10 — Server Avg: ${res.averageScore}/10)${
          res.pointsAwarded > 0 ? ` • +${res.pointsAwarded} pts` : ''
        }`
      );
      setRatingItem(null);
      loadData();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleSpinWheel = async () => {
    const targetList =
      selectedListId !== 'all'
        ? lists.find((l) => String(l.ID) === selectedListId)
        : lists.find((l) => l.IsDefault) || lists[0];
    if (!targetList) return;
    if (!confirm(`Run a fair equal-odds wheel spin on "${targetList.Name}"? This will announce the winner in Discord.`)) {
      return;
    }
    setSpinning(true);
    setError(null);
    setBanner(null);
    try {
      const res = await apiFetch<{ winner: WatchlistItem }>(`/api/guilds/${guildId}/lists/${targetList.ID}/spin`, {
        method: 'POST',
      });
      setBanner(`🎡 Wheel Spin Winner for ${targetList.Name}: "${res.winner.Title}"! Announced in Discord.`);
      loadData();
    } catch (e: any) {
      setError(e.message);
    } finally {
      setSpinning(false);
    }
  };

  return (
    <div className="space-y-4">
      {banner && (
        <div className="rounded-md bg-pf-win/15 border border-pf-win/40 px-4 py-2.5 text-sm text-green-400">
          {banner}
        </div>
      )}
      {error && (
        <div className="rounded-md bg-pf-loss/15 border border-pf-loss/40 px-4 py-2.5 text-sm text-red-400">
          {error}
        </div>
      )}

      {/* List Switcher + Actions */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={() => setSelectedListId('all')}
            className={`px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
              selectedListId === 'all'
                ? 'bg-primary-500 text-white'
                : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
            }`}
          >
            All Lists
          </button>
          {lists.map((l) => (
            <button
              key={l.ID}
              onClick={() => setSelectedListId(String(l.ID))}
              className={`px-3 py-1.5 rounded-md text-xs font-semibold transition cursor-pointer ${
                selectedListId === String(l.ID)
                  ? 'bg-primary-500 text-white'
                  : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              {l.Name}
              {l.MaxItemsPerUser > 0 ? ` (cap ${l.MaxItemsPerUser})` : ''}
            </button>
          ))}
        </div>

        {!readOnly && (
          <div className="flex items-center gap-2">
            {isAdmin && (
              <button
                disabled={spinning || lists.length === 0}
                onClick={handleSpinWheel}
                className="inline-flex items-center gap-1.5 rounded-md bg-secondary-500 hover:bg-secondary-600 disabled:opacity-50 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
              >
                <Sparkles className="w-4 h-4" /> {spinning ? 'Spinning...' : 'Spin Wheel'}
              </button>
            )}
            <button
              onClick={() => setShowAdd(true)}
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
            >
              <Plus className="w-4 h-4" /> Add Title
            </button>
          </div>
        )}
      </div>

      {/* Filters bar */}
      <div className="pf-card p-3 flex flex-wrap items-center gap-2.5">
        <div className="relative flex-1 min-w-[200px]">
          <Search className="w-4 h-4 absolute left-3 top-2.5 text-[var(--pf-muted)]" />
          <input
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && loadData()}
            placeholder="Filter titles..."
            className="pf-input w-full pl-9 pr-3 py-1.5 text-sm"
          />
        </div>
        <select
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
          className="pf-input px-3 py-1.5 text-sm"
        >
          <option value="unwatched">Unwatched (Queued)</option>
          <option value="watching">Now Watching</option>
          <option value="watched">Watched</option>
          <option value="all">All Statuses</option>
        </select>
        <select
          value={typeFilter}
          onChange={(e) => setTypeFilter(e.target.value)}
          className="pf-input px-3 py-1.5 text-sm"
        >
          <option value="all">Movies & TV</option>
          <option value="movie">Movies Only</option>
          <option value="tv">TV Shows Only</option>
        </select>
      </div>

      {/* Poster Grid */}
      {loading ? (
        <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading watchlist...</div>
      ) : displayedItems.length === 0 ? (
        <div className="pf-card p-10 text-center text-sm text-[var(--pf-muted)]">
          No titles match your current filters.
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
          {displayedItems.map((item) => {
            const canRemove = !readOnly && (isAdmin || item.AddedByDiscordID === currentUserId);
            const streamList = item.providers?.flatrate || item.providers?.free || [];
            return (
              <div key={item.ID} className="pf-card overflow-hidden flex flex-col">
                <div className="flex gap-3.5 p-3.5 flex-1">
                  {item.PosterURL ? (
                    <img
                      src={item.PosterURL}
                      alt={item.Title}
                      className="w-20 h-28 object-cover rounded shrink-0 bg-tertiary-950"
                    />
                  ) : (
                    <div className="w-20 h-28 rounded shrink-0 bg-tertiary-950 flex items-center justify-center text-[var(--pf-muted)]">
                      {item.MediaType === 'tv' ? <Tv className="w-6 h-6" /> : <Film className="w-6 h-6" />}
                    </div>
                  )}
                  <div className="min-w-0 flex-1 flex flex-col">
                    <div className="flex items-start justify-between gap-2">
                      <h3 className="font-semibold text-sm leading-snug line-clamp-2">
                        {item.Title}{' '}
                        {item.ReleaseYear > 0 && (
                          <span className="text-[var(--pf-muted)] font-normal">({item.ReleaseYear})</span>
                        )}
                      </h3>
                      <span
                        className={`shrink-0 text-[10px] uppercase font-bold px-2 py-0.5 rounded ${
                          item.Status === 'watching'
                            ? 'bg-primary-500/20 text-primary-400'
                            : item.Status === 'watched'
                            ? 'bg-pf-win/20 text-green-400'
                            : 'bg-tertiary-700/60 text-tertiary-200'
                        }`}
                      >
                        {item.Status}
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-[var(--pf-muted)] mt-1">
                      <span>{item.MediaType === 'tv' ? 'TV' : 'Movie'}</span>
                      {item.ExternalRating > 0 && <span>TMDB ★ {item.ExternalRating.toFixed(1)}</span>}
                      {item.ratingCount > 0 && (
                        <span className="text-primary-400 font-semibold">
                          Server ★ {item.serverRating.toFixed(1)} ({item.ratingCount})
                        </span>
                      )}
                    </div>

                    {item.Overview && (
                      <p className="text-xs text-[var(--pf-muted)] line-clamp-2 mt-1.5 leading-relaxed">
                        {item.Overview}
                      </p>
                    )}

                    {streamList.length > 0 && (
                      <div className="text-[11px] text-tertiary-300 mt-1.5 truncate">
                        Stream: {streamList.slice(0, 3).join(', ')}
                      </div>
                    )}

                    <div className="mt-auto pt-2 flex items-center justify-between text-[11px] text-[var(--pf-muted)]">
                      <span>by {item.AddedByUsername || 'Member'}</span>
                      <div className="flex items-center gap-2">
                        {item.TrailerURL && (
                          <a
                            href={item.TrailerURL}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-0.5 text-primary-400 hover:underline"
                          >
                            Trailer <ExternalLink className="w-3 h-3" />
                          </a>
                        )}
                        {item.IMDbID && (
                          <a
                            href={`https://www.imdb.com/title/${item.IMDbID}/`}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-0.5 text-primary-400 hover:underline"
                          >
                            IMDb <ExternalLink className="w-3 h-3" />
                          </a>
                        )}
                      </div>
                    </div>
                  </div>
                </div>

                {!readOnly && (
                  <div className="border-t border-[var(--pf-border)] px-3.5 py-2 bg-[var(--pf-card-alt)] flex items-center justify-between gap-2">
                    <button
                      onClick={() => {
                        setRatingItem(item);
                        setRateScore(item.userRating ? String(item.userRating) : '8.0');
                        setRateReview(item.userReview || '');
                      }}
                      className="inline-flex items-center gap-1 text-xs font-medium text-primary-400 hover:text-primary-300 cursor-pointer"
                    >
                      <Star className="w-3.5 h-3.5" />
                      {item.userRating ? `Rated ${item.userRating}/10` : 'Rate'}
                    </button>

                    <div className="flex items-center gap-2">
                      {isAdmin && (
                        <select
                          value={item.Status}
                          onChange={(e) => handleStatusChange(item, e.target.value)}
                          className="pf-input text-xs px-2 py-1"
                        >
                          <option value="unwatched">Unwatched</option>
                          <option value="watching">Watching</option>
                          <option value="watched">Watched</option>
                        </select>
                      )}
                      {canRemove && (
                        <button
                          onClick={() => handleDelete(item)}
                          className="p-1 text-red-400 hover:text-red-300 cursor-pointer"
                          title="Remove title"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      {/* Add Title Modal */}
      {showAdd && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="pf-card w-full max-w-lg p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="pf-display text-base font-bold">Add Title to Watchlist</h3>
              <button onClick={() => setShowAdd(false)} className="cursor-pointer text-[var(--pf-muted)]">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="space-y-3">
              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">Target List</label>
                <select
                  value={addListId}
                  onChange={(e) => setAddListId(Number(e.target.value))}
                  className="pf-input w-full px-3 py-2 text-sm"
                >
                  {lists.map((l) => (
                    <option key={l.ID} value={l.ID}>
                      {l.Name} ({l.AllowedMediaTypes})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">
                  Search Title or Paste IMDb / TMDB Link
                </label>
                <input
                  value={addQuery}
                  onChange={(e) => setAddQuery(e.target.value)}
                  placeholder="Inception or https://www.imdb.com/title/tt1375666/"
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>

              <div>
                <label className="pf-micro text-[var(--pf-muted)] block mb-1">Tags (optional, comma-separated)</label>
                <input
                  value={addTags}
                  onChange={(e) => setAddTags(e.target.value)}
                  placeholder="sci-fi, classic"
                  className="pf-input w-full px-3 py-2 text-sm"
                />
              </div>

              {searching && <div className="text-xs text-[var(--pf-muted)]">Searching TMDB...</div>}

              {searchHits.length > 0 && (
                <div className="max-h-60 overflow-y-auto divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md">
                  {searchHits.map((hit) => (
                    <button
                      key={hit.token}
                      onClick={() => handleAddHit(hit)}
                      className="w-full text-left px-3 py-2.5 hover:bg-primary-500/15 flex items-center justify-between text-sm transition cursor-pointer"
                    >
                      <span>
                        <span className="font-medium">{hit.title}</span>
                        {hit.releaseYear > 0 && (
                          <span className="text-[var(--pf-muted)] ml-1.5">({hit.releaseYear})</span>
                        )}
                      </span>
                      <span className="text-xs uppercase font-semibold text-primary-400">{hit.mediaType}</span>
                    </button>
                  ))}
                </div>
              )}

              {addQuery.includes('imdb.com') && searchHits.length === 0 && !searching && (
                <button
                  onClick={() => handleAddHit()}
                  className="w-full rounded-md bg-primary-500 hover:bg-primary-600 text-white text-sm font-semibold py-2 cursor-pointer"
                >
                  Add via IMDb Link
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Rating Modal */}
      {ratingItem && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={handleSubmitRating} className="pf-card w-full max-w-md p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="pf-display text-base font-bold">Rate: {ratingItem.Title}</h3>
              <button
                type="button"
                onClick={() => setRatingItem(null)}
                className="cursor-pointer text-[var(--pf-muted)]"
              >
                <X className="w-5 h-5" />
              </button>
            </div>
            <div>
              <label className="pf-micro text-[var(--pf-muted)] block mb-1">Score (1.0 – 10.0)</label>
              <input
                type="number"
                step="0.1"
                min="1"
                max="10"
                required
                value={rateScore}
                onChange={(e) => setRateScore(e.target.value)}
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
            <div>
              <label className="pf-micro text-[var(--pf-muted)] block mb-1">Mini-Review (optional)</label>
              <textarea
                rows={3}
                maxLength={500}
                value={rateReview}
                onChange={(e) => setRateReview(e.target.value)}
                placeholder="Quick thoughts..."
                className="pf-input w-full px-3 py-2 text-sm"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setRatingItem(null)}
                className="px-4 py-2 text-sm rounded-md border border-[var(--pf-border)] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                className="px-4 py-2 text-sm rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold cursor-pointer"
              >
                Save Rating
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
};
