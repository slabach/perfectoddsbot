import React, { useEffect, useState } from 'react';
import { apiFetch } from '../../api';
import { resolveImageUrl } from '../../discordActivity';
import { GuildInsights, InsightsBar, InsightsCardItem } from '../../types';

interface Props {
  guildId?: string;
  initialInsights?: GuildInsights;
}

const BarList: React.FC<{
  title: string;
  subtitle: string;
  bars: InsightsBar[];
  headerRight?: React.ReactNode;
  emptyText?: string;
}> = ({ title, subtitle, bars, headerRight, emptyText = 'No data yet' }) => {
  const total = bars.reduce((sum, b) => sum + b.count, 0);
  const max = Math.max(1, ...bars.map((b) => b.count));
  return (
    <div className="pf-card p-4 space-y-3">
      <div className="flex items-start justify-between gap-2">
        <div>
          <h3 className="font-semibold text-sm">{title}</h3>
          <div className="text-xs text-[var(--pf-muted)]">{subtitle}</div>
        </div>
        {headerRight}
      </div>
      {bars.length === 0 || total === 0 ? (
        <div className="text-xs text-[var(--pf-muted)]">{emptyText}</div>
      ) : (
        <div className="space-y-2.5">
          {bars.map((b) => (
            <div key={b.label} className="space-y-1">
              <div className="flex justify-between text-xs">
                <span className="truncate pr-2">{b.label}</span>
                <span className="font-mono text-[var(--pf-muted)]">{b.count}</span>
              </div>
              <div className="h-1.5 rounded-full bg-[var(--pf-divider)] overflow-hidden">
                <div
                  className="h-full rounded-full bg-primary-500"
                  style={{ width: `${Math.round((b.count / max) * 100)}%` }}
                />
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

const PosterRankCard: React.FC<{
  title: string;
  subtitle: string;
  items: InsightsCardItem[];
  mode: 'server-rating' | 'external-rating' | 'date';
  emptyText?: string;
}> = ({ title, subtitle, items, mode, emptyText = 'No titles yet' }) => (
  <div className="pf-card p-4 space-y-3">
    <div>
      <h3 className="font-semibold text-sm">{title}</h3>
      <div className="text-xs text-[var(--pf-muted)]">{subtitle}</div>
    </div>
    {items.length === 0 ? (
      <div className="text-xs text-[var(--pf-muted)]">{emptyText}</div>
    ) : (
      <div className="space-y-2.5">
        {items.map((it, idx) => (
          <div key={it.id} className="flex items-center gap-3">
            <span className="text-xs font-mono text-[var(--pf-muted)] w-4">{idx + 1}</span>
            {it.posterUrl ? (
              <img src={resolveImageUrl(it.posterUrl)} alt={it.title} className="w-8 h-11 object-cover rounded shrink-0" />
            ) : (
              <div className="w-8 h-11 rounded bg-tertiary-950 shrink-0" />
            )}
            <div className="min-w-0 flex-1">
              <div className="text-xs font-semibold truncate">{it.title}</div>
              <div className="text-[11px] text-[var(--pf-muted)]">
                {mode === 'server-rating' ? (
                  <span>
                    <span className="text-primary-500 dark:text-primary-400 font-semibold">
                      Server ★ {it.serverRating.toFixed(1)}
                    </span>{' '}
                    ({it.ratingCount} {it.ratingCount === 1 ? 'vote' : 'votes'})
                    {it.externalRating > 0 && (
                      <span>
                        {' '}
                        • {it.externalRatingSource || 'TMDB'} {it.externalRating.toFixed(1)}
                      </span>
                    )}
                  </span>
                ) : mode === 'external-rating' ? (
                  <span>
                    {it.externalRatingSource || 'TMDB'} ★ {it.externalRating.toFixed(1)}
                    {it.ratingCount > 0 && (
                      <span className="text-primary-500 dark:text-primary-400">
                        {' '}
                        • Server {it.serverRating.toFixed(1)}
                      </span>
                    )}
                  </span>
                ) : (
                  `added ${new Date(it.addedAt).toLocaleDateString()}`
                )}
              </div>
            </div>
          </div>
        ))}
      </div>
    )}
  </div>
);

export const InsightsTab: React.FC<Props> = ({ guildId, initialInsights }) => {
  const [insights, setInsights] = useState<GuildInsights | null>(initialInsights || null);
  const [loading, setLoading] = useState(!initialInsights);
  const [error, setError] = useState<string | null>(null);
  const [distMode, setDistMode] = useState<'server' | 'external'>(
    initialInsights && initialInsights.serverRatedTitlesCount > 0 ? 'server' : 'external'
  );

  useEffect(() => {
    if (initialInsights || !guildId) return;
    setLoading(true);
    setError(null);
    apiFetch<GuildInsights>(`/api/guilds/${guildId}/insights`)
      .then((res) => {
        setInsights(res);
        setDistMode(res.serverRatedTitlesCount > 0 ? 'server' : 'external');
      })
      .catch((e: any) => setError(e.message || 'Failed to load insights'))
      .finally(() => setLoading(false));
  }, [guildId, initialInsights]);

  if (loading) return <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading insights...</div>;
  if (error) return <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">{error}</div>;
  if (!insights) return <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">No insights available.</div>;

  const activeDistBars =
    distMode === 'server' ? insights.serverRatingDistribution || [] : insights.externalRatingDistribution || [];

  return (
    <div className="space-y-4">
      {/* Top KPI strip */}
      <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-6 gap-3">
        <div className="pf-card p-4 flex flex-col items-center justify-center text-center">
          <div className="text-2xl font-bold text-primary-500">{insights.watchedPercent}%</div>
          <div className="pf-micro text-[var(--pf-muted)] mt-0.5">Watched</div>
          <div className="text-[11px] text-[var(--pf-muted)]">
            {insights.watchedTitles} of {insights.totalTitles}
          </div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-primary-500">
          <div className="text-2xl font-bold">{insights.totalTitles}</div>
          <div className="text-xs text-[var(--pf-muted)]">
            Titles ({insights.moviesCount}M · {insights.tvCount}TV)
          </div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-pf-win">
          <div className="text-2xl font-bold">
            {insights.serverAverageRating ? insights.serverAverageRating.toFixed(1) : '—'}
          </div>
          <div className="text-xs text-[var(--pf-muted)]">
            Server Avg ({insights.serverRatedTitlesCount} rated)
          </div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-secondary-500">
          <div className="text-2xl font-bold">
            {insights.externalAverageRating ? insights.externalAverageRating.toFixed(1) : '—'}
          </div>
          <div className="text-xs text-[var(--pf-muted)]">
            IMDb Avg ({insights.externalRatedTitlesCount})
          </div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-pf-heat">
          <div className="text-2xl font-bold">{insights.contributorsCount}</div>
          <div className="text-xs text-[var(--pf-muted)]">Contributors</div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-tertiary-400">
          <div className="text-2xl font-bold">+{insights.addedThisMonth}</div>
          <div className="text-xs text-[var(--pf-muted)]">Added This Month</div>
        </div>
      </div>

      {/* Main Analytics Grid */}
      <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-4">
        <PosterRankCard
          title="Top Server Rated"
          subtitle="Ranked by member 1–10 ratings"
          items={insights.highestServerRated || []}
          mode="server-rating"
          emptyText="No member ratings yet — rate titles to rank your server's favorites."
        />
        <PosterRankCard
          title="Top IMDb Rated"
          subtitle="Ranked by external critic/audience score"
          items={insights.highestExternalRated || []}
          mode="external-rating"
        />
        <div className="space-y-4">
          <BarList title="Top Genres" subtitle={`${(insights.topGenres || []).length} top genres`} bars={insights.topGenres || []} />
          <BarList
            title="Rating Distribution"
            subtitle={
              distMode === 'server'
                ? `${insights.serverRatedTitlesCount} server-rated titles`
                : `${insights.externalRatedTitlesCount} IMDb scores`
            }
            bars={activeDistBars}
            emptyText={distMode === 'server' ? 'No server ratings yet' : 'No external scores yet'}
            headerRight={
              <div className="inline-flex rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-0.5 text-[11px]">
                <button
                  type="button"
                  onClick={() => setDistMode('server')}
                  className={`px-2 py-0.5 rounded font-semibold cursor-pointer ${
                    distMode === 'server' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                  }`}
                >
                  Server
                </button>
                <button
                  type="button"
                  onClick={() => setDistMode('external')}
                  className={`px-2 py-0.5 rounded font-semibold cursor-pointer ${
                    distMode === 'external' ? 'bg-primary-500 text-white' : 'text-[var(--pf-muted)]'
                  }`}
                >
                  IMDb
                </button>
              </div>
            }
          />
        </div>
        <div className="space-y-4">
          <BarList title="Top Contributors" subtitle={`${insights.contributorsCount} members`} bars={insights.topContributors || []} />
          <BarList title="Top Streaming Services" subtitle="Where your queue streams" bars={insights.topStreaming || []} />
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <PosterRankCard title="Recently Added" subtitle="Newest first" items={insights.recentlyAdded || []} mode="date" />
        <PosterRankCard title="Waiting Longest" subtitle="Oldest still unwatched" items={insights.waitingLongest || []} mode="date" />
        <div className="pf-card p-4 space-y-3">
          <div>
            <h3 className="font-semibold text-sm">Community Curators &amp; Critics</h3>
            <div className="text-xs text-[var(--pf-muted)]">Based on member 1–10 ratings</div>
          </div>
          {!insights.communityStats?.TotalRatings ? (
            <div className="text-xs text-[var(--pf-muted)]">
              No member ratings yet — rate watched titles to unlock curator &amp; critic stats!
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
              <div>
                <div className="pf-micro text-primary-400 mb-2">Best Curators</div>
                {(insights.communityStats.BestCurators || []).map((c) => (
                  <div key={c.DiscordID} className="flex justify-between py-1 border-b border-[var(--pf-border)]">
                    <span>{c.Username || c.DiscordID}</span>
                    <span className="font-semibold">★ {c.AvgScore.toFixed(1)}</span>
                  </div>
                ))}
              </div>
              <div>
                <div className="pf-micro text-secondary-400 mb-2">Harshest Critics</div>
                {(insights.communityStats.HarshestCritics || []).map((c) => (
                  <div key={c.DiscordID} className="flex justify-between py-1 border-b border-[var(--pf-border)]">
                    <span>{c.Username || c.DiscordID}</span>
                    <span className="font-semibold">{c.AvgScore.toFixed(1)} avg</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
