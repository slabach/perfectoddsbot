import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  CheckCircle2,
  Clock,
  Coins,
  Crown,
  Gift,
  Layers,
  Loader2,
  Package,
  Pencil,
  Plus,
  RefreshCw,
  Settings2,
  Shield,
  ShoppingBag,
  Sparkles,
  Trash2,
  Undo2,
  X,
} from 'lucide-react';
import { apiFetch } from '../../api';
import { useTranslation } from '../../i18n';
import {
  AdminCardCatalogEntry,
  CardDrawResponse,
  CardMarketListingDTO,
  GuildOverview,
  MarketplacePayload,
  StoreCardItem,
  StoreItemView,
  StorePayload,
  StorePurchaseDTO,
} from '../../types';
import { formatCurrency } from '../../utils/currency';
import { CardDrawModal } from '../CardDrawModal';
import { useConfirm } from '../ConfirmDialog';
import { useToast } from '../Toast';

interface Props {
  guildId: string;
  isAdmin: boolean;
  overview: GuildOverview;
  onBalanceUpdated?: () => void;
  onOpenCards?: () => void;
  onOpenWatchlist?: () => void;
}

type StoreSubTab = 'shop' | 'marketplace' | 'my-items' | 'manage' | 'fulfillment';
type ShopFilter = 'all' | 'utilities' | 'roles' | 'vouchers' | 'cards';

function formatStatusBadge(status: string): { label: string; cls: string } {
  switch (status) {
    case 'auto_fulfilled':
      return {
        label: 'Active / Delivered',
        cls: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300 border-emerald-300 dark:border-emerald-500/30',
      };
    case 'fulfilled':
      return {
        label: 'Fulfilled',
        cls: 'bg-green-100 text-green-800 dark:bg-green-500/15 dark:text-green-300 border-green-300 dark:border-green-500/30',
      };
    case 'pending':
      return {
        label: 'Pending Fulfillment',
        cls: 'bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300 border-amber-300 dark:border-amber-500/30',
      };
    case 'refunded':
      return {
        label: 'Refunded',
        cls: 'bg-slate-200 text-slate-800 dark:bg-slate-500/20 dark:text-slate-300 border-slate-300 dark:border-slate-500/30',
      };
    default:
      return {
        label: status,
        cls: 'bg-[var(--pf-card-alt)] text-[var(--pf-muted)] border-[var(--pf-border)]',
      };
  }
}

