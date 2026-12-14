import React, { useEffect, useRef, useState } from 'react';
import {
  BookOpen,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  Film,
  Globe,
  Pencil,
  Play,
  Star,
  Tag,
  Tv,
  X,
} from 'lucide-react';
import { apiFetch } from '../api';
import { handleExternalLinkClick, isDiscordActivity, resolveImageUrl } from '../discordActivity';
import { CommunityReviewsResponse, WatchlistItem } from '../types';
import { CurrencyConfig } from '../utils/currency';
import { ClubPanel } from './ClubPanel';

interface Props {
  guildId?: string;
  item: WatchlistItem;
  listName?: string;
  isAdmin: boolean;
  readOnly?: boolean;
  currency?: CurrencyConfig;
  onClose: () => void;
  onRate?: (item: WatchlistItem) => void;
  onEdit?: (item: WatchlistItem) => void;
  onStatusChange?: (item: WatchlistItem, newStatus: string) => void;
}

const YT_ID_RE = /^[A-Za-z0-9_-]{11}$/;

function extractYouTubeId(rawUrl: string): string | null {
  const trimmed = rawUrl.trim();
  if (!trimmed) return null;
  try {
    const u = new URL(trimmed);
    const host = u.hostname.toLowerCase().replace(/^www\./, '');
    let id: string | null = null;
    if (host === 'youtu.be') {
      id = u.pathname.split('/').filter(Boolean)[0] ?? null;
    } else if (host === 'youtube.com' || host === 'm.youtube.com' || host === 'youtube-nocookie.com') {
      if (u.pathname === '/watch') {
        id = u.searchParams.get('v');
      } else {
        const parts = u.pathname.split('/').filter(Boolean);
        if (parts.length >= 2 && (parts[0] === 'embed' || parts[0] === 'shorts' || parts[0] === 'v')) {
          id = parts[1];
        }
      }
    }
    return id && YT_ID_RE.test(id) ? id : null;
  } catch {
    return null;
  }
}

function isSafeHttpUrl(rawUrl: string): boolean {
  try {
    const u = new URL(rawUrl.trim());
    return u.protocol === 'https:' || u.protocol === 'http:';
  } catch {
    return false;
  }
}

function formatRuntime(minutes: number): string {
  if (!minutes || minutes <= 0) return '';
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  if (h === 0) return `${m}m`;
  if (m === 0) return `${h}h`;
  return `${h}h ${m}m`;
}

