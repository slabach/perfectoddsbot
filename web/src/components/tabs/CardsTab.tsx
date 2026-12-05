import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  Clock,
  Coins,
  Eye,
  Flame,
  History,
  Loader2,
  Play,
  ShoppingBag,
  Sparkles,
  Trash2,
  Users,
  X,
} from 'lucide-react';
import { apiFetch } from '../../api';
import {
  CardDrawResponse,
  CardDrawStatus,
  CardHistoryItem,
  CardInventoryItem,
  GuildCardsConfig,
  GuildCardsPayload,
  RecentCardDrawItem,
  SpyKidsInfo,
  StoreCardItem,
  StoreCatalog,
} from '../../types';
import { useConfirm } from '../ConfirmDialog';
import { CardDrawModal } from '../CardDrawModal';
import { PlayCardModal } from '../PlayCardModal';

interface Props {
  guildId: string;
  currentUserId?: string;
  onBalanceUpdated?: () => void;
}

type CardsSubTab = 'hand' | 'store' | 'draws' | 'affecting';
type DrawsFilter = 'all' | 'rare_plus' | 'mine';

function renderInlineMarkdown(text: string): React.ReactNode {
  const parts = text.split(/(\*\*[^*]+\*\*)/g);
  return parts.map((part, idx) => {
    if (part.startsWith('**') && part.endsWith('**') && part.length > 4) {
      return (
        <strong key={idx} className="font-semibold text-[var(--pf-text)]">
          {part.slice(2, -2)}
        </strong>
      );
    }
    return <React.Fragment key={idx}>{part}</React.Fragment>;
  });
}

function formatPts(val: number): string {
  return Number.isInteger(val)
    ? val.toLocaleString()
    : val.toLocaleString(undefined, { maximumFractionDigits: 1 });
}

