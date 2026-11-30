import React, { useEffect, useState } from 'react';
import { apiFetch } from '../../api';
import { GuildInsights, InsightsBar, InsightsCardItem } from '../../types';

interface Props {
  guildId?: string;
  initialInsights?: GuildInsights;
}

const BarList: React.FC<{ title: string; subtitle: string; bars: InsightsBar[] }> = ({ title, subtitle, bars }) => {
  const max = Math.max(1, ...bars.map((b) => b.count));
  return (
    <div className="pf-card p-4 space-y-3">
      <div>
        <h3 className="font-semibold text-sm">{title}</h3>
        <div className="text-xs text-[var(--pf-muted)]">{subtitle}</div>
      </div>
      {bars.length === 0 ? (
        <div className="text-xs text-[var(--pf-muted)]">No data yet</div>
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
  mode: 'rating' | 'date';
}> = ({ title, subtitle, items, mode }) => (
  <div className="pf-card p-4 space-y-3">
    <div>
      <h3 className="font-semibold text-sm">{title}</h3>
      <div className="text-xs text-[var(--pf-muted)]">{subtitle}</div>
    </div>
    {items.length === 0 ? (
      <div className="text-xs text-[var(--pf-muted)]">No titles yet</div>
    ) : (
      <div className="space-y-2.5">
        {items.map((it, idx) => (
          <div key={it.id} className="flex items-center gap-3">
            <span className="text-xs font-mono text-[var(--pf-muted)] w-4">{idx + 1}</span>
            {it.posterUrl ? (
              <img src={it.posterUrl} alt={it.title} className="w-8 h-11 object-cover rounded shrink-0" />
            ) : (
              <div className="w-8 h-11 rounded bg-tertiary-950 shrink-0" />
            )}
            <div className="min-w-0 flex-1">
              <div className="text-xs font-semibold truncate">{it.title}</div>
              <div className="text-[11px] text-[var(--pf-muted)]">
                {mode === 'rating'
                  ? it.serverRating > 0
                    ? `★ ${it.serverRating.toFixed(1)} Server (${it.ratingCount})`
                    : `★ ${it.externalRating.toFixed(1)} TMDB`
                  : `added ${new Date(it.addedAt).toLocaleDateString()}`}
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

  useEffect(() => {
    if (initialInsights || !guildId) return;
    setLoading(true);
    apiFetch<GuildInsights>(`/api/guilds/${guildId}/insights`)
      .then(setInsights)
      .finally(() => setLoading(false));
  }, [guildId, initialInsights]);

  if (loading) return <div className="text-center py-12 text-sm text-[var(--pf-muted)]">Loading insights...</div>;
  if (!insights) return <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">No insights available.</div>;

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
          <div className="text-xs text-[var(--pf-muted)]">Titles</div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-secondary-500">
          <div className="text-2xl font-bold">
            {insights.moviesCount} · {insights.tvCount}
          </div>
          <div className="text-xs text-[var(--pf-muted)]">Movies · TV</div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-pf-heat">
          <div className="text-2xl font-bold">{insights.contributorsCount}</div>
          <div className="text-xs text-[var(--pf-muted)]">Contributors</div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-pf-win">
          <div className="text-2xl font-bold">{insights.averageRating ? insights.averageRating.toFixed(1) : '—'}</div>
          <div className="text-xs text-[var(--pf-muted)]">Avg Rating ({insights.ratedTitlesCount})</div>
        </div>
        <div className="pf-card p-4 border-l-4 border-l-tertiary-400">
          <div className="text-2xl font-bold">+{insights.addedThisMonth}</div>
          <div className="text-xs text-[var(--pf-muted)]">Added This Month</div>
        </div>
      </div>

      {/* Main Analytics Grid */}
      <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-4">
        <PosterRankCard title="Highest Rated" subtitle="Top by server / TMDB score" items={insights.highestRated || []} mode="rating" />
        <PosterRankCard title="Recently Added" subtitle="Newest first" items={insights.recentlyAdded || []} mode="date" />
        <div className="space-y-4">
          <BarList title="Top Genres" subtitle={`${(insights.topGenres || []).length} top genres`} bars={insights.topGenres || []} />
          <BarList title="Rating Distribution" subtitle={`${insights.ratedTitlesCount} rated titles`} bars={insights.ratingDistribution || []} />
        </div>
        <div className="space-y-4">
          <BarList title="Top Contributors" subtitle={`${insights.contributorsCount} members`} bars={insights.topContributors || []} />
          <BarList title="Top Streaming Services" subtitle="Where your queue streams" bars={insights.topStreaming || []} />
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <PosterRankCard title="Waiting Longest" subtitle="Oldest still unwatched" items={insights.waitingLongest || []} mode="date" />
        <div className="pf-card p-4 space-y-3">
          <div>
            <h3 className="font-semibold text-sm">Community Curators & Critics</h3>
            <div className="text-xs text-[var(--pf-muted)]">Based on member 1–10 ratings</div>
          </div>
          {!insights.communityStats?.TotalRatings ? (
            <div className="text-xs text-[var(--pf-muted)]">No member ratings yet — rate watched titles to unlock curator & critic stats!</div>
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