export const WatchlistDetailModal: React.FC<Props> = ({
  guildId,
  item,
  listName,
  isAdmin,
  readOnly = false,
  currency,
  onClose,
  onRate,
  onEdit,
  onStatusChange,
}) => {
  const serverReviews = item.recentReviews || [];
  const [community, setCommunity] = useState<CommunityReviewsResponse | null>(null);
  const [reviewsTab, setReviewsTab] = useState<'server' | 'all'>(() =>
    serverReviews.length > 0 ? 'server' : 'all'
  );
  const carouselRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  useEffect(() => {
    if (readOnly || !guildId) {
      setCommunity(null);
      return;
    }
    let active = true;
    apiFetch<CommunityReviewsResponse>(
      `/api/guilds/${encodeURIComponent(guildId)}/items/${item.ID}/community-reviews`
    )
      .then((res) => {
        if (!active) return;
        setCommunity(res);
        if (serverReviews.length === 0 && res.totalRatings > 0) {
          setReviewsTab('all');
        }
      })
      .catch(() => {
        if (active) setCommunity(null);
      });
    return () => {
      active = false;
    };
  }, [guildId, item.ID, item.ratingCount, item.userRating, item.userReview, readOnly, serverReviews.length]);

  const scrollCarousel = (dir: -1 | 1) => {
    if (!carouselRef.current) return;
    carouselRef.current.scrollBy({ left: dir * 280, behavior: 'smooth' });
  };

  const ytId = item.TrailerURL ? extractYouTubeId(item.TrailerURL) : null;
  const safeTrailerUrl = item.TrailerURL && isSafeHttpUrl(item.TrailerURL) ? item.TrailerURL.trim() : '';
  const imdbUrl = item.IMDbID ? `https://www.imdb.com/title/${encodeURIComponent(item.IMDbID)}/` : '';
  const tmdbUrl =
    item.ExternalSource?.toLowerCase() === 'tmdb' && item.ExternalID
      ? `https://www.themoviedb.org/${item.MediaType === 'tv' ? 'tv' : 'movie'}/${encodeURIComponent(item.ExternalID)}`
      : '';
  const runtimeLabel = formatRuntime(item.RuntimeMinutes);

  const providerBuckets: Array<{ label: string; items: string[]; accent: string }> = [
    {
      label: 'Stream',
      items: item.providers?.flatrate || [],
      accent: 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400',
    },
    {
      label: 'Free',
      items: item.providers?.free || [],
      accent: 'bg-primary-500/15 text-primary-600 dark:text-primary-400',
    },
    {
      label: 'Rent',
      items: item.providers?.rent || [],
      accent: 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-text)]',
    },
    {
      label: 'Buy',
      items: item.providers?.buy || [],
      accent: 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]',
    },
  ].filter((b) => b.items.length > 0);

  const genreSet = new Set((item.genres || []).map((g) => g.trim().toLowerCase()));
  const uniqueTags = (item.Tags || []).filter((t) => !genreSet.has(t.Name.trim().toLowerCase()));
  const genresText = (item.genres || []).join(', ');
  const addedDate = item.CreatedAt ? new Date(item.CreatedAt).toLocaleDateString() : '';
  const ratingSource = (item.ExternalRatingSource || '').toLowerCase();
  const hasImdbScore = item.ExternalRating > 0 && !!imdbUrl && ratingSource !== 'tmdb';
  const hasTmdbScore = item.ExternalRating > 0 && !!tmdbUrl && ratingSource === 'tmdb';
  const hasStandaloneScore = item.ExternalRating > 0 && !hasImdbScore && !hasTmdbScore;
  const hasFooterActions = !readOnly && (!!onRate || (isAdmin && (!!onEdit || !!onStatusChange)));

  const statusBadgeCls =
    item.Status === 'watching'
      ? 'bg-primary-500/20 text-primary-600 dark:text-primary-400'
      : item.Status === 'watched'
      ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
      : 'bg-tertiary-700/80 text-white dark:bg-tertiary-700/60 dark:text-tertiary-200';

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="wl-detail-title"
      className="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-center justify-center p-3 sm:p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="pf-card w-full max-w-2xl max-h-[90dvh] flex flex-col overflow-hidden shadow-2xl">
        {/* Top bar */}
        <div className="shrink-0 flex items-center justify-between gap-2 px-4 sm:px-5 py-3 border-b border-[var(--pf-border)] bg-[var(--pf-card)]">
          <div className="flex items-center gap-2.5 min-w-0">
            <span className="pf-micro text-primary-500 dark:text-primary-400 truncate">
              {item.MediaType === 'tv' ? 'TV Show' : item.MediaType === 'book' ? 'Book' : 'Movie'}
              {listName ? ` • ${listName}` : ''}
            </span>
            <span className={`shrink-0 text-[10px] uppercase font-bold px-2 py-0.5 rounded ${statusBadgeCls}`}>
              {item.Status}
            </span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close details"
            className="p-1.5 -mr-1.5 rounded-md text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer shrink-0"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        {/* Scrollable body */}
        <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-5">
          {/* Hero section: Poster + Consolidated Metadata + Desktop Synopsis + Colored Brand Links */}
          <div className="flex gap-3.5 sm:gap-5 items-start">
            {item.PosterURL ? (
              <img
                src={resolveImageUrl(item.PosterURL)}
                alt={item.Title}
                className="w-24 h-36 sm:w-36 sm:h-54 object-cover rounded-lg shadow-md shrink-0 bg-tertiary-950"
              />
            ) : (
              <div className="w-24 h-36 sm:w-36 sm:h-54 rounded-lg shrink-0 bg-tertiary-950 flex items-center justify-center text-[var(--pf-muted)]">
                {item.MediaType === 'tv' ? <Tv className="w-7 h-7" /> : item.MediaType === 'book' ? <BookOpen className="w-7 h-7" /> : <Film className="w-7 h-7" />}
              </div>
            )}

            <div className="min-w-0 flex-1 flex flex-col gap-2.5 sm:min-h-[13.5rem]">
              {/* Title + Consolidated Metadata Line */}
              <div className="space-y-1">
                <h2 id="wl-detail-title" className="text-base sm:text-xl font-bold leading-snug">
                  {item.Title}
                  {item.ReleaseYear > 0 && (
                    <span className="text-[var(--pf-muted)] font-normal ml-1.5">({item.ReleaseYear})</span>
                  )}
                </h2>

                <div className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-xs text-[var(--pf-muted)]">
                  {runtimeLabel && <span>{runtimeLabel}</span>}
                  {runtimeLabel && genresText && <span aria-hidden="true">•</span>}
                  {genresText && <span className="text-[var(--pf-text)] font-medium">{genresText}</span>}
                  {(runtimeLabel || genresText) && <span aria-hidden="true">•</span>}
                  <span>
                    Added by <strong className="text-[var(--pf-text)] font-medium">{item.AddedByUsername || 'Member'}</strong>
                    {addedDate ? ` (${addedDate})` : ''}
                  </span>
                </div>

                {/* Custom user tags (only rendered when unique from genres) */}
                {uniqueTags.length > 0 && (
                  <div className="flex flex-wrap items-center gap-1.5 pt-1">
                    {uniqueTags.map((t) => (
                      <span
                        key={t.ID}
                        className="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-md bg-primary-500/10 text-primary-600 dark:text-primary-400 font-medium"
                      >
                        <Tag className="w-2.5 h-2.5" />
                        {t.Name}
                      </span>
                    ))}
                  </div>
                )}
              </div>

              {/* Desktop Synopsis (fills vertical space alongside poster) */}
              {item.Overview && (
                <p className="hidden sm:block text-sm text-[var(--pf-text)] leading-relaxed whitespace-pre-line">
                  {item.Overview}
                </p>
              )}

              {/* Colored Brand Buttons (with folded ratings) + Server Rating */}
              <div className="flex flex-wrap items-center gap-2 pt-0.5 sm:mt-auto sm:pt-1">
                {imdbUrl && (
                  <a
                    href={imdbUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    onClick={(e) => handleExternalLinkClick(e, imdbUrl)}
                    className="inline-flex items-center gap-1.5 rounded-md bg-amber-400 hover:bg-amber-500 text-slate-950 text-xs font-bold px-3 py-1.5 transition"
                  >
                    <span>
                      IMDb{hasImdbScore ? ` ★ ${item.ExternalRating.toFixed(1)}` : ''}
                    </span>
                    <ExternalLink className="w-3.5 h-3.5" />
                  </a>
                )}
                {tmdbUrl && (
                  <a
                    href={tmdbUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    onClick={(e) => handleExternalLinkClick(e, tmdbUrl)}
                    className="inline-flex items-center gap-1.5 rounded-md bg-sky-600 hover:bg-sky-700 text-white text-xs font-semibold px-3 py-1.5 transition"
                  >
                    <span>
                      TMDB{hasTmdbScore ? ` ★ ${item.ExternalRating.toFixed(1)}` : ''}
                    </span>
                    <ExternalLink className="w-3.5 h-3.5" />
                  </a>
                )}
                {hasStandaloneScore && (
                  <span className="inline-flex items-center gap-1 rounded-md bg-[var(--pf-card-alt)] border border-[var(--pf-border)] px-2.5 py-1.5 text-xs font-semibold">
                    {ratingSource === 'imdb'
                      ? 'IMDb'
                      : ratingSource === 'openlibrary'
                      ? 'Open Library'
                      : ratingSource === 'googlebooks'
                      ? 'Google Books'
                      : 'TMDB'}{' '}
                    ★ {item.ExternalRating.toFixed(1)}
                  </span>
                )}
                {item.ratingCount > 0 ? (
                  <span className="inline-flex items-center gap-1 rounded-md bg-primary-500/15 border border-primary-500/30 text-primary-600 dark:text-primary-400 text-xs font-semibold px-2.5 py-1.5">
                    Server ★ {item.serverRating.toFixed(1)} ({item.ratingCount})
                  </span>
                ) : (
                  <span className="text-xs text-[var(--pf-muted)]">Unrated by server</span>
                )}
              </div>
            </div>
          </div>

          {/* Mobile Full-Width Synopsis */}
          {item.Overview && (
            <p className="sm:hidden text-sm text-[var(--pf-text)] leading-relaxed whitespace-pre-line">
              {item.Overview}
            </p>
          )}

          {/* TV Watchalong / Book Club Panel */}
          {guildId && (item.MediaType === 'tv' || item.MediaType === 'book') && (
            <ClubPanel
              key={item.ID}
              guildId={guildId}
              item={item}
              isAdmin={isAdmin}
              readOnly={readOnly}
              currency={currency}
            />
          )}

          {/* Embedded Trailer */}
          {(ytId || safeTrailerUrl) && (
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 pf-micro text-[var(--pf-muted)]">
                  <Play className="w-3.5 h-3.5 text-primary-500" /> Trailer
                </div>
                {safeTrailerUrl && (
                  <a
                    href={safeTrailerUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    onClick={(e) => handleExternalLinkClick(e, safeTrailerUrl)}
                    className="inline-flex items-center gap-1 text-xs font-semibold text-primary-500 hover:underline"
                  >
                    {ytId ? 'Watch on YouTube' : 'Open Trailer'} <ExternalLink className="w-3 h-3" />
                  </a>
                )}
              </div>

              {ytId && !isDiscordActivity() ? (
                <div className="relative w-full aspect-video rounded-lg overflow-hidden border border-[var(--pf-border)] bg-black">
                  <iframe
                    src={`https://www.youtube-nocookie.com/embed/${ytId}?rel=0`}
                    title={`${item.Title} Trailer`}
                    className="absolute inset-0 w-full h-full"
                    loading="lazy"
                    allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture"
                    allowFullScreen
                  />
                </div>
              ) : (
                <a
                  href={safeTrailerUrl || `https://www.youtube.com/watch?v=${ytId}`}
                  target="_blank"
                  rel="noopener noreferrer"
                  onClick={(e) => handleExternalLinkClick(e, safeTrailerUrl || `https://www.youtube.com/watch?v=${ytId}`)}
                  className="inline-flex items-center gap-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 px-3.5 py-2 text-xs font-semibold transition"
                >
                  <Play className="w-3.5 h-3.5 text-primary-500" /> {ytId ? 'Watch Trailer on YouTube' : 'Open External Trailer'} <ExternalLink className="w-3.5 h-3.5" />
                </a>
              )}
            </div>
          )}

          {/* Where to Watch (Full availability) */}
          {providerBuckets.length > 0 && (
            <div className="space-y-2">
              <div className="pf-micro text-[var(--pf-muted)]">Where to Watch</div>
              <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 space-y-2.5">
                {providerBuckets.map((bucket) => (
                  <div key={bucket.label} className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="font-semibold text-[var(--pf-muted)] w-14 shrink-0">{bucket.label}:</span>
                    <div className="flex flex-wrap gap-1.5 flex-1">
                      {bucket.items.map((p) => (
                        <span key={`${bucket.label}-${p}`} className={`px-2 py-0.5 rounded font-medium text-[11px] ${bucket.accent}`}>
                          {p}
                        </span>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Tabbed Ratings & Reviews (This Server | All Servers) */}
          {(serverReviews.length > 0 || (!readOnly && community && community.totalRatings > 0)) && (() => {
            const communityCount = !readOnly && community ? community.totalRatings : 0;
            const showTabToggle = !readOnly && communityCount > 0;
            const activeTab: 'server' | 'all' = !showTabToggle ? 'server' : reviewsTab;

            return (
              <div className="space-y-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="pf-micro text-[var(--pf-muted)]">
                    {showTabToggle
                      ? 'Ratings & Reviews'
                      : `Server Ratings & Reviews (${serverReviews.length})`}
                  </div>

                  {showTabToggle && (
                    <div
                      role="tablist"
                      aria-label="Reviews scope"
                      className="inline-flex items-center rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-xs"
                    >
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'server'}
                        onClick={() => setReviewsTab('server')}
                        className={`px-2.5 py-1 rounded font-semibold transition cursor-pointer ${
                          activeTab === 'server'
                            ? 'bg-primary-500 text-white shadow-sm'
                            : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                        }`}
                      >
                        This Server ({serverReviews.length})
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeTab === 'all'}
                        onClick={() => setReviewsTab('all')}
                        className={`px-2.5 py-1 rounded font-semibold transition cursor-pointer ${
                          activeTab === 'all'
                            ? 'bg-primary-500 text-white shadow-sm'
                            : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                        }`}
                      >
                        All Servers ({communityCount})
                      </button>
                    </div>
                  )}
                </div>

                {activeTab === 'server' ? (
                  serverReviews.length > 0 ? (
                    <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md overflow-hidden">
                      {serverReviews.map((rev, idx) => (
                        <div key={`${rev.userDiscordId || rev.username}-${idx}`} className="p-3 bg-[var(--pf-card-alt)] space-y-1">
                          <div className="flex items-center justify-between gap-2 text-xs">
                            <span className="font-semibold">{rev.username}</span>
                            <span className="font-mono font-bold text-primary-600 dark:text-primary-400">
                              ★ {rev.score.toFixed(1)} / 10
                            </span>
                          </div>
                          {rev.review && (
                            <p className="text-xs text-[var(--pf-muted)] leading-relaxed whitespace-pre-line">{rev.review}</p>
                          )}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-4 text-center text-xs text-[var(--pf-muted)]">
                      No one in this server has rated this title yet.
                    </div>
                  )
                ) : (
                  community && (
                    <div className="space-y-2.5">
                      <div className="flex items-center justify-between gap-2 text-xs">
                        <div className="flex flex-wrap items-center gap-1.5 text-[var(--pf-muted)]">
                          <Globe className="w-3.5 h-3.5 text-primary-500 shrink-0" />
                          <span className="font-semibold text-[var(--pf-text)]">
                            ★ {community.averageScore.toFixed(1)} avg
                          </span>
                          <span>•</span>
                          <span>
                            {community.totalRatings} {community.totalRatings === 1 ? 'rating' : 'ratings'}
                            {community.serverCount > 0 &&
                              ` across ${community.serverCount} ${community.serverCount === 1 ? 'server' : 'servers'}`}
                          </span>
                        </div>

                        {community.reviews.length > 1 && (
                          <div className="hidden sm:inline-flex items-center gap-1 shrink-0">
                            <button
                              type="button"
                              onClick={() => scrollCarousel(-1)}
                              aria-label="Previous community reviews"
                              className="p-1 rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
                            >
                              <ChevronLeft className="w-3.5 h-3.5" />
                            </button>
                            <button
                              type="button"
                              onClick={() => scrollCarousel(1)}
                              aria-label="Next community reviews"
                              className="p-1 rounded border border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500 text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
                            >
                              <ChevronRight className="w-3.5 h-3.5" />
                            </button>
                          </div>
                        )}
                      </div>

                      <div
                        ref={carouselRef}
                        className="flex gap-3 overflow-x-auto snap-x snap-mandatory no-scrollbar pb-1"
                      >
                        {community.reviews.map((rev, idx) => (
                          <div
                            key={`${rev.ratedMonth}-${rev.score}-${idx}`}
                            className="snap-start shrink-0 w-[240px] sm:w-[260px] rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 flex flex-col justify-between gap-2"
                          >
                            <div className="flex items-center justify-between gap-2 text-xs">
                              <span className="font-mono font-bold text-primary-600 dark:text-primary-400">
                                ★ {rev.score.toFixed(1)} / 10
                              </span>
                              <span className="text-[11px] text-[var(--pf-muted)]">
                                {rev.ratedMonth || 'Anonymous'}
                              </span>
                            </div>
                            {rev.review ? (
                              <p className="text-xs text-[var(--pf-text)] leading-relaxed whitespace-pre-line">
                                “{rev.review}”
                              </p>
                            ) : (
                              <p className="text-xs italic text-[var(--pf-muted)]">
                                Rated without a written review.
                              </p>
                            )}
                          </div>
                        ))}
                      </div>
                    </div>
                  )
                )}
              </div>
            );
          })()}
        </div>

        {/* Sticky action footer */}
        {hasFooterActions && (
          <div className="shrink-0 flex flex-wrap items-center justify-between gap-2 px-4 sm:px-5 py-3 border-t border-[var(--pf-border)] bg-[var(--pf-card-alt)]">
            <div>
              {onRate && (
                <button
                  type="button"
                  onClick={() => onRate(item)}
                  className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold px-3.5 py-1.5 transition cursor-pointer"
                >
                  <Star className="w-3.5 h-3.5" />
                  {item.userRating ? `Your Rating: ${item.userRating}/10` : 'Rate Title'}
                </button>
              )}
            </div>

            {isAdmin && (onEdit || onStatusChange) && (
              <div className="flex items-center gap-2">
                {onEdit && (
                  <button
                    type="button"
                    onClick={() => onEdit(item)}
                    className="inline-flex items-center gap-1.5 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 text-xs font-semibold px-3 py-1.5 transition cursor-pointer"
                  >
                    <Pencil className="w-3.5 h-3.5" /> Edit
                  </button>
                )}
                {onStatusChange && (
                  <select
                    aria-label="Update status"
                    value={item.Status}
                    onChange={(e) => onStatusChange(item, e.target.value)}
                    className="pf-input text-xs px-2.5 py-1.5 bg-[var(--pf-card)]"
                  >
                    <option value="unwatched">Unwatched</option>
                    <option value="watching">Watching</option>
                    <option value="watched">Watched</option>
                  </select>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