function formatCountdown(iso?: string | null): string {
  if (!iso) return '';
  const diffMs = new Date(iso).getTime() - Date.now();
  if (diffMs <= 0) return 'now';
  const totalSec = Math.floor(diffMs / 1000);
  const hrs = Math.floor(totalSec / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  if (hrs > 0) return `${hrs}h ${mins}m`;
  if (mins > 0) return `${mins}m ${secs}s`;
  return `${secs}s`;
}

const RARITY_ORDER = ['Mythic', 'Epic', 'Rare', 'Uncommon', 'Common'];

export const CardsTab: React.FC<Props> = ({ guildId, currentUserId = '', onBalanceUpdated }) => {
  const confirmDialog = useConfirm();

  const [inventory, setInventory] = useState<CardInventoryItem[]>([]);
  const [drawStatus, setDrawStatus] = useState<CardDrawStatus | null>(null);
  const [store, setStore] = useState<StoreCatalog | null>(null);
  const [recentDraws, setRecentDraws] = useState<RecentCardDrawItem[]>([]);
  const [history, setHistory] = useState<CardHistoryItem[]>([]);
  const [config, setConfig] = useState<GuildCardsConfig | null>(null);

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const [subTab, setSubTab] = useState<CardsSubTab>('hand');
  const [drawsFilter, setDrawsFilter] = useState<DrawsFilter>('all');

  const [drawing, setDrawing] = useState(false);
  const [buyingCardId, setBuyingCardId] = useState<number | null>(null);
  const [modalData, setModalData] = useState<CardDrawResponse | null>(null);
  const [modalSkipAnim, setModalSkipAnim] = useState(false);
  const [playCardId, setPlayCardId] = useState<number | null>(null);
  const [lastSpyIntel, setLastSpyIntel] = useState<SpyKidsInfo | null>(null);

  const [, setTick] = useState(0);

  const loadCards = useCallback(
    async (showSpinner = false) => {
      if (showSpinner) setLoading(true);
      setError(null);
      try {
        const res = await apiFetch<GuildCardsPayload>(`/api/guilds/${guildId}/cards`);
        setInventory(res.inventory || []);
        setDrawStatus(res.drawStatus || null);
        setStore(res.store || null);
        setRecentDraws(res.recentDraws || []);
        setHistory(res.history || []);
        setConfig(res.config || null);
      } catch (e: any) {
        setError(e.message || 'Failed to load cards');
      } finally {
        if (showSpinner) setLoading(false);
      }
    },
    [guildId]
  );

  useEffect(() => {
    void loadCards(true);
  }, [loadCards]);

  // Refresh countdown display every 15s when timeout or cycle reset is active
  useEffect(() => {
    if (!drawStatus?.timeoutUntil && !drawStatus?.cycleResetsAt) return;
    const id = window.setInterval(() => setTick((t) => t + 1), 15_000);
    return () => window.clearInterval(id);
  }, [drawStatus?.timeoutUntil, drawStatus?.cycleResetsAt]);

  const executeDraw = async (statusOverride?: CardDrawStatus) => {
    const activeStatus = statusOverride || drawStatus;
    if (drawing || !activeStatus) return;

    if (activeStatus.nextCost > activeStatus.baseCost) {
      const mods =
        activeStatus.costModifiers && activeStatus.costModifiers.length > 0
          ? `\n\nActive modifiers:\n• ${activeStatus.costModifiers.join('\n• ')}`
          : '';
      const ok = await confirmDialog({
        eyebrow: 'Elevated Draw Cost',
        title: `Draw Card for ${formatPts(activeStatus.nextCost)} points?`,
        message: `Your next draw costs ${formatPts(activeStatus.nextCost)} pts (base cost is ${formatPts(
          activeStatus.baseCost
        )} pts).${mods}`,
        confirmLabel: `Draw (${formatPts(activeStatus.nextCost)} pts)`,
        tone: 'secondary',
      });
      if (!ok) return;
    }

    setDrawing(true);
    setActionError(null);
    try {
      const res = await apiFetch<CardDrawResponse>(`/api/guilds/${guildId}/cards/draw`, {
        method: 'POST',
      });
      setModalSkipAnim(false);
      setModalData(res);
      if (res.spyKidsInfo) {
        setLastSpyIntel(res.spyKidsInfo);
      }
      if (res.nextDrawStatus) {
        setDrawStatus(res.nextDrawStatus);
      }
      if (!res.pending) {
        void loadCards(false);
        onBalanceUpdated?.();
      }
    } catch (e: any) {
      setActionError(e.message || 'Failed to draw card.');
    } finally {
      setDrawing(false);
    }
  };

  const handleResumePending = () => {
    const p = drawStatus?.pendingDraw;
    if (!p || !drawStatus) return;
    setModalSkipAnim(true);
    setModalData({
      card: {
        id: p.cardId,
        code: p.cardCode,
        name: p.cardName,
        description: p.cardDescription,
        rarity: p.rarity,
        rarityColor: p.rarityColor,
        rarityIcon: p.rarityIcon,
        expansion: p.expansion,
        flavorText: p.flavorText,
      },
      source: p.source,
      drawCost: 0,
      poolShare: 0,
      bagmanCut: 0,
      userPoints: drawStatus.userPoints,
      pool: config?.pool ?? 0,
      pending: p,
      nextDrawStatus: drawStatus,
    });
  };

  const handleForfeitPending = async () => {
    const p = drawStatus?.pendingDraw;
    if (!p) return;
    const ok = await confirmDialog({
      eyebrow: 'Forfeit Pending Card',
      title: `Forfeit ${p.cardName}?`,
      message:
        'You will discard this pending card selection without applying its effect (points already spent are not refunded).',
      confirmLabel: 'Forfeit Card',
      tone: 'danger',
    });
    if (!ok) return;

    setActionError(null);
    try {
      await apiFetch(`/api/guilds/${guildId}/cards/draw/resolve`, {
        method: 'POST',
        body: JSON.stringify({ token: p.token, forfeit: true }),
      });
      await loadCards(false);
      onBalanceUpdated?.();
    } catch (e: any) {
      setActionError(e.message || 'Failed to forfeit pending card.');
    }
  };

  const handleBuyStoreCard = async (item: StoreCardItem) => {
    if (buyingCardId || drawStatus?.pendingDraw) return;
    const hoochNote = store?.hoochActive
      ? '\n\nNote: Watered-Down Hooch is currently adding +25% to this purchase (and will be consumed).'
      : '';
    const ok = await confirmDialog({
      eyebrow: 'Card Store Purchase',
      title: `Buy ${item.name}?`,
      message: `Spend ${formatPts(item.effectiveCost)} points to purchase ${item.name} (${item.rarity})? Points spent are added to the pool.${hoochNote}`,
      confirmLabel: `Buy (${formatPts(item.effectiveCost)} pts)`,
      tone: 'primary',
    });
    if (!ok) return;

    setBuyingCardId(item.cardId);
    setActionError(null);
    try {
      const res = await apiFetch<CardDrawResponse>(`/api/guilds/${guildId}/cards/store/buy`, {
        method: 'POST',
        body: JSON.stringify({ cardId: item.cardId }),
      });
      setModalSkipAnim(true);
      setModalData(res);
      if (res.spyKidsInfo) {
        setLastSpyIntel(res.spyKidsInfo);
      }
      if (res.nextDrawStatus) {
        setDrawStatus(res.nextDrawStatus);
      }
      if (!res.pending) {
        void loadCards(false);
        onBalanceUpdated?.();
      }
    } catch (e: any) {
      setActionError(e.message || 'Failed to purchase card.');
    } finally {
      setBuyingCardId(null);
    }
  };

  const heldCards = useMemo(() => inventory.filter((c) => !c.isEffect), [inventory]);
  const activeEffects = useMemo(() => inventory.filter((c) => c.isEffect), [inventory]);

  const filteredRecentDraws = useMemo(() => {
    if (drawsFilter === 'mine') {
      return recentDraws.filter((d) => currentUserId && d.userDiscordId === currentUserId);
    }
    if (drawsFilter === 'rare_plus') {
      return recentDraws.filter((d) => {
        const r = d.rarity.toLowerCase();
        return r === 'rare' || r === 'epic' || r === 'mythic';
      });
    }
    return recentDraws;
  }, [recentDraws, drawsFilter, currentUserId]);

  const storeByRarity = useMemo(() => {
    const grouped: Record<string, StoreCardItem[]> = {};
    for (const item of store?.items || []) {
      const r = item.rarity || 'Common';
      if (!grouped[r]) grouped[r] = [];
      grouped[r].push(item);
    }
    return grouped;
  }, [store]);

  if (loading) {
    return <div className="text-center py-10 text-sm text-[var(--pf-muted)]">Loading cards...</div>;
  }
  if (error) {
    return (
      <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 p-4 text-sm text-red-800 dark:text-red-400">
        {error}
      </div>
    );
  }

  const nextCostLabel =
    drawStatus && drawStatus.nextCost === 0
      ? 'FREE!'
      : `${formatPts(drawStatus?.nextCost ?? config?.cardDrawCost ?? 10)} pts`;

  return (
    <div className="space-y-5">
      {/* Persistent Draw Arena Header */}
      <div className="pf-card p-4 sm:p-5 space-y-3.5">
        <div className="flex flex-col md:flex-row md:items-center justify-between gap-4">
          <div className="space-y-1.5">
            <div className="pf-micro text-primary-500 flex items-center gap-1.5">
              <Sparkles className="w-3.5 h-3.5" /> Card Arena
            </div>
            <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1">
              <span className="text-lg font-bold font-mono">
                {formatPts(drawStatus?.userPoints ?? 0)} <span className="text-xs font-normal text-[var(--pf-muted)]">your pts</span>
              </span>
              <span className="text-sm font-semibold font-mono text-[var(--pf-muted)]">
                Pool: {formatPts(config?.pool ?? 0)} pts
              </span>
              {config?.poolDrainActive && (
                <span className="text-[11px] font-semibold px-2 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300">
                  🦠 Algae Bloom Active
                </span>
              )}
            </div>

            {config && (
              <div className="flex flex-wrap gap-1.5 text-[11px]">
                {[
                  { name: 'Tarot', on: config.tarotExpansion },
                  { name: 'Collegiate', on: config.collegiateExpansion },
                  { name: 'Syndicate', on: config.syndicateExpansion },
                ].map((exp) => (
                  <span
                    key={exp.name}
                    className={`px-2 py-0.5 rounded font-semibold ${
                      exp.on
                        ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                        : 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)]'
                    }`}
                  >
                    {exp.name}: {exp.on ? 'ON' : 'OFF'}
                  </span>
                ))}
              </div>
            )}
          </div>

          <div className="flex flex-col items-stretch sm:items-end gap-2 shrink-0">
            <button
              type="button"
              disabled={drawing || !drawStatus?.canDraw}
              onClick={() => void executeDraw()}
              className="inline-flex items-center justify-center gap-2 rounded-lg bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-sm font-bold px-5 py-2.5 shadow-md transition cursor-pointer"
            >
              {drawing ? (
                <Loader2 className="w-4 h-4 animate-spin" />
              ) : (
                <Sparkles className="w-4 h-4" />
              )}
              <span>{drawing ? 'Drawing...' : `Draw Card — ${nextCostLabel}`}</span>
            </button>

            <div className="flex flex-wrap items-center justify-end gap-2 text-[11px] text-[var(--pf-muted)]">
              {drawStatus?.cycleResetsAt && (
                <span className="inline-flex items-center gap-1">
                  <Clock className="w-3 h-3" /> Cycle resets in {formatCountdown(drawStatus.cycleResetsAt)}
                </span>
              )}
              {drawStatus?.timeoutUntil && (
                <span className="inline-flex items-center gap-1 text-red-600 dark:text-red-400 font-semibold">
                  <Clock className="w-3 h-3" /> Timed out ({formatCountdown(drawStatus.timeoutUntil)})
                </span>
              )}
            </div>
          </div>
        </div>

        {/* Active Draw Cost Modifiers */}
        {drawStatus && drawStatus.costModifiers && drawStatus.costModifiers.length > 0 && (
          <div className="flex flex-wrap gap-1.5 pt-1 border-t border-[var(--pf-border)]">
            {drawStatus.costModifiers.map((mod, idx) => (
              <span
                key={idx}
                className="text-[11px] font-medium px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]"
              >
                {mod}
              </span>
            ))}
          </div>
        )}

        {/* Disabled Reason (e.g. insufficient points or timeout) */}
        {drawStatus && !drawStatus.canDraw && !drawStatus.pendingDraw && drawStatus.disabledReason && (
          <div className="text-xs text-amber-700 dark:text-amber-300 bg-amber-500/10 border border-amber-500/30 rounded-md px-3 py-2">
            {drawStatus.disabledReason}
          </div>
        )}

        {/* Pending Card Selection Banner */}
        {drawStatus?.pendingDraw && (
          <div className="rounded-lg border border-primary-500/40 bg-primary-500/10 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2">
            <div className="text-xs">
              <span className="font-bold text-primary-600 dark:text-primary-400">
                Pending Card: {drawStatus.pendingDraw.cardName}
              </span>
              <span className="text-[var(--pf-muted)] ml-1.5">
                — Finish your selection before drawing or buying another card.
              </span>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={handleForfeitPending}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--pf-border)] text-xs font-medium hover:text-red-500 transition cursor-pointer"
              >
                <Trash2 className="w-3 h-3" /> Forfeit
              </button>
              <button
                type="button"
                onClick={handleResumePending}
                className="inline-flex items-center gap-1 px-3 py-1 rounded bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer"
              >
                Resume Selection
              </button>
            </div>
          </div>
        )}

        {/* Sticky Session Spy Kids 3D Intel Banner */}
        {lastSpyIntel && (
          <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="inline-flex items-center gap-1 font-bold text-amber-700 dark:text-amber-300">
                <Eye className="w-3.5 h-3.5" /> Spy Kids 3D Intel:
              </span>
              <span>
                Next Epic: <strong>{lastSpyIntel.epicText}</strong>
              </span>
              <span>
                Next Mythic: <strong>{lastSpyIntel.mythicText}</strong>
              </span>
            </div>
            <button
              type="button"
              onClick={() => setLastSpyIntel(null)}
              aria-label="Dismiss Spy Intel"
              className="text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        )}

        {actionError && (
          <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-400 flex items-center gap-2">
            <AlertTriangle className="w-4 h-4 shrink-0" />
            <span>{actionError}</span>
          </div>
        )}
      </div>

      {/* Sub-Tabs */}
      <div className="flex flex-wrap gap-1.5">
        {[
          { key: 'hand' as CardsSubTab, label: `Your Hand (${heldCards.length})`, icon: Sparkles },
          { key: 'store' as CardsSubTab, label: `Card Store (${store?.items.length ?? 0})`, icon: ShoppingBag },
          { key: 'draws' as CardsSubTab, label: `Server Draws (${recentDraws.length})`, icon: Users },
          { key: 'affecting' as CardsSubTab, label: `Affecting You (${history.length})`, icon: History },
        ].map((t) => {
          const Icon = t.icon;
          const active = subTab === t.key;
          return (
            <button
              key={t.key}
              type="button"
              onClick={() => setSubTab(t.key)}
              className={`inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-full text-xs font-semibold transition cursor-pointer ${
                active
                  ? 'bg-primary-500 text-white'
                  : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Icon className="w-3.5 h-3.5" />
              {t.label}
            </button>
          );
        })}
      </div>

      {/* Sub-Tab: Your Hand */}
      {subTab === 'hand' && (
        <div className="space-y-5">
          {heldCards.length === 0 ? (
            <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
              <Sparkles className="w-6 h-6 mx-auto mb-2 opacity-50" />
              Your hand is empty. Click <strong>Draw Card</strong> above or browse the <strong>Card Store</strong>!
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
              {heldCards.map((c) => {
                const color = c.rarityColor || '#95A5A6';
                return (
                  <div
                    key={c.id}
                    className="relative overflow-hidden rounded-lg bg-[var(--pf-card)] p-4 pt-4.5 flex flex-col justify-between gap-3"
                    style={{
                      border: '1px solid var(--pf-border)',
                      backgroundImage: `linear-gradient(180deg, ${color}14 0%, transparent 56px)`,
                    }}
                  >
                    <div
                      className="pointer-events-none"
                      style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        right: 0,
                        height: '3px',
                        backgroundColor: color,
                      }}
                    />
                    <div>
                      <div className="flex items-start justify-between gap-2">
                        <h4 className="font-semibold text-sm leading-snug">{c.name || c.code}</h4>
                        <span
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-bold uppercase tracking-wider shrink-0"
                          style={{
                            backgroundColor: `${color}1e`,
                            color: c.rarity?.toLowerCase() === 'common' ? 'var(--pf-text)' : color,
                            border: `1px solid ${color}45`,
                          }}
                        >
                          <span>{c.rarityIcon}</span>
                          <span>{c.rarity || 'Card'}</span>
                        </span>
                      </div>
                      <p className="text-xs text-[var(--pf-muted)] leading-relaxed mt-1.5">
                        {renderInlineMarkdown(c.description || '')}
                      </p>
                      {c.expansion && (
                        <div className="text-[11px] font-medium text-primary-600 dark:text-primary-400 mt-1.5">
                          {c.expansion}
                        </div>
                      )}
                    </div>

                    <div className="flex items-center justify-between gap-2 pt-2 border-t border-[var(--pf-border)]">
                      {c.userPlayable ? (
                        <button
                          type="button"
                          onClick={() => setPlayCardId(c.cardId)}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer"
                        >
                          <Play className="w-3 h-3" /> Play Card
                        </button>
                      ) : (
                        <span className="text-[11px] font-medium text-[var(--pf-muted)]">
                          Auto-triggers passively
                        </span>
                      )}
                      {c.expiresAt && (
                        <span className="font-mono text-[11px] text-[var(--pf-muted)] shrink-0">
                          Expires {formatCountdown(c.expiresAt)}
                        </span>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          {activeEffects.length > 0 && (
            <div className="space-y-2">
              <div className="pf-micro text-[var(--pf-muted)] flex items-center gap-1.5">
                <Flame className="w-3.5 h-3.5 text-amber-500" /> Active Attached &amp; Timed Effects ({activeEffects.length})
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
                {activeEffects.map((eff) => (
                  <div
                    key={eff.id}
                    className="pf-card px-3.5 py-2.5 flex items-center justify-between gap-3 text-xs"
                    style={{ borderLeft: `4px solid ${eff.rarityColor || '#95A5A6'}` }}
                  >
                    <div className="min-w-0">
                      <div className="font-semibold truncate">{eff.name || eff.code}</div>
                      <div
                        className="text-[var(--pf-muted)] line-clamp-2"
                        title={eff.attachmentLabel}
                      >
                        {eff.attachmentLabel}
                      </div>
                    </div>
                    {eff.expiresAt && (
                      <span className="font-mono text-[11px] text-[var(--pf-muted)] shrink-0">
                        {formatCountdown(eff.expiresAt)} left
                      </span>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Sub-Tab: Card Store */}
      {subTab === 'store' && (
        <div className="space-y-4">
          {store?.concreteShoesActive && (
            <div className="rounded-lg border border-red-400/50 dark:border-pf-loss/40 bg-red-100/80 dark:bg-pf-loss/15 px-4 py-3 text-xs font-medium text-red-800 dark:text-red-400">
              🥾 Concrete Shoes keep you out of the Card Store until they wear off!
            </div>
          )}
          {store?.hoochActive && (
            <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-xs font-medium text-amber-800 dark:text-amber-300">
              🥃 Watered-Down Hooch is active: your next card draw or store purchase costs 25% more.
            </div>
          )}

          {!store || store.items.length === 0 ? (
            <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
              No cards are currently available in the Card Store.
            </div>
          ) : (
            <div className="space-y-5">
              {RARITY_ORDER.map((rarityKey) => {
                const items = storeByRarity[rarityKey];
                if (!items || items.length === 0) return null;
                return (
                  <div key={rarityKey} className="space-y-2.5">
                    <div className="pf-micro text-[var(--pf-muted)] flex items-center gap-1.5">
                      <span>{items[0].rarityIcon}</span>
                      <span>{rarityKey}</span>
                    </div>
                    <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                      {items.map((item) => {
                        const canAfford = (drawStatus?.userPoints ?? 0) >= item.effectiveCost;
                        const blocked =
                          Boolean(store.concreteShoesActive) ||
                          Boolean(drawStatus?.pendingDraw) ||
                          Boolean(drawStatus?.timeoutUntil) ||
                          !config?.cardDrawingEnabled ||
                          !canAfford;
                        const isBuyingThis = buyingCardId === item.cardId;
                        return (
                          <div
                            key={item.cardId}
                            className="relative overflow-hidden rounded-lg bg-[var(--pf-card)] p-4 pt-4.5 flex flex-col justify-between gap-3"
                            style={{
                              border: '1px solid var(--pf-border)',
                              backgroundImage: `linear-gradient(180deg, ${item.rarityColor}14 0%, transparent 56px)`,
                            }}
                          >
                            <div
                              className="pointer-events-none"
                              style={{
                                position: 'absolute',
                                top: 0,
                                left: 0,
                                right: 0,
                                height: '3px',
                                backgroundColor: item.rarityColor,
                              }}
                            />
                            <div>
                              <div className="flex items-start justify-between gap-2">
                                <h4 className="font-semibold text-sm leading-snug">{item.name}</h4>
                                <span className="shrink-0 inline-flex items-center gap-1 font-mono text-xs font-bold px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                                  <Coins className="w-3 h-3 text-primary-500" />
                                  {formatPts(item.effectiveCost)}
                                </span>
                              </div>
                              <p className="text-xs text-[var(--pf-muted)] leading-relaxed mt-1.5">
                                {renderInlineMarkdown(item.description || '')}
                              </p>
                              {item.expansion && (
                                <div className="text-[11px] font-medium text-primary-600 dark:text-primary-400 mt-1.5">
                                  {item.expansion}
                                </div>
                              )}
                            </div>

                            <div className="flex items-center justify-between pt-2 border-t border-[var(--pf-border)]">
                              <span className="text-[11px] text-[var(--pf-muted)]">
                                {item.userPlayable
                                  ? 'Adds to hand (playable)'
                                  : item.addToInventory
                                  ? 'Adds to hand'
                                  : 'Instant effect'}
                              </span>
                              <button
                                type="button"
                                disabled={blocked || buyingCardId !== null}
                                onClick={() => void handleBuyStoreCard(item)}
                                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold transition cursor-pointer"
                              >
                                {isBuyingThis ? (
                                  <Loader2 className="w-3 h-3 animate-spin" />
                                ) : (
                                  <ShoppingBag className="w-3 h-3" />
                                )}
                                {canAfford ? `Buy (${formatPts(item.effectiveCost)})` : 'Need pts'}
                              </button>
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* Sub-Tab: Recent Server Draws */}
      {subTab === 'draws' && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap gap-1.5">
              {[
                { key: 'all' as DrawsFilter, label: 'All' },
                { key: 'rare_plus' as DrawsFilter, label: 'Rare+' },
                { key: 'mine' as DrawsFilter, label: 'My Draws' },
              ].map((f) => (
                <button
                  key={f.key}
                  type="button"
                  onClick={() => setDrawsFilter(f.key)}
                  className={`px-3 py-1 rounded-full text-xs font-semibold transition cursor-pointer ${
                    drawsFilter === f.key
                      ? 'bg-primary-500 text-white'
                      : 'pf-card text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                  }`}
                >
                  {f.label}
                </button>
              ))}
            </div>
            <span className="text-xs text-[var(--pf-muted)]">
              Showing {filteredRecentDraws.length} recent draws
            </span>
          </div>

          {filteredRecentDraws.length === 0 ? (
            <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">
              No card draws match this filter yet.
            </div>
          ) : (
            <div className="pf-card divide-y divide-[var(--pf-border)]">
              {filteredRecentDraws.map((d) => (
                <div
                  key={d.id}
                  className="px-3.5 sm:px-4 py-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs"
                >
                  <div className="min-w-0 flex flex-wrap items-center gap-2">
                    <strong className="font-semibold text-[var(--pf-text)]">{d.username}</strong>
                    <span className="text-[var(--pf-muted)]">drew</span>
                    <span className="font-semibold">{d.cardName}</span>
                    <span
                      className="text-[10px] uppercase font-bold px-2 py-0.5 rounded"
                      style={{
                        backgroundColor: `${d.rarityColor || '#95A5A6'}22`,
                        color: d.rarity?.toLowerCase() === 'common' ? 'var(--pf-text)' : d.rarityColor,
                      }}
                    >
                      {d.rarityIcon} {d.rarity}
                    </span>
                    {d.expansion && (
                      <span className="text-[11px] text-primary-500 dark:text-primary-400">
                        {d.expansion}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-3 text-[11px] text-[var(--pf-muted)] font-mono shrink-0">
                    <span>{d.cost === 0 ? 'FREE' : `${formatPts(d.cost)} pts`}</span>
                    <span>{new Date(d.createdAt).toLocaleString()}</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Sub-Tab: Affecting You */}
      {subTab === 'affecting' && (
        <div>
          {history.length === 0 ? (
            <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">
              No one else&apos;s cards have affected you recently.
            </div>
          ) : (
            <div className="pf-card divide-y divide-[var(--pf-border)]">
              {history.map((h) => (
                <div
                  key={h.id}
                  className="px-3.5 sm:px-4 py-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs"
                >
                  <div className="min-w-0 flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span>
                      <strong className="font-semibold text-[var(--pf-text)]">{h.playedByUsername}</strong>{' '}
                      <span className="text-[var(--pf-muted)]">played</span>{' '}
                      <span className="font-semibold text-primary-600 dark:text-primary-400">{h.cardName}</span>
                    </span>
                    {h.pointsDelta !== 0 && (
                      <span
                        className={`font-mono font-semibold ${
                          h.pointsDelta > 0
                            ? 'text-green-700 dark:text-green-400'
                            : 'text-red-700 dark:text-red-400'
                        }`}
                      >
                        {h.pointsDelta > 0 ? `+${formatPts(h.pointsDelta)}` : formatPts(h.pointsDelta)} pts
                      </span>
                    )}
                    {h.pointsDelta !== 0 && (h.pointsBefore !== 0 || h.pointsAfter !== 0) && (
                      <span className="font-mono text-[11px] text-[var(--pf-muted)]">
                        ({formatPts(h.pointsBefore)} &rarr; {formatPts(h.pointsAfter)})
                      </span>
                    )}
                    {h.handCardsGained && h.handCardsGained.length > 0 && (
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400 font-medium">
                        Gained: {h.handCardsGained.join(', ')}
                      </span>
                    )}
                    {h.handCardsLost && h.handCardsLost.length > 0 && (
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-red-100/80 dark:bg-pf-loss/15 text-red-800 dark:text-red-400 font-medium">
                        Lost: {h.handCardsLost.join(', ')}
                      </span>
                    )}
                    {h.betsResolved && h.betsResolved.length > 0 && (
                      <span className="text-[11px] px-1.5 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400 font-medium">
                        Bets resolved
                      </span>
                    )}
                  </div>
                  <span className="text-[11px] sm:text-xs text-[var(--pf-muted)] font-mono shrink-0">
                    {new Date(h.createdAt).toLocaleString()}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Draw / Store Reveal & Interactive Selection Modal */}
      <CardDrawModal
        guildId={guildId}
        drawData={modalData}
        skipAnimation={modalSkipAnim}
        onClose={() => {
          setModalData(null);
          void loadCards(false);
          onBalanceUpdated?.();
        }}
        onResolved={() => {
          void loadCards(false);
          onBalanceUpdated?.();
        }}
        onDrawAgain={(nextStatus) => {
          void executeDraw(nextStatus);
        }}
      />

      {/* Play Held Card Modal */}
      <PlayCardModal
        guildId={guildId}
        cardId={playCardId}
        onClose={() => setPlayCardId(null)}
        onPlayed={() => {
          void loadCards(false);
          onBalanceUpdated?.();
        }}
      />
    </div>
  );
};