export const StoreTab: React.FC<Props> = ({
  guildId,
  isAdmin,
  overview,
  onBalanceUpdated,
  onOpenCards,
  onOpenWatchlist,
}) => {
  const { t } = useTranslation();
  const toast = useToast();
  const confirmDialog = useConfirm();

  const [subTab, setSubTab] = useState<StoreSubTab>('shop');
  const [filter, setFilter] = useState<ShopFilter>('all');
  const [data, setData] = useState<StorePayload | null>(null);
  const [myPurchases, setMyPurchases] = useState<StorePurchaseDTO[]>([]);
  const [adminPurchases, setAdminPurchases] = useState<StorePurchaseDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [buyingKey, setBuyingKey] = useState<string | null>(null);
  const [pendingDrawData, setPendingDrawData] = useState<CardDrawResponse | null>(null);

  // Admin: Utility edits keyed by refKey
  const [utilDrafts, setUtilDrafts] = useState<
    Record<string, { price: string; enabled: boolean; sendPointsToPool: boolean }>
  >({});
  const [savingUtil, setSavingUtil] = useState<string | null>(null);

  // Admin: Custom item create / edit modal state
  const [showItemForm, setShowItemForm] = useState(false);
  const [editingItemId, setEditingItemId] = useState<number | null>(null);
  const [itemType, setItemType] = useState<'custom_voucher' | 'discord_role'>('custom_voucher');
  const [itemName, setItemName] = useState('');
  const [itemEmoji, setItemEmoji] = useState('');
  const [itemPrice, setItemPrice] = useState('250');
  const [itemDesc, setItemDesc] = useState('');
  const [itemStock, setItemStock] = useState('');
  const [itemMaxPerUser, setItemMaxPerUser] = useState('0');
  const [itemCooldown, setItemCooldown] = useState('0');
  const [itemRoleId, setItemRoleId] = useState('');
  const [itemRoleHours, setItemRoleHours] = useState('0');
  const [itemSendToPool, setItemSendToPool] = useState(false);
  const [itemEnabled, setItemEnabled] = useState(true);
  const [savingItem, setSavingItem] = useState(false);

  // Admin: Card store multiplier & overrides
  const [cardMultiplierDraft, setCardMultiplierDraft] = useState('1');
  const [savingMultiplier, setSavingMultiplier] = useState(false);
  const [cardDrafts, setCardDrafts] = useState<Record<number, { enabled: boolean; price: string }>>({});
  const [savingCardId, setSavingCardId] = useState<number | null>(null);
  const [cardSearch, setCardSearch] = useState('');

  // Admin: Fulfillment filter + trial activation
  const [showAllServerPurchases, setShowAllServerPurchases] = useState(false);
  const [fulfillingId, setFulfillingId] = useState<number | null>(null);
  const [startingTrial, setStartingTrial] = useState(false);

  // Player-to-player Card Marketplace state
  const [market, setMarket] = useState<MarketplacePayload | null>(null);
  const [marketBusyId, setMarketBusyId] = useState<string | null>(null);
  const [showListCardForm, setShowListCardForm] = useState(false);
  const [listInventoryId, setListInventoryId] = useState<number>(0);
  const [listPrice, setListPrice] = useState('100');
  const [creatingListing, setCreatingListing] = useState(false);

  const currency = useMemo(
    () => ({
      currencyName: data?.currencyName ?? overview.guild.currencyName,
      currencyEmoji: data?.currencyEmoji ?? overview.guild.currencyEmoji,
      premiumEnabled: data?.premiumEnabled ?? overview.guild.premiumEnabled,
    }),
    [data, overview.guild]
  );

  const loadStore = useCallback(async () => {
    try {
      const [storeRes, mineRes] = await Promise.all([
        apiFetch<StorePayload>(`/api/guilds/${guildId}/store`),
        apiFetch<{ purchases: StorePurchaseDTO[] }>(`/api/guilds/${guildId}/store/purchases?scope=mine`),
      ]);
      setData(storeRes);
      setMyPurchases(mineRes.purchases || []);
      setCardMultiplierDraft(String(storeRes.cardStorePriceMultiplier ?? 1));

      const nextUtils: Record<string, { price: string; enabled: boolean; sendPointsToPool: boolean }> = {};
      for (const u of storeRes.catalog.adminItems.filter((it) => it.itemType === 'utility')) {
        if (u.refKey) {
          nextUtils[u.refKey] = {
            price: String(u.price),
            enabled: u.enabled,
            sendPointsToPool: u.sendPointsToPool,
          };
        }
      }
      setUtilDrafts(nextUtils);

      const nextCards: Record<number, { enabled: boolean; price: string }> = {};
      for (const c of storeRes.catalog.allCards || []) {
        nextCards[c.cardId] = {
          enabled: c.enabled,
          price: c.overrideCost > 0 ? String(c.overrideCost) : '',
        };
      }
      setCardDrafts(nextCards);

      if (storeRes.isAdmin) {
        const statusParam = showAllServerPurchases ? '' : '?status=pending';
        const adminRes = await apiFetch<{ purchases: StorePurchaseDTO[] }>(
          `/api/guilds/${guildId}/store/purchases${statusParam}`
        );
        setAdminPurchases(adminRes.purchases || []);
      }

      if (storeRes.cardDrawingEnabled) {
        apiFetch<MarketplacePayload>(`/api/guilds/${guildId}/marketplace`)
          .then((mktRes) => {
            setMarket(mktRes);
            if ((mktRes.myTradableCards || []).length > 0) {
              setListInventoryId((prev) =>
                prev && mktRes.myTradableCards.some((c) => c.inventoryId === prev)
                  ? prev
                  : mktRes.myTradableCards[0].inventoryId
              );
            } else {
              setListInventoryId(0);
            }
          })
          .catch(() => setMarket(null));
      } else {
        setMarket(null);
      }
    } catch (e: any) {
      toast.error(e.message || 'Failed to load Server Store');
    } finally {
      setLoading(false);
    }
  }, [guildId, showAllServerPurchases, toast]);

  useEffect(() => {
    setLoading(true);
    void loadStore();
  }, [loadStore]);

  useEffect(() => {
    if (!isAdmin && (subTab === 'manage' || subTab === 'fulfillment')) {
      setSubTab('shop');
    } else if (subTab === 'marketplace' && data && !data.cardDrawingEnabled) {
      setSubTab('shop');
    }
  }, [isAdmin, subTab, data]);

  const handleStartTrial = async () => {
    setStartingTrial(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/premium/start-trial`, { method: 'POST' });
      toast.success('14-day PerfectOdds Pro trial activated!');
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || 'Could not start trial.');
    } finally {
      setStartingTrial(false);
    }
  };

  const handleBuyStoreItem = async (item: StoreItemView) => {
    const key = item.itemType === 'utility' ? `util:${item.refKey}` : `item:${item.id}`;
    setBuyingKey(key);
    try {
      const body =
        item.itemType === 'utility' ? { utilityRefKey: item.refKey } : { itemId: item.id };
      const res = await apiFetch<{ message: string; roleFallback?: string }>(`/api/guilds/${guildId}/store/buy`, {
        method: 'POST',
        body: JSON.stringify(body),
      });
      toast.success(res.message || `Purchased ${item.name}!`);
      if (res.roleFallback) {
        toast.info(res.roleFallback);
      }
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || 'Purchase failed.');
    } finally {
      setBuyingKey(null);
    }
  };

  const handleBuyCard = async (card: StoreCardItem) => {
    const hoochNote = data?.hoochActive
      ? '\n\nNote: Watered-Down Hooch is adding +25% to this purchase (and will be consumed).'
      : '';
    const ok = await confirmDialog({
      eyebrow: 'Card Store Purchase',
      title: `Buy ${card.name}?`,
      message: `Spend ${formatCurrency(card.effectiveCost, currency)} to purchase ${card.name} (${card.rarity})?${hoochNote}`,
      confirmLabel: `Buy (${formatCurrency(card.effectiveCost, currency)})`,
      tone: 'primary',
    });
    if (!ok) return;

    setBuyingKey(`card:${card.cardId}`);
    try {
      const res = await apiFetch<CardDrawResponse>(`/api/guilds/${guildId}/cards/store/buy`, {
        method: 'POST',
        body: JSON.stringify({ cardId: card.cardId }),
      });
      setPendingDrawData(res);
      if (!res.pending) {
        await loadStore();
        onBalanceUpdated?.();
      }
    } catch (e: any) {
      toast.error(e.message || 'Failed to purchase card.');
    } finally {
      setBuyingKey(null);
    }
  };

  const openCreateForm = (type: 'custom_voucher' | 'discord_role') => {
    setEditingItemId(null);
    setItemType(type);
    setItemName('');
    setItemEmoji('');
    setItemPrice('250');
    setItemDesc('');
    setItemStock('');
    setItemMaxPerUser('0');
    setItemCooldown('0');
    setItemRoleId(data?.roles?.[0]?.id || '');
    setItemRoleHours('0');
    setItemSendToPool(false);
    setItemEnabled(true);
    setShowItemForm(true);
  };

  const openEditForm = (item: StoreItemView) => {
    setEditingItemId(item.id);
    setItemType(item.itemType === 'discord_role' ? 'discord_role' : 'custom_voucher');
    setItemName(item.name);
    setItemEmoji(item.emoji || '');
    setItemPrice(String(item.price));
    setItemDesc(item.description || '');
    setItemStock(item.stockRemaining !== null && item.stockRemaining !== undefined ? String(item.stockRemaining) : '');
    setItemMaxPerUser(String(item.maxPerUser || 0));
    setItemCooldown(String(item.cooldownHours || 0));
    setItemRoleId(item.roleId || '');
    setItemRoleHours(String(item.roleDurationHours || 0));
    setItemSendToPool(item.sendPointsToPool);
    setItemEnabled(item.enabled);
    setShowItemForm(true);
  };

  const handleSaveStoreItem = async (e: React.FormEvent) => {
    e.preventDefault();
    const priceNum = parseFloat(itemPrice);
    if (!itemName.trim() || !Number.isFinite(priceNum) || priceNum <= 0) {
      toast.error('Please enter a valid name and price > 0.');
      return;
    }
    const stockTrim = itemStock.trim();
    const stockNum = stockTrim === '' ? null : Math.max(0, parseInt(stockTrim, 10) || 0);

    setSavingItem(true);
    try {
      const payload = {
        itemType,
        name: itemName.trim(),
        description: itemDesc.trim(),
        emoji: itemEmoji.trim(),
        price: priceNum,
        enabled: itemEnabled,
        stockRemaining: stockNum,
        maxPerUser: Math.max(0, parseInt(itemMaxPerUser, 10) || 0),
        cooldownHours: Math.max(0, parseInt(itemCooldown, 10) || 0),
        roleId: itemType === 'discord_role' ? itemRoleId : '',
        roleDurationHours: itemType === 'discord_role' ? Math.max(0, parseInt(itemRoleHours, 10) || 0) : 0,
        sendPointsToPool: itemSendToPool,
      };
      if (editingItemId) {
        await apiFetch(`/api/guilds/${guildId}/store/items/${editingItemId}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        toast.success('Store item updated.');
      } else {
        await apiFetch(`/api/guilds/${guildId}/store/items`, {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        toast.success('Store item created!');
      }
      setShowItemForm(false);
      await loadStore();
    } catch (e: any) {
      toast.error(e.message || 'Failed to save store item.');
    } finally {
      setSavingItem(false);
    }
  };

  const handleDeleteStoreItem = async (item: StoreItemView) => {
    const ok = await confirmDialog({
      eyebrow: 'Remove Store Item',
      title: `Delete ${item.name}?`,
      message: 'This removes the item from the Store catalog. Past purchase history is preserved.',
      confirmLabel: 'Delete Item',
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/guilds/${guildId}/store/items/${item.id}`, { method: 'DELETE' });
      toast.success('Store item removed.');
      await loadStore();
    } catch (e: any) {
      toast.error(e.message || 'Failed to delete item.');
    }
  };

  const handleSaveUtility = async (u: StoreItemView) => {
    if (!u.refKey) return;
    const draft = utilDrafts[u.refKey];
    if (!draft) return;
    const price = parseFloat(draft.price);
    if (!Number.isFinite(price) || price <= 0) {
      toast.error('Price must be greater than 0.');
      return;
    }
    setSavingUtil(u.refKey);
    try {
      await apiFetch(`/api/guilds/${guildId}/store/utilities/${u.refKey}`, {
        method: 'PUT',
        body: JSON.stringify({
          price,
          enabled: draft.enabled,
          sendPointsToPool: draft.sendPointsToPool,
          maxPerUser: u.maxPerUser,
          cooldownHours: u.cooldownHours,
        }),
      });
      toast.success(`Saved ${u.name} settings.`);
      await loadStore();
    } catch (e: any) {
      toast.error(e.message || 'Failed to update utility.');
    } finally {
      setSavingUtil(null);
    }
  };

  const handleSaveCardMultiplier = async () => {
    const val = parseFloat(cardMultiplierDraft);
    if (!Number.isFinite(val) || val < 0.25 || val > 5) {
      toast.error('Card Store Multiplier must be between 0.25 and 5.0.');
      return;
    }
    setSavingMultiplier(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/settings`, {
        method: 'PATCH',
        body: JSON.stringify({ cardStorePriceMultiplier: val }),
      });
      toast.success(`Card Store multiplier updated to ${val}x.`);
      await loadStore();
    } catch (e: any) {
      toast.error(e.message || 'Failed to update multiplier.');
    } finally {
      setSavingMultiplier(false);
    }
  };

  const handleSaveCardOverride = async (card: AdminCardCatalogEntry) => {
    const draft = cardDrafts[card.cardId];
    if (!draft) return;
    const parsedPrice = draft.price.trim() === '' ? 0 : parseFloat(draft.price);
    if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
      toast.error('Override price must be 0 or greater (0 uses default price).');
      return;
    }
    setSavingCardId(card.cardId);
    try {
      await apiFetch(`/api/guilds/${guildId}/store/cards/${card.cardId}`, {
        method: 'PUT',
        body: JSON.stringify({ enabled: draft.enabled, price: parsedPrice }),
      });
      toast.success(`Saved override for ${card.name}.`);
      await loadStore();
    } catch (e: any) {
      toast.error(e.message || 'Failed to update card override.');
    } finally {
      setSavingCardId(null);
    }
  };

  const handleFulfillOrRefund = async (purchaseId: number, action: 'fulfill' | 'refund') => {
    if (action === 'refund') {
      const ok = await confirmDialog({
        eyebrow: 'Refund Voucher',
        title: 'Refund this voucher?',
        message: 'Points will be returned to the member immediately and the voucher marked Refunded.',
        confirmLabel: 'Refund Points',
        tone: 'danger',
      });
      if (!ok) return;
    }
    setFulfillingId(purchaseId);
    try {
      await apiFetch(`/api/guilds/${guildId}/store/purchases/${purchaseId}/${action}`, {
        method: 'POST',
      });
      toast.success(action === 'fulfill' ? 'Voucher marked fulfilled!' : 'Voucher refunded.');
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || `Failed to ${action} purchase.`);
    } finally {
      setFulfillingId(null);
    }
  };

  const handleCreateMarketListing = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!listInventoryId || creatingListing) return;
    const price = parseFloat(listPrice);
    if (!Number.isFinite(price) || price < 1 || price > 1000000) {
      toast.error('Price must be between 1 and 1,000,000.');
      return;
    }
    setCreatingListing(true);
    try {
      await apiFetch(`/api/guilds/${guildId}/marketplace/listings`, {
        method: 'POST',
        body: JSON.stringify({ inventoryId: listInventoryId, price }),
      });
      toast.success('Card listed on the Marketplace!');
      setShowListCardForm(false);
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || 'Failed to list card.');
    } finally {
      setCreatingListing(false);
    }
  };

  const handleBuyMarketListing = async (listing: CardMarketListingDTO) => {
    const key = `buy:${listing.id}`;
    if (marketBusyId) return;
    setMarketBusyId(key);
    try {
      await apiFetch(`/api/guilds/${guildId}/marketplace/listings/${listing.id}/buy`, {
        method: 'POST',
      });
      toast.success(`Purchased ${listing.cardName} for ${formatCurrency(listing.price, currency)}!`);
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || 'Failed to buy listing.');
    } finally {
      setMarketBusyId(null);
    }
  };

  const handleCancelMarketListing = async (listing: CardMarketListingDTO) => {
    const key = `cancel:${listing.id}`;
    if (marketBusyId) return;
    setMarketBusyId(key);
    try {
      await apiFetch(`/api/guilds/${guildId}/marketplace/listings/${listing.id}`, {
        method: 'DELETE',
      });
      toast.success(`Cancelled listing for ${listing.cardName} (card returned to inventory).`);
      await loadStore();
      onBalanceUpdated?.();
    } catch (e: any) {
      toast.error(e.message || 'Failed to cancel listing.');
    } finally {
      setMarketBusyId(null);
    }
  };

  if (loading && !data) {
    return (
      <div className="pf-card p-10 flex items-center justify-center gap-2 text-sm text-[var(--pf-muted)]">
        <Loader2 className="w-4 h-4 animate-spin text-primary-500" />
        Loading Server Store...
      </div>
    );
  }

  const catalog = data?.catalog;
  const utilities = catalog?.utilities || [];
  const roles = catalog?.roles || [];
  const vouchers = catalog?.vouchers || [];
  const cardItems = data?.cardDrawingEnabled ? catalog?.cardStore?.items || [] : [];
  const userPoints = catalog?.userPoints ?? overview.me?.points ?? 0;
  const pendingCount = adminPurchases.filter((p) => p.Status === 'pending').length;

  const filteredAdminCards = (catalog?.allCards || []).filter((c) => {
    const q = cardSearch.trim().toLowerCase();
    if (!q) return true;
    return c.name.toLowerCase().includes(q) || c.rarity.toLowerCase().includes(q);
  });

  const renderStoreItemCard = (item: StoreItemView) => {
    const key = item.itemType === 'utility' ? `util:${item.refKey}` : `item:${item.id}`;
    const isBuying = buyingKey === key;
    const outOfStock = item.stockRemaining !== null && item.stockRemaining !== undefined && item.stockRemaining <= 0;
    const maxReached = item.maxPerUser > 0 && (item.ownedQuantity ?? 0) >= item.maxPerUser;
    const unavailable = item.enabled === false;
    const canAfford = userPoints >= item.price;

    const categoryBadge =
      item.itemType === 'discord_role'
        ? {
            label: item.roleDurationHours > 0 ? `Role • ${item.roleDurationHours}h` : 'Role • Permanent',
            cls: 'bg-purple-100 text-purple-800 dark:bg-purple-500/15 dark:text-purple-300 border-purple-300 dark:border-purple-500/30',
          }
        : item.itemType === 'custom_voucher'
        ? {
            label: 'Custom Voucher',
            cls: 'bg-blue-100 text-blue-800 dark:bg-blue-500/15 dark:text-blue-300 border-blue-300 dark:border-blue-500/30',
          }
        : {
            label: item.consumable ? 'Consumable Utility' : 'Server Utility',
            cls: 'bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300 border-amber-300 dark:border-amber-500/30',
          };

    return (
      <div
        key={key}
        className="rounded-lg bg-[var(--pf-card)] border border-[var(--pf-border)] p-4 flex flex-col justify-between gap-3"
      >
        <div className="space-y-2">
          <div className="flex items-start justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              {item.emoji?.trim() && <span className="text-xl shrink-0">{item.emoji}</span>}
              <div className="min-w-0">
                <h4 className="font-semibold text-sm leading-snug truncate">{item.name}</h4>
                <span className={`inline-block mt-1 text-[10px] font-semibold px-2 py-0.5 rounded-full border ${categoryBadge.cls}`}>
                  {categoryBadge.label}
                </span>
              </div>
            </div>
            <span className="shrink-0 inline-flex items-center gap-1 font-mono text-xs font-bold px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
              <Coins className="w-3 h-3 text-primary-500" />
              {formatCurrency(item.price, currency)}
            </span>
          </div>

          {item.description && (
            <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{item.description}</p>
          )}

          <div className="flex flex-wrap gap-1.5 text-[11px] text-[var(--pf-muted)]">
            {(item.ownedQuantity ?? 0) > 0 && (
              <span className="px-2 py-0.5 rounded bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300 font-semibold">
                {t('store.ownedBadge', { count: item.ownedQuantity ?? 0 })}
              </span>
            )}
            {item.roleName && (
              <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-medium">
                @{item.roleName}
              </span>
            )}
            {item.stockRemaining !== null && item.stockRemaining !== undefined && (
              <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                {t('store.stockBadge', { count: item.stockRemaining })}
              </span>
            )}
            {item.maxPerUser > 0 && (
              <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                Max {item.maxPerUser}/user
              </span>
            )}
            {item.cooldownHours > 0 && (
              <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                Cooldown: {item.cooldownHours}h
              </span>
            )}
          </div>
        </div>

        <div className="flex items-center justify-between pt-2 border-t border-[var(--pf-border)]">
          <span className="text-[11px] text-[var(--pf-muted)]">
            {item.sendPointsToPool ? t('store.goesToPool') : ''}
          </span>
          <button
            type="button"
            disabled={!canAfford || outOfStock || maxReached || unavailable || buyingKey !== null}
            onClick={() => void handleBuyStoreItem(item)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold transition cursor-pointer"
          >
            {isBuying ? <Loader2 className="w-3 h-3 animate-spin" /> : <ShoppingBag className="w-3 h-3" />}
            {outOfStock
              ? t('store.soldOut')
              : maxReached
              ? 'Max owned'
              : unavailable
              ? 'Unavailable'
              : canAfford
              ? t('store.buyPrice', { price: formatCurrency(item.price, currency) })
              : t('store.needPts')}
          </button>
        </div>
      </div>
    );
  };

  return (
    <div className="space-y-4">
      {/* Header Banner */}
      <div className="pf-card p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <ShoppingBag className="w-5 h-5 text-primary-500" />
            <h2 className="pf-display text-lg font-bold">{t('store.title')}</h2>
          </div>
          <p className="text-xs text-[var(--pf-muted)] mt-0.5">
            {t('store.subtitle')}
          </p>
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          <span className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-xs font-mono font-bold">
            <Coins className="w-3.5 h-3.5 text-primary-500" />
            Balance: {formatCurrency(userPoints, currency)}
          </span>
          <button
            type="button"
            onClick={() => void loadStore()}
            className="p-2 rounded-md border border-[var(--pf-border)] hover:border-primary-500 text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
            title="Refresh Store"
          >
            <RefreshCw className="w-4 h-4" />
          </button>
        </div>
      </div>

      {/* Sub-Tabs */}
      <div className="flex flex-col sm:flex-row sm:flex-wrap items-stretch sm:items-center gap-2">
        <div
          className={`grid ${
            data?.cardDrawingEnabled ? 'grid-cols-3' : 'grid-cols-2'
          } sm:inline-flex rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card)] p-1 gap-1`}
        >
          <button
            type="button"
            onClick={() => setSubTab('shop')}
            className={`inline-flex items-center justify-center gap-1 sm:gap-1.5 px-1.5 sm:px-3.5 py-1.5 rounded-lg text-[11px] sm:text-xs font-semibold transition cursor-pointer whitespace-nowrap min-w-0 ${
              subTab === 'shop'
                ? 'bg-primary-500 text-white shadow-xs'
                : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
            }`}
          >
            <ShoppingBag className="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0" />
            <span className="truncate">{t('store.tabShop')}</span>
          </button>
          {data?.cardDrawingEnabled && (
            <button
              type="button"
              onClick={() => setSubTab('marketplace')}
              className={`inline-flex items-center justify-center gap-1 sm:gap-1.5 px-1.5 sm:px-3.5 py-1.5 rounded-lg text-[11px] sm:text-xs font-semibold transition cursor-pointer whitespace-nowrap min-w-0 ${
                subTab === 'marketplace'
                  ? 'bg-primary-500 text-white shadow-xs'
                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Layers className="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0" />
              <span>
                Market<span className="hidden sm:inline">place</span>
              </span>
              {(market?.listings.length ?? 0) > 0 && (
                <span
                  className={`px-1.5 py-0.5 rounded-full text-[10px] font-bold font-mono leading-none shrink-0 ${
                    subTab === 'marketplace' ? 'bg-white text-primary-600' : 'bg-primary-500/15 text-primary-600 dark:text-primary-400'
                  }`}
                >
                  {market!.listings.length}
                </span>
              )}
            </button>
          )}
          <button
            type="button"
            onClick={() => setSubTab('my-items')}
            className={`inline-flex items-center justify-center gap-1 sm:gap-1.5 px-1.5 sm:px-3.5 py-1.5 rounded-lg text-[11px] sm:text-xs font-semibold transition cursor-pointer whitespace-nowrap min-w-0 ${
              subTab === 'my-items'
                ? 'bg-primary-500 text-white shadow-xs'
                : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
            }`}
          >
            <Package className="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0" />
            <span className="truncate">{t('store.tabMyItems', { count: catalog?.myItems?.length || 0 })}</span>
          </button>
        </div>

        {isAdmin && (
          <div className="grid grid-cols-2 sm:inline-flex rounded-xl border border-[var(--pf-border)] bg-[var(--pf-card)] p-1 gap-1">
            <button
              type="button"
              onClick={() => setSubTab('manage')}
              className={`inline-flex items-center justify-center gap-1.5 px-2.5 sm:px-3.5 py-1.5 rounded-lg text-[11px] sm:text-xs font-semibold transition cursor-pointer whitespace-nowrap min-w-0 ${
                subTab === 'manage'
                  ? 'bg-primary-500 text-white shadow-xs'
                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <Settings2 className="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0" />
              <span className="truncate">{t('store.tabManage')}</span>
            </button>
            <button
              type="button"
              onClick={() => setSubTab('fulfillment')}
              className={`inline-flex items-center justify-center gap-1.5 px-2.5 sm:px-3.5 py-1.5 rounded-lg text-[11px] sm:text-xs font-semibold transition cursor-pointer whitespace-nowrap min-w-0 ${
                subTab === 'fulfillment'
                  ? 'bg-primary-500 text-white shadow-xs'
                  : 'text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
              }`}
            >
              <CheckCircle2 className="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0" />
              <span className="truncate">{t('store.tabFulfillment')}</span>
              {pendingCount > 0 && (
                <span
                  className={`px-1.5 py-0.5 rounded-full text-[10px] font-bold font-mono leading-none shrink-0 ${
                    subTab === 'fulfillment'
                      ? 'bg-white text-primary-600'
                      : 'bg-red-500 text-white'
                  }`}
                >
                  {pendingCount}
                </span>
              )}
            </button>
          </div>
        )}
      </div>

      {/* SUB-TAB: MARKETPLACE */}
      {subTab === 'marketplace' && (
        <div className="space-y-4">
          {data?.concreteShoesActive && (
            <div className="rounded-lg border border-red-400/50 dark:border-pf-loss/40 bg-red-100/80 dark:bg-pf-loss/15 px-4 py-3 text-xs font-medium text-red-800 dark:text-red-300">
              🥾 Concrete Shoes keep you from buying cards in the Marketplace until they wear off!
            </div>
          )}
          <div className="pf-card p-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="flex items-center gap-2 text-sm font-semibold">
                <Layers className="w-4 h-4 text-primary-500" />
                <span>Player-to-Player Card Marketplace</span>
              </div>
              <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                Buy and sell clean, unplayed positive cards from member hands. Sales carry a{' '}
                <strong>{Math.round((market?.feeRate ?? 0.05) * 100)}% fee</strong> into the Server Card Pool
                {market ? ` (${formatCurrency(market.pool, currency)})` : ''}.
              </p>
            </div>
            <button
              type="button"
              disabled={(market?.myTradableCards.length ?? 0) === 0}
              onClick={() => setShowListCardForm((prev) => !prev)}
              className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" />
              {showListCardForm ? 'Close Listing Form' : `List a Card (${market?.myTradableCards.length ?? 0})`}
            </button>
          </div>

          {showListCardForm && (market?.myTradableCards.length ?? 0) > 0 && (
            <form onSubmit={handleCreateMarketListing} className="pf-card p-4 space-y-3 border-l-4 border-l-primary-500">
              <div className="text-xs font-bold uppercase tracking-wider text-primary-500">
                List Card From Your Hand (Escrowed for 7 Days)
              </div>
              <div className="grid grid-cols-1 md:grid-cols-3 gap-3 items-end">
                <div className="md:col-span-2">
                  <label className="text-xs font-medium block mb-1">Tradable Card</label>
                  <select
                    value={listInventoryId}
                    onChange={(e) => setListInventoryId(parseInt(e.target.value, 10) || 0)}
                    className="pf-input w-full px-3 py-1.5 text-sm"
                  >
                    {market!.myTradableCards.map((c) => (
                      <option key={c.inventoryId} value={c.inventoryId}>
                        {c.rarityIcon} {c.name} ({c.rarity}) — {c.description}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="text-xs font-medium block mb-1">Asking Price</label>
                  <input
                    type="number"
                    min="1"
                    max="1000000"
                    step="1"
                    value={listPrice}
                    onChange={(e) => setListPrice(e.target.value)}
                    className="pf-input w-full px-3 py-1.5 text-sm"
                  />
                </div>
              </div>
              {(() => {
                const parsed = Math.max(0, parseFloat(listPrice) || 0);
                const fee = Math.round(parsed * (market?.feeRate ?? 0.05) * 10) / 10;
                const net = Math.round((parsed - fee) * 10) / 10;
                return (
                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="text-[var(--pf-muted)]">
                      Seller receives <strong>{formatCurrency(net, currency)}</strong> •{' '}
                      <strong>{formatCurrency(fee, currency)}</strong> goes to the Card Pool.
                    </span>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setShowListCardForm(false)}
                        className="px-3 py-1.5 rounded border border-[var(--pf-border)] text-xs font-semibold cursor-pointer"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={creatingListing}
                        className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold cursor-pointer"
                      >
                        {creatingListing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                        Post Listing
                      </button>
                    </div>
                  </div>
                );
              })()}
            </form>
          )}

          {!market || market.listings.length === 0 ? (
            <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
              No active marketplace listings right now.
              {(market?.myTradableCards.length ?? 0) > 0
                ? ' Click "List a Card" above to put one up for sale!'
                : ' Draw clean positive cards to unlock player-to-player trading.'}
            </div>
          ) : (
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
              {market.listings.map((l) => {
                const canAfford = userPoints >= l.price;
                const isBuying = marketBusyId === `buy:${l.id}`;
                const isCancelling = marketBusyId === `cancel:${l.id}`;
                return (
                  <div
                    key={l.id}
                    className="pf-card p-4 flex flex-col justify-between gap-3"
                    style={{
                      backgroundImage: `linear-gradient(180deg, ${l.rarityColor || '#95A5A6'}14 0%, transparent 56px)`,
                    }}
                  >
                    <div className="space-y-1.5">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <span
                            className="text-[10px] font-bold uppercase tracking-wider inline-flex items-center gap-1"
                            style={{ color: l.rarityColor || '#95A5A6' }}
                          >
                            {l.rarityIcon} {l.rarity}
                          </span>
                          <h4 className="text-sm font-bold leading-snug truncate">{l.cardName}</h4>
                        </div>
                        <span className="shrink-0 inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-xs font-mono font-bold bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                          <Coins className="w-3 h-3 text-primary-500" />
                          {formatCurrency(l.price, currency)}
                        </span>
                      </div>
                      <p className="text-xs text-[var(--pf-muted)] leading-relaxed">{l.description}</p>
                      {l.flavorText && (
                        <p className="text-[11px] italic text-[var(--pf-muted)]">&ldquo;{l.flavorText}&rdquo;</p>
                      )}
                    </div>

                    <div className="space-y-2 pt-2 border-t border-[var(--pf-border)]">
                      <div className="flex items-center justify-between text-[11px] text-[var(--pf-muted)]">
                        <span>Seller: <strong className="text-[var(--pf-text)]">{l.sellerUsername}</strong></span>
                        <span className="inline-flex items-center gap-1">
                          <Clock className="w-3 h-3" /> Ends {new Date(l.expiresAt).toLocaleDateString()}
                        </span>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[10px] text-[var(--pf-muted)]">
                          +{formatCurrency(l.poolFee, currency)} to Pool
                        </span>
                        <div className="flex items-center gap-1.5">
                          {(l.isMine || isAdmin) && (
                            <button
                              type="button"
                              disabled={marketBusyId !== null}
                              onClick={() => void handleCancelMarketListing(l)}
                              className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--pf-border)] hover:border-red-500 hover:text-red-500 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                            >
                              {isCancelling && <Loader2 className="w-3 h-3 animate-spin" />}
                              Cancel
                            </button>
                          )}
                          {!l.isMine && (
                            <button
                              type="button"
                              disabled={!canAfford || Boolean(data?.concreteShoesActive) || marketBusyId !== null}
                              onClick={() => void handleBuyMarketListing(l)}
                              className="inline-flex items-center gap-1 px-3 py-1 rounded bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold transition cursor-pointer"
                            >
                              {isBuying ? <Loader2 className="w-3 h-3 animate-spin" /> : <ShoppingBag className="w-3 h-3" />}
                              {canAfford ? 'Buy Card' : t('store.needPts')}
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* SUB-TAB: SHOP */}
      {subTab === 'shop' && (
        <div className="space-y-4">
          {/* Category Filters */}
          <div className="flex flex-nowrap sm:flex-wrap gap-1.5 overflow-x-auto no-scrollbar -mx-1 px-1 pb-0.5">
            {(
              [
                { key: 'all', label: t('store.filterAll') },
                { key: 'utilities', label: t('store.filterUtilities', { count: utilities.length }) },
                { key: 'roles', label: t('store.filterRoles', { count: roles.length }) },
                { key: 'vouchers', label: t('store.filterVouchers', { count: vouchers.length }) },
                ...(data?.cardDrawingEnabled ? [{ key: 'cards', label: t('store.filterCards', { count: cardItems.length }) }] : []),
              ] as Array<{ key: ShopFilter; label: string }>
            ).map((f) => (
              <button
                key={f.key}
                type="button"
                onClick={() => setFilter(f.key)}
                className={`shrink-0 whitespace-nowrap px-3 py-1 rounded-md text-xs font-semibold border transition cursor-pointer ${
                  filter === f.key
                    ? 'bg-primary-500/15 border-primary-500 text-primary-700 dark:text-primary-300'
                    : 'border-[var(--pf-border)] bg-[var(--pf-card)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {f.label}
              </button>
            ))}
          </div>

          {(filter === 'all' || filter === 'utilities') && utilities.length > 0 && (
            <div className="space-y-2.5">
              <h3 className="pf-micro text-[var(--pf-muted)]">{t('store.sectionUtilities')}</h3>
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                {utilities.map(renderStoreItemCard)}
              </div>
            </div>
          )}

          {(filter === 'all' || filter === 'roles') && roles.length > 0 && (
            <div className="space-y-2.5">
              <h3 className="pf-micro text-[var(--pf-muted)]">{t('store.sectionRoles')}</h3>
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                {roles.map(renderStoreItemCard)}
              </div>
            </div>
          )}

          {(filter === 'all' || filter === 'vouchers') && vouchers.length > 0 && (
            <div className="space-y-2.5">
              <h3 className="pf-micro text-[var(--pf-muted)]">{t('store.sectionVouchers')}</h3>
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                {vouchers.map(renderStoreItemCard)}
              </div>
            </div>
          )}

          {(filter === 'all' || filter === 'cards') && data?.cardDrawingEnabled && (
            <div className="space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <h3 className="pf-micro text-[var(--pf-muted)]">{t('store.sectionCards', { count: cardItems.length })}</h3>
                {onOpenCards && (
                  <button
                    type="button"
                    onClick={onOpenCards}
                    className="text-xs font-semibold text-primary-600 dark:text-primary-400 hover:underline cursor-pointer"
                  >
                    {t('store.manageHand')}
                  </button>
                )}
              </div>
              {data.concreteShoesActive && (
                <div className="rounded-lg border border-red-400/50 dark:border-pf-loss/40 bg-red-100/80 dark:bg-pf-loss/15 px-4 py-3 text-xs font-medium text-red-800 dark:text-red-300">
                  🥾 Concrete Shoes keep you out of the Card Store until they wear off!
                </div>
              )}
              {data.hoochActive && (
                <div className="rounded-lg border border-amber-400 dark:border-amber-500/40 bg-amber-100/90 dark:bg-amber-500/15 px-4 py-2.5 text-xs font-medium text-amber-900 dark:text-amber-300">
                  🥃 Watered-Down Hooch is active: your next card purchase costs 25% more.
                </div>
              )}
              {cardItems.length === 0 ? (
                <div className="pf-card p-6 text-center text-xs text-[var(--pf-muted)]">
                  No cards are currently enabled in the store.
                </div>
              ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
                  {cardItems.map((card) => {
                    const canAfford = userPoints >= card.effectiveCost;
                    const blocked = Boolean(data.concreteShoesActive) || !canAfford;
                    const isBuying = buyingKey === `card:${card.cardId}`;
                    return (
                      <div
                        key={card.cardId}
                        className="relative overflow-hidden rounded-lg bg-[var(--pf-card)] p-4 pt-4.5 flex flex-col justify-between gap-3"
                        style={{
                          border: '1px solid var(--pf-border)',
                          backgroundImage: `linear-gradient(180deg, ${card.rarityColor}14 0%, transparent 56px)`,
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
                            backgroundColor: card.rarityColor,
                          }}
                        />
                        <div>
                          <div className="flex items-start justify-between gap-2">
                            <div>
                              <h4 className="font-semibold text-sm leading-snug">{card.name}</h4>
                              <div className="text-[11px] text-[var(--pf-muted)] mt-0.5">
                                {card.rarityIcon} {card.rarity}
                              </div>
                            </div>
                            <span className="shrink-0 inline-flex items-center gap-1 font-mono text-xs font-bold px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                              <Coins className="w-3 h-3 text-primary-500" />
                              {formatCurrency(card.effectiveCost, currency)}
                            </span>
                          </div>
                          <p className="text-xs text-[var(--pf-muted)] leading-relaxed mt-1.5">
                            {card.description}
                          </p>
                        </div>

                        <div className="flex items-center justify-between pt-2 border-t border-[var(--pf-border)]">
                          <span className="text-[11px] text-[var(--pf-muted)]">
                            {card.userPlayable ? 'Adds to hand (playable)' : card.addToInventory ? 'Adds to hand' : 'Instant effect'}
                          </span>
                          <button
                            type="button"
                            disabled={blocked || buyingKey !== null}
                            onClick={() => void handleBuyCard(card)}
                            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-45 text-white text-xs font-semibold transition cursor-pointer"
                          >
                            {isBuying ? <Loader2 className="w-3 h-3 animate-spin" /> : <Sparkles className="w-3 h-3" />}
                            {canAfford ? `Buy (${formatCurrency(card.effectiveCost, currency)})` : t('store.needPts')}
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {utilities.length === 0 && roles.length === 0 && vouchers.length === 0 && cardItems.length === 0 && (
            <div className="pf-card p-8 text-center text-sm text-[var(--pf-muted)]">
              No items are currently enabled in this server&apos;s store.
            </div>
          )}
        </div>
      )}

      {/* SUB-TAB: MY ITEMS & HISTORY */}
      {subTab === 'my-items' && (
        <div className="space-y-4">
          <div className="pf-card p-4 sm:p-5 space-y-3">
            <h3 className="pf-display text-sm font-bold flex items-center gap-2">
              <Package className="w-4 h-4 text-primary-500" /> Active Perks &amp; Consumables
            </h3>
            {(!catalog?.myItems || catalog.myItems.length === 0) ? (
              <p className="text-xs text-[var(--pf-muted)]">
                You don&apos;t have any active store perks or consumables yet.
              </p>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                {catalog.myItems.map((it) => (
                  <div
                    key={it.key}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3.5 flex items-start justify-between gap-3"
                  >
                    <div className="flex items-start gap-2.5 min-w-0">
                      {it.emoji?.trim() && <span className="text-lg">{it.emoji}</span>}
                      <div className="min-w-0">
                        <div className="font-semibold text-sm">{it.name}</div>
                        <div className="text-xs text-[var(--pf-muted)] mt-0.5">{it.description}</div>
                        {it.expiresAt && (
                          <div className="text-[11px] font-mono text-amber-800 dark:text-amber-300 mt-1 flex items-center gap-1">
                            <Clock className="w-3 h-3" /> Expires {new Date(it.expiresAt).toLocaleString()}
                          </div>
                        )}
                      </div>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      {it.key === 'wheel_boost_ticket' && onOpenWatchlist && (
                        <button
                          type="button"
                          onClick={onOpenWatchlist}
                          className="text-xs font-semibold text-primary-600 dark:text-primary-400 hover:underline cursor-pointer"
                        >
                          Use in Watchlist →
                        </button>
                      )}
                      {(it.quantity ?? 0) > 0 && (
                        <span className="font-mono text-xs font-bold px-2 py-0.5 rounded bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300">
                          ×{it.quantity}
                        </span>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="pf-card p-4 sm:p-5 space-y-3">
            <h3 className="pf-display text-sm font-bold">Your Recent Purchases</h3>
            {myPurchases.length === 0 ? (
              <p className="text-xs text-[var(--pf-muted)]">No store purchases recorded yet.</p>
            ) : (
              <div className="divide-y divide-[var(--pf-border)] border border-[var(--pf-border)] rounded-md overflow-hidden">
                {myPurchases.map((p) => {
                  const badge = formatStatusBadge(p.Status);
                  return (
                    <div
                      key={p.ID}
                      className="px-3.5 py-2.5 bg-[var(--pf-card-alt)] flex flex-wrap items-center justify-between gap-2 text-xs"
                    >
                      <div className="min-w-0">
                        <span className="font-semibold">{p.ItemNameSnapshot}</span>
                        <span className="text-[var(--pf-muted)] ml-2 font-mono">
                          {formatCurrency(p.PricePaid, currency)}
                        </span>
                      </div>
                      <div className="flex items-center gap-2">
                        <span className={`px-2 py-0.5 rounded-full border text-[10px] font-semibold ${badge.cls}`}>
                          {badge.label}
                        </span>
                        <span className="text-[11px] text-[var(--pf-muted)]">
                          {new Date(p.CreatedAt).toLocaleDateString()}
                        </span>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {/* SUB-TAB: MANAGE STORE (ADMIN) */}
      {subTab === 'manage' && isAdmin && (
        <div className="space-y-5">
          {/* Pro Showcase / Status Bar */}
          {!data?.premiumEnabled && (
            <div className="rounded-lg border border-amber-400/60 dark:border-amber-500/40 bg-amber-100/80 dark:bg-amber-500/10 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="flex items-start gap-2.5">
                <Crown className="w-5 h-5 text-amber-700 dark:text-amber-400 shrink-0 mt-0.5" />
                <div>
                  <div className="font-semibold text-sm text-amber-950 dark:text-amber-200">
                    Unlock Discord Role Rewards, Unlimited Vouchers &amp; Custom Currency with PerfectOdds Pro
                  </div>
                  <div className="text-xs text-amber-900 dark:text-amber-300/90 mt-0.5">
                    Free servers get all built-in Utilities, Card Store pricing, and up to {catalog?.freeVoucherLimit ?? 3} Custom Vouchers ({catalog?.freeVoucherCount ?? 0}/{catalog?.freeVoucherLimit ?? 3} used).
                  </div>
                </div>
              </div>
              {data?.premiumTrialAvailable && (
                <button
                  type="button"
                  disabled={startingTrial}
                  onClick={() => void handleStartTrial()}
                  className="shrink-0 inline-flex items-center gap-1.5 rounded-md bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold px-3.5 py-2 transition cursor-pointer disabled:opacity-50"
                >
                  {startingTrial && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  Start 14-Day Free Trial
                </button>
              )}
            </div>
          )}

          {/* Custom Vouchers & Role Rewards */}
          <div className="pf-card p-4 sm:p-5 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="pf-display text-sm font-bold flex items-center gap-2">
                  <Gift className="w-4 h-4 text-primary-500" /> Custom Vouchers &amp; Role Rewards
                </h3>
                <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                  Vouchers post a claim card to Discord for admins to fulfill or refund. Role Rewards auto-assign &amp; auto-expire Discord roles.
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {!data?.premiumEnabled && (
                  <span className="text-[11px] font-mono px-2 py-1 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)]">
                    Vouchers: {catalog?.freeVoucherCount ?? 0} / {catalog?.freeVoucherLimit ?? 3}
                  </span>
                )}
                <button
                  type="button"
                  onClick={() => openCreateForm('custom_voucher')}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" /> Add Voucher
                </button>
                <button
                  type="button"
                  disabled={!data?.premiumEnabled}
                  onClick={() => openCreateForm('discord_role')}
                  title={!data?.premiumEnabled ? 'Requires PerfectOdds Pro' : 'Add Discord Role Reward'}
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md border border-purple-400/60 bg-purple-100 text-purple-900 dark:bg-purple-500/15 dark:text-purple-200 hover:bg-purple-200 dark:hover:bg-purple-500/25 disabled:opacity-50 text-xs font-semibold transition cursor-pointer"
                >
                  <Shield className="w-3.5 h-3.5" /> Add Role Reward {!data?.premiumEnabled && '(Pro)'}
                </button>
              </div>
            </div>

            {showItemForm && (
              <form
                onSubmit={handleSaveStoreItem}
                className="rounded-lg border border-primary-500/40 bg-[var(--pf-card-alt)] p-4 space-y-3"
              >
                <div className="flex items-center justify-between">
                  <div className="text-xs font-bold uppercase tracking-wider text-primary-600 dark:text-primary-400">
                    {editingItemId ? 'Edit' : 'New'}{' '}
                    {itemType === 'discord_role' ? 'Discord Role Reward (Pro)' : 'Custom Voucher'}
                  </div>
                  <button
                    type="button"
                    onClick={() => setShowItemForm(false)}
                    className="p-1 rounded hover:bg-[var(--pf-card)] text-[var(--pf-muted)] cursor-pointer"
                  >
                    <X className="w-4 h-4" />
                  </button>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div className="sm:col-span-2">
                    <label className="text-xs font-medium block mb-1">Name</label>
                    <input
                      value={itemName}
                      onChange={(e) => setItemName(e.target.value)}
                      placeholder={itemType === 'discord_role' ? 'VIP Role (7 Days)' : 'Pick Next Movie Night Title'}
                      className="pf-input w-full px-3 py-1.5 text-sm"
                      required
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="text-xs font-medium block mb-1">Emoji</label>
                      <input
                        value={itemEmoji}
                        placeholder="Optional"
                        onChange={(e) => setItemEmoji(e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Price</label>
                      <input
                        type="number"
                        step="1"
                        min="1"
                        value={itemPrice}
                        onChange={(e) => setItemPrice(e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                        required
                      />
                    </div>
                  </div>
                </div>

                <div>
                  <label className="text-xs font-medium block mb-1">Description</label>
                  <input
                    value={itemDesc}
                    onChange={(e) => setItemDesc(e.target.value)}
                    placeholder="What does the buyer get?"
                    className="pf-input w-full px-3 py-1.5 text-sm"
                  />
                </div>

                {itemType === 'discord_role' && (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 p-3 rounded-md bg-purple-100/70 dark:bg-purple-500/10 border border-purple-300 dark:border-purple-500/30">
                    <div>
                      <label className="text-xs font-medium block mb-1">Discord Role</label>
                      <select
                        value={itemRoleId}
                        onChange={(e) => setItemRoleId(e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                        required
                      >
                        <option value="">Select a role...</option>
                        {(data?.roles || []).map((r) => (
                          <option key={r.id} value={r.id}>
                            @{r.name}
                          </option>
                        ))}
                      </select>
                    </div>
                    <div>
                      <label className="text-xs font-medium block mb-1">Duration (hours, 0 = Permanent)</label>
                      <input
                        type="number"
                        min="0"
                        value={itemRoleHours}
                        onChange={(e) => setItemRoleHours(e.target.value)}
                        className="pf-input w-full px-3 py-1.5 text-sm"
                      />
                    </div>
                    <p className="sm:col-span-2 text-[11px] text-purple-900 dark:text-purple-200">
                      Make sure the bot&apos;s highest role in Discord Server Settings → Roles sits <strong>above</strong> the target reward role so Discord allows granting it.
                    </p>
                  </div>
                )}

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div>
                    <label className="text-xs font-medium block mb-1">Stock (blank = unlimited)</label>
                    <input
                      type="number"
                      min="0"
                      value={itemStock}
                      onChange={(e) => setItemStock(e.target.value)}
                      placeholder="Unlimited"
                      className="pf-input w-full px-3 py-1.5 text-sm"
                    />
                  </div>
                  <div>
                    <label className="text-xs font-medium block mb-1">Max / User (0 = unlimited)</label>
                    <input
                      type="number"
                      min="0"
                      value={itemMaxPerUser}
                      onChange={(e) => setItemMaxPerUser(e.target.value)}
                      className="pf-input w-full px-3 py-1.5 text-sm"
                    />
                  </div>
                  <div>
                    <label className="text-xs font-medium block mb-1">Cooldown Hours (0 = none)</label>
                    <input
                      type="number"
                      min="0"
                      value={itemCooldown}
                      onChange={(e) => setItemCooldown(e.target.value)}
                      className="pf-input w-full px-3 py-1.5 text-sm"
                    />
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                  <div className="flex flex-wrap items-center gap-4 text-xs">
                    <label className="inline-flex items-center gap-1.5 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={itemEnabled}
                        onChange={(e) => setItemEnabled(e.target.checked)}
                      />
                      Enabled in Shop
                    </label>
                    <label className="inline-flex items-center gap-1.5 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={itemSendToPool}
                        onChange={(e) => setItemSendToPool(e.target.checked)}
                      />
                      Send Points to Prize Pool
                    </label>
                  </div>

                  <button
                    type="submit"
                    disabled={savingItem}
                    className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                  >
                    {savingItem && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    {editingItemId ? 'Save Changes' : 'Create Item'}
                  </button>
                </div>
              </form>
            )}

            <div className="space-y-2">
              {(catalog?.adminItems || [])
                .filter((it) => it.itemType === 'custom_voucher' || it.itemType === 'discord_role')
                .map((it) => (
                  <div
                    key={it.id}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-3"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 text-sm font-semibold">
                        {it.emoji?.trim() && <span>{it.emoji}</span>}
                        <span>{it.name}</span>
                        {!it.enabled && (
                          <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-200 text-slate-800 dark:bg-slate-600/30 dark:text-slate-300">
                            Disabled
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-[var(--pf-muted)]">
                        {formatCurrency(it.price, currency)}
                        {it.roleName ? ` • @${it.roleName}` : ''}
                        {it.stockRemaining !== null && it.stockRemaining !== undefined ? ` • Stock: ${it.stockRemaining}` : ''}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => openEditForm(it)}
                        className="p-1.5 rounded border border-[var(--pf-border)] hover:border-primary-500 text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer"
                        title="Edit item"
                      >
                        <Pencil className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleDeleteStoreItem(it)}
                        className="p-1.5 rounded border border-[var(--pf-border)] hover:border-red-500 text-red-600 dark:text-red-400 cursor-pointer"
                        title="Delete item"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                ))}
            </div>
          </div>

          {/* Built-in Utilities */}
          <div className="pf-card p-4 sm:p-5 space-y-3">
            <h3 className="pf-display text-sm font-bold">Built-in Server Utilities</h3>
            <p className="text-xs text-[var(--pf-muted)]">
              Tune prices or toggle utilities. Items tied to disabled server features automatically hide from members.
            </p>
            <div className="space-y-2.5">
              {(catalog?.adminItems || [])
                .filter((it) => it.itemType === 'utility' && it.refKey)
                .map((u) => {
                  const refKey = u.refKey!;
                  const draft = utilDrafts[refKey] || {
                    price: String(u.price),
                    enabled: u.enabled,
                    sendPointsToPool: u.sendPointsToPool,
                  };
                  return (
                    <div
                      key={refKey}
                      className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex flex-col lg:flex-row lg:items-center justify-between gap-3"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 font-semibold text-sm">
                          {u.emoji?.trim() && <span>{u.emoji}</span>}
                          <span>{u.name}</span>
                          {u.moduleHidden && (
                            <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-100 text-amber-900 dark:bg-amber-500/15 dark:text-amber-300">
                              {u.moduleHiddenReason || 'Hidden (Module Off)'}
                            </span>
                          )}
                        </div>
                        <p className="text-xs text-[var(--pf-muted)] mt-0.5">{u.description}</p>
                      </div>

                      <div className="flex flex-wrap items-center gap-3 shrink-0">
                        <label className="inline-flex items-center gap-1.5 text-xs cursor-pointer">
                          <input
                            type="checkbox"
                            checked={draft.enabled}
                            onChange={(e) =>
                              setUtilDrafts((p) => ({ ...p, [refKey]: { ...draft, enabled: e.target.checked } }))
                            }
                          />
                          Enabled
                        </label>
                        <label className="inline-flex items-center gap-1.5 text-xs cursor-pointer">
                          <input
                            type="checkbox"
                            checked={draft.sendPointsToPool}
                            onChange={(e) =>
                              setUtilDrafts((p) => ({
                                ...p,
                                [refKey]: { ...draft, sendPointsToPool: e.target.checked },
                              }))
                            }
                          />
                          To Pool
                        </label>
                        <input
                          type="number"
                          min="1"
                          step="1"
                          value={draft.price}
                          onChange={(e) =>
                            setUtilDrafts((p) => ({ ...p, [refKey]: { ...draft, price: e.target.value } }))
                          }
                          className="pf-input w-24 px-2.5 py-1 text-xs font-mono"
                        />
                        <button
                          type="button"
                          disabled={savingUtil === refKey}
                          onClick={() => void handleSaveUtility(u)}
                          className="px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                        >
                          {savingUtil === refKey ? 'Saving...' : 'Save'}
                        </button>
                      </div>
                    </div>
                  );
                })}
            </div>
          </div>

          {/* Card Store Multiplier & Per-Card Overrides */}
          {data?.cardDrawingEnabled && (
            <div className="pf-card p-4 sm:p-5 space-y-4">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div>
                  <h3 className="pf-display text-sm font-bold flex items-center gap-2">
                    <Layers className="w-4 h-4 text-primary-500" /> Card Store Pricing &amp; Overrides
                  </h3>
                  <p className="text-xs text-[var(--pf-muted)] mt-0.5">
                    Scale every card price globally or set custom prices / disable specific cards.
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <span className="text-xs text-[var(--pf-muted)]">Multiplier:</span>
                  <input
                    type="number"
                    step="0.05"
                    min="0.25"
                    max="5"
                    value={cardMultiplierDraft}
                    onChange={(e) => setCardMultiplierDraft(e.target.value)}
                    className="pf-input w-20 px-2.5 py-1 text-xs font-mono"
                  />
                  <button
                    type="button"
                    disabled={savingMultiplier}
                    onClick={() => void handleSaveCardMultiplier()}
                    className="px-3 py-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer disabled:opacity-50"
                  >
                    {savingMultiplier ? 'Saving...' : 'Apply'}
                  </button>
                </div>
              </div>

              <input
                value={cardSearch}
                onChange={(e) => setCardSearch(e.target.value)}
                placeholder="Filter cards by name or rarity..."
                className="pf-input w-full sm:max-w-xs px-3 py-1.5 text-xs"
              />

              <div className="max-h-[360px] overflow-y-auto space-y-2 pr-1">
                {filteredAdminCards.map((c) => {
                  const draft = cardDrafts[c.cardId] || { enabled: c.enabled, price: '' };
                  return (
                    <div
                      key={c.cardId}
                      className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3 py-2 flex flex-wrap items-center justify-between gap-2 text-xs"
                    >
                      <div className="min-w-0">
                        <span className="font-semibold">{c.name}</span>
                        <span className="ml-2 text-[var(--pf-muted)]">
                          {c.rarity} • Default {formatCurrency(c.defaultCost, currency)}
                        </span>
                      </div>
                      <div className="flex items-center gap-2.5">
                        <label className="inline-flex items-center gap-1 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={draft.enabled}
                            onChange={(e) =>
                              setCardDrafts((p) => ({
                                ...p,
                                [c.cardId]: { ...draft, enabled: e.target.checked },
                              }))
                            }
                          />
                          Enabled
                        </label>
                        <input
                          type="number"
                          min="0"
                          placeholder="Default"
                          value={draft.price}
                          onChange={(e) =>
                            setCardDrafts((p) => ({
                              ...p,
                              [c.cardId]: { ...draft, price: e.target.value },
                            }))
                          }
                          className="pf-input w-24 px-2 py-1 text-xs font-mono"
                        />
                        <button
                          type="button"
                          disabled={savingCardId === c.cardId}
                          onClick={() => void handleSaveCardOverride(c)}
                          className="px-2.5 py-1 rounded bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold cursor-pointer disabled:opacity-50"
                        >
                          {savingCardId === c.cardId ? '...' : 'Save'}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      )}

      {/* SUB-TAB: FULFILLMENT QUEUE (ADMIN) */}
      {subTab === 'fulfillment' && isAdmin && (
        <div className="pf-card p-4 sm:p-5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="pf-display text-sm font-bold">Voucher Fulfillment Queue</h3>
              <p className="text-xs text-[var(--pf-muted)]">
                Mark redeemed custom vouchers as fulfilled or refund points back to the buyer.
              </p>
            </div>
            <label className="inline-flex items-center gap-1.5 text-xs cursor-pointer">
              <input
                type="checkbox"
                checked={showAllServerPurchases}
                onChange={(e) => setShowAllServerPurchases(e.target.checked)}
              />
              Show all server purchases
            </label>
          </div>

          {adminPurchases.length === 0 ? (
            <div className="rounded-md border border-dashed border-[var(--pf-border)] p-8 text-center text-xs text-[var(--pf-muted)]">
              No pending voucher claims right now!
            </div>
          ) : (
            <div className="space-y-2">
              {adminPurchases.map((p) => {
                const badge = formatStatusBadge(p.Status);
                return (
                  <div
                    key={p.ID}
                    className="rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-3 flex flex-wrap items-center justify-between gap-3 text-xs"
                  >
                    <div className="space-y-0.5 min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-semibold text-sm">{p.ItemNameSnapshot}</span>
                        <span className={`px-2 py-0.5 rounded-full border text-[10px] font-semibold ${badge.cls}`}>
                          {badge.label}
                        </span>
                      </div>
                      <div className="text-[var(--pf-muted)]">
                        Buyer: <strong className="text-[var(--pf-text)]">{p.Username || p.DiscordID}</strong> • Paid{' '}
                        <span className="font-mono">{formatCurrency(p.PricePaid, currency)}</span> •{' '}
                        {new Date(p.CreatedAt).toLocaleString()}
                      </div>
                    </div>

                    {p.Status === 'pending' && (
                      <div className="flex items-center gap-2 shrink-0">
                        <button
                          type="button"
                          disabled={fulfillingId === p.ID}
                          onClick={() => void handleFulfillOrRefund(p.ID, 'fulfill')}
                          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-md bg-emerald-600 hover:bg-emerald-700 text-white font-semibold transition cursor-pointer disabled:opacity-50"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" /> Mark Fulfilled
                        </button>
                        <button
                          type="button"
                          disabled={fulfillingId === p.ID}
                          onClick={() => void handleFulfillOrRefund(p.ID, 'refund')}
                          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-md border border-red-400 text-red-700 dark:text-red-300 hover:bg-red-500/10 font-semibold transition cursor-pointer disabled:opacity-50"
                        >
                          <Undo2 className="w-3.5 h-3.5" /> Refund
                        </button>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* Interactive Card Resolution Modal for Card Store Purchases */}
      {pendingDrawData && (
        <CardDrawModal
          guildId={guildId}
          drawData={pendingDrawData}
          skipAnimation
          onClose={() => {
            setPendingDrawData(null);
            void loadStore();
            onBalanceUpdated?.();
          }}
          onResolved={() => {
            setPendingDrawData(null);
            void loadStore();
            onBalanceUpdated?.();
          }}
        />
      )}
    </div>
  );
};
