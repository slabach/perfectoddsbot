import React, { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Coins,
  ExternalLink,
  Eye,
  Loader2,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { apiFetch } from '../api';
import { openExternalUrl } from '../discordActivity';
import {
  CardDrawResponse,
  CardDrawStatus,
  CardResolveResponse,
  PendingCardSelection,
  PrivateInventoryReveal,
  SpyKidsInfo,
} from '../types';
import { useConfirm } from './ConfirmDialog';

interface Props {
  guildId: string;
  drawData: CardDrawResponse | null;
  skipAnimation?: boolean;
  onClose: () => void;
  onResolved: (opts?: { spyKidsInfo?: SpyKidsInfo | null; nextDrawStatus?: CardDrawStatus }) => void;
  onDrawAgain?: (nextStatus?: CardDrawStatus) => void;
}

type AnimStage = 'summon' | 'flip' | 'revealed';
type BurstPhase = 'idle' | 'start' | 'fly';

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

function getSparkCount(rarity: string): number {
  switch (rarity.toLowerCase()) {
    case 'mythic':
      return 18;
    case 'epic':
      return 12;
    case 'rare':
      return 8;
    case 'uncommon':
      return 5;
    default:
      return 0;
  }
}

export const CardDrawModal: React.FC<Props> = ({
  guildId,
  drawData,
  skipAnimation = false,
  onClose,
  onResolved,
  onDrawAgain,
}) => {
  const confirmDialog = useConfirm();
  const [stage, setStage] = useState<AnimStage>('summon');
  const [burstPhase, setBurstPhase] = useState<BurstPhase>('idle');
  const [summonEntered, setSummonEntered] = useState(true);

  const [activePending, setActivePending] = useState<PendingCardSelection | null>(null);
  const [resolvedOutcome, setResolvedOutcome] = useState<CardResolveResponse | null>(null);
  const [selectedValue, setSelectedValue] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const rarity = (activePending?.rarity || drawData?.card.rarity || 'Common').trim();
  const rarityColor = activePending?.rarityColor || drawData?.card.rarityColor || '#95A5A6';
  const rarityIcon = activePending?.rarityIcon || drawData?.card.rarityIcon || '🤍';
  const isHighRarity = rarity.toLowerCase() === 'epic' || rarity.toLowerCase() === 'mythic';
  const isHolo =
    rarity.toLowerCase() === 'rare' ||
    rarity.toLowerCase() === 'epic' ||
    rarity.toLowerCase() === 'mythic';
  const isMythic = rarity.toLowerCase() === 'mythic';
  const flipMs = isMythic ? 1100 : isHighRarity ? 900 : 550;
  const flipDurationSec = isMythic ? '1.1s' : isHighRarity ? '0.9s' : '0.58s';
  const prefersReducedMotion =
    typeof window !== 'undefined' &&
    Boolean(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  const immediateReveal = skipAnimation || prefersReducedMotion;

  // Reset modal state whenever drawData changes (e.g. clicking "Draw Again")
  useEffect(() => {
    if (!drawData) return;
    setActivePending(drawData.pending || null);
    setResolvedOutcome(null);
    setSelectedValue('');
    setSearchQuery('');
    setError(null);
    setSubmitting(false);

    if (immediateReveal) {
      setStage('revealed');
      setBurstPhase('idle');
      setSummonEntered(true);
      return;
    }

    setStage('summon');
    setBurstPhase('idle');
    setSummonEntered(false);

    let raf1 = 0;
    let raf2 = 0;
    raf1 = window.requestAnimationFrame(() => {
      raf2 = window.requestAnimationFrame(() => {
        setSummonEntered(true);
      });
    });

    const summonMs = isHighRarity ? 1050 : 650;

    const t1 = window.setTimeout(() => {
      setStage('flip');
      setBurstPhase('start');
    }, summonMs);

    const t2 = window.setTimeout(() => {
      setStage('revealed');
    }, summonMs + flipMs);

    return () => {
      window.cancelAnimationFrame(raf1);
      window.cancelAnimationFrame(raf2);
      window.clearTimeout(t1);
      window.clearTimeout(t2);
    };
  }, [drawData, immediateReveal, isHighRarity, flipMs]);

  useEffect(() => {
    if (burstPhase === 'start') {
      let raf1 = 0;
      let raf2 = 0;
      raf1 = window.requestAnimationFrame(() => {
        raf2 = window.requestAnimationFrame(() => {
          setBurstPhase('fly');
        });
      });
      return () => {
        window.cancelAnimationFrame(raf1);
        window.cancelAnimationFrame(raf2);
      };
    }
    if (burstPhase === 'fly') {
      const timer = window.setTimeout(() => setBurstPhase('idle'), isHighRarity ? 1200 : 900);
      return () => window.clearTimeout(timer);
    }
  }, [burstPhase, isHighRarity]);

  const handleSkipAnimation = () => {
    if (stage !== 'revealed') {
      if (stage === 'summon' && burstPhase === 'idle') {
        setBurstPhase('start');
      }
      setStage('revealed');
      setSummonEntered(true);
    }
  };

  useEffect(() => {
    if (!drawData) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !activePending && !submitting) {
        onClose();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [drawData, activePending, submitting, onClose]);

  const sparks = useMemo(() => {
    const count = getSparkCount(rarity);
    return Array.from({ length: count }, (_, idx) => {
      const angle = (Math.PI * 2 * idx) / count + (idx % 2 === 0 ? 0.1 : -0.1);
      const dist = isMythic ? 120 + (idx % 3) * 28 : 85 + (idx % 3) * 20;
      return {
        id: idx,
        tx: `${Math.round(Math.cos(angle) * dist)}px`,
        ty: `${Math.round(Math.sin(angle) * dist)}px`,
        size: isMythic && idx % 3 === 0 ? 9 : 6,
        delay: `${(idx % 4) * 35}ms`,
      };
    });
  }, [rarity, isMythic]);

  const filteredChoices = useMemo(() => {
    if (!activePending) return [];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return activePending.choices;
    return activePending.choices.filter(
      (c) =>
        c.label.toLowerCase().includes(q) ||
        (c.sublabel && c.sublabel.toLowerCase().includes(q)) ||
        (c.rarity && c.rarity.toLowerCase().includes(q))
    );
  }, [activePending, searchQuery]);

  if (!drawData) return null;

  const displayCard = activePending
    ? {
        name: activePending.cardName,
        description: activePending.cardDescription,
        rarity: activePending.rarity,
        rarityColor: activePending.rarityColor,
        rarityIcon: activePending.rarityIcon,
        expansion: activePending.expansion,
        flavorText: activePending.flavorText,
      }
    : drawData.card;

  const handleResolveSubmit = async (cancelMagician = false) => {
    if (!activePending || submitting) return;
    if (!cancelMagician && !selectedValue) {
      setError('Please select an option first.');
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const res = await apiFetch<CardResolveResponse>(`/api/guilds/${guildId}/cards/draw/resolve`, {
        method: 'POST',
        body: JSON.stringify({
          token: activePending.token,
          selection: cancelMagician ? '' : selectedValue,
          cancel: cancelMagician,
        }),
      });

      if (res.pending) {
        setActivePending(res.pending);
        setSelectedValue('');
        setSearchQuery('');
      } else {
        setActivePending(null);
        setResolvedOutcome(res);
        onResolved({ nextDrawStatus: res.nextDrawStatus });
      }
    } catch (e: any) {
      setError(e.message || 'Failed to resolve card selection.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleForfeit = async () => {
    if (!activePending || submitting) return;
    const ok = await confirmDialog({
      eyebrow: 'Forfeit Pending Card',
      title: `Forfeit ${activePending.cardName}?`,
      message:
        'You will lose this pending selection without triggering its effect (any draw or purchase cost already paid is not refunded).',
      confirmLabel: 'Forfeit Card',
      tone: 'danger',
    });
    if (!ok) return;

    setSubmitting(true);
    setError(null);
    try {
      const res = await apiFetch<CardResolveResponse>(`/api/guilds/${guildId}/cards/draw/resolve`, {
        method: 'POST',
        body: JSON.stringify({
          token: activePending.token,
          forfeit: true,
        }),
      });
      setActivePending(null);
      setResolvedOutcome(res);
      onResolved({ nextDrawStatus: res.nextDrawStatus });
    } catch (e: any) {
      setError(e.message || 'Failed to forfeit card.');
    } finally {
      setSubmitting(false);
    }
  };

  const finalMessage = resolvedOutcome?.message ?? drawData.result?.message ?? '';
  const finalPointsDelta =
    resolvedOutcome?.pointsDelta ?? drawData.result?.pointsDelta ?? 0;
  const finalPoolDelta =
    resolvedOutcome?.poolDelta ?? drawData.result?.poolDelta ?? 0;
  const finalUserPoints =
    resolvedOutcome?.userPoints ?? drawData.userPoints;
  const finalPool = resolvedOutcome?.pool ?? drawData.pool;
  const finalWarning =
    resolvedOutcome?.discordWarning || drawData.discordWarning || '';
  const nextDrawStatus =
    resolvedOutcome?.nextDrawStatus || drawData.nextDrawStatus;
  const privateReveal: PrivateInventoryReveal | null | undefined =
    resolvedOutcome?.privateReveal;

  const isStore = drawData.source === 'store';
  const showFlipped = stage === 'flip' || stage === 'revealed';

  return (
    <div
      role="dialog"
      aria-modal="true"
      className="fixed inset-0 z-[55] bg-black/75 backdrop-blur-sm flex items-center justify-center p-3 sm:p-5"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && stage === 'revealed' && !activePending && !submitting) {
          onClose();
        }
      }}
    >
      <div className="pf-card w-full max-w-lg max-h-[92dvh] overflow-y-auto p-4 sm:p-6 space-y-4 shadow-2xl relative">
        {/* Header bar */}
        <div className="flex items-center justify-between gap-2">
          <div className="pf-micro text-[var(--pf-muted)] flex items-center gap-1.5">
            <Sparkles className="w-3.5 h-3.5 text-primary-500" />
            {isStore ? 'Store Purchase' : 'Card Draw'}
            {stage !== 'revealed' && (
              <span className="text-[10px] opacity-75 ml-1">• Tap card to skip</span>
            )}
          </div>
          {stage === 'revealed' && !activePending && !submitting && (
            <button
              type="button"
              onClick={onClose}
              aria-label="Close modal"
              className="p-1.5 -mr-1.5 rounded-md text-[var(--pf-muted)] hover:text-[var(--pf-text)] cursor-pointer"
            >
              <X className="w-5 h-5" />
            </button>
          )}
        </div>

        {/* 3D Card Stage */}
        <div
          className="relative flex items-center justify-center py-2 cursor-pointer select-none"
          style={{ perspective: '1200px' }}
          onClick={handleSkipAnimation}
        >
          {/* Ambient radial aura behind card */}
          <div
            className="pointer-events-none"
            style={{
              position: 'absolute',
              inset: '-12px',
              borderRadius: '24px',
              background: `radial-gradient(ellipse at center, ${rarityColor}45 0%, ${rarityColor}14 45%, transparent 72%)`,
              filter: 'blur(16px)',
              transform:
                stage === 'flip' ? 'scale(1.06)' : stage === 'summon' ? 'scale(1.02)' : 'scale(1)',
              opacity: stage === 'flip' ? 0.95 : stage === 'summon' ? 0.8 : 0.42,
              transition: immediateReveal
                ? 'none'
                : 'transform 0.55s ease-out, opacity 0.55s ease-out',
              zIndex: 0,
            }}
          />

          {/* Burst FX overlay (isolated from flex/3D card flow) */}
          {burstPhase !== 'idle' && (
            <div
              style={{
                position: 'absolute',
                inset: 0,
                pointerEvents: 'none',
                zIndex: 20,
                overflow: 'visible',
              }}
            >
              {isMythic && (
                <div
                  style={{
                    position: 'absolute',
                    left: '50%',
                    top: '50%',
                    width: '190px',
                    height: '190px',
                    marginLeft: '-95px',
                    marginTop: '-95px',
                    borderRadius: '9999px',
                    border: `2px solid ${rarityColor}`,
                    pointerEvents: 'none',
                    transform: burstPhase === 'fly' ? 'scale(1.85)' : 'scale(0.55)',
                    opacity: burstPhase === 'fly' ? 0 : 0.9,
                    transition:
                      burstPhase === 'fly'
                        ? 'transform 0.78s cubic-bezier(0.16, 1, 0.3, 1), opacity 0.72s ease-out'
                        : 'none',
                  }}
                />
              )}
              {sparks.map((sp) => (
                <span
                  key={sp.id}
                  style={{
                    position: 'absolute',
                    left: '50%',
                    top: '50%',
                    width: `${sp.size}px`,
                    height: `${sp.size}px`,
                    marginLeft: `${-sp.size / 2}px`,
                    marginTop: `${-sp.size / 2}px`,
                    borderRadius: '9999px',
                    backgroundColor: rarityColor,
                    boxShadow: `0 0 8px ${rarityColor}`,
                    pointerEvents: 'none',
                    transform:
                      burstPhase === 'fly'
                        ? `translate(${sp.tx}, ${sp.ty}) scale(0.15)`
                        : 'translate(0px, 0px) scale(1)',
                    opacity: burstPhase === 'fly' ? 0 : 0.95,
                    transition:
                      burstPhase === 'fly'
                        ? `transform 0.72s cubic-bezier(0.16, 1, 0.3, 1) ${sp.delay}, opacity 0.72s ease-out ${sp.delay}`
                        : 'none',
                  }}
                />
              ))}
            </div>
          )}

          {/* Summon Motion Wrapper (separate from 3D rotation container) */}
          <div
            className="w-full relative z-10"
            style={{
              opacity: immediateReveal || summonEntered ? 1 : 0,
              transform:
                immediateReveal || summonEntered
                  ? 'translateY(0px) scale(1)'
                  : 'translateY(18px) scale(0.93)',
              transition: immediateReveal
                ? 'none'
                : 'transform 0.5s cubic-bezier(0.22, 1, 0.36, 1), opacity 0.35s ease-out',
            }}
          >
            {/* 3D Flipping Card */}
            <div
              style={{
                position: 'relative',
                width: '100%',
                transformStyle: 'preserve-3d',
                transition: immediateReveal
                  ? 'none'
                  : `transform ${flipDurationSec} cubic-bezier(0.22, 1, 0.36, 1)`,
                transform: !immediateReveal && showFlipped ? 'rotateY(180deg)' : 'rotateY(0deg)',
              }}
            >
              {/* Card Back (only mounted while animating before settled reveal) */}
              {!immediateReveal && stage !== 'revealed' && (
                <div
                  className="rounded-xl border-2 p-6 flex flex-col items-center justify-center text-center text-white shadow-xl"
                  style={{
                    position: 'absolute',
                    inset: 0,
                    backfaceVisibility: 'hidden',
                    WebkitBackfaceVisibility: 'hidden',
                    transform: 'rotateY(0deg)',
                    background:
                      'linear-gradient(145deg, #0b1224 0%, #162447 52%, #070a12 100%)',
                    borderColor: rarityColor,
                    boxShadow: `0 0 28px ${rarityColor}55, inset 0 0 24px rgba(0,0,0,0.45)`,
                  }}
                >
                  <div
                    className="pointer-events-none rounded-lg"
                    style={{
                      position: 'absolute',
                      inset: '10px',
                      border: `1px solid ${rarityColor}45`,
                    }}
                  />
                  <div
                    className="w-16 h-16 rounded-full border-2 flex items-center justify-center mb-3 relative"
                    style={{ borderColor: rarityColor, backgroundColor: `${rarityColor}22` }}
                  >
                    <Sparkles className="w-8 h-8" style={{ color: rarityColor }} />
                  </div>
                  <div
                    className="pf-display text-sm tracking-widest uppercase"
                    style={{ color: 'rgba(255, 255, 255, 0.95)' }}
                  >
                    {isHighRarity ? `${rarity} Energy Detected...` : 'Drawing Card...'}
                  </div>
                </div>
              )}

              {/* Card Front (defines natural card height; no overflow-hidden on 3D face itself) */}
              <div
                className="rounded-xl border-2 p-5 bg-[var(--pf-card-alt)] shadow-xl"
                style={{
                  position: 'relative',
                  minHeight: '210px',
                  backfaceVisibility: 'hidden',
                  WebkitBackfaceVisibility: 'hidden',
                  transform: !immediateReveal ? 'rotateY(180deg)' : 'none',
                  borderColor: rarityColor,
                  boxShadow: showFlipped ? `0 8px 30px ${rarityColor}30` : undefined,
                }}
              >
                {/* Inner clipped layer for rarity accent bar & holo sheen */}
                <div
                  className="rounded-[10px] pointer-events-none"
                  style={{
                    position: 'absolute',
                    inset: 0,
                    overflow: 'hidden',
                  }}
                >
                  <div
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      right: 0,
                      height: '4px',
                      backgroundColor: rarityColor,
                    }}
                  />
                  {burstPhase !== 'idle' && isHolo && (
                    <div
                      style={{
                        position: 'absolute',
                        top: 0,
                        bottom: 0,
                        left: 0,
                        width: '55%',
                        pointerEvents: 'none',
                        background:
                          'linear-gradient(90deg, transparent 0%, rgba(255, 255, 255, 0.32) 50%, transparent 100%)',
                        transform:
                          burstPhase === 'fly'
                            ? 'translateX(260%) skewX(-20deg)'
                            : 'translateX(-140%) skewX(-20deg)',
                        opacity: burstPhase === 'fly' ? 0 : 0.85,
                        transition:
                          burstPhase === 'fly'
                            ? isHighRarity
                              ? 'transform 1.05s ease-out 0.25s, opacity 1.05s ease-out 0.25s'
                              : 'transform 0.9s ease-out 0.08s, opacity 0.9s ease-out 0.08s'
                            : 'none',
                      }}
                    />
                  )}
                </div>

                <div className="relative flex flex-wrap items-center justify-between gap-2 mb-2.5 pt-1">
                  <span
                    className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-bold uppercase tracking-wider"
                    style={{
                      backgroundColor: `${rarityColor}24`,
                      color: rarity.toLowerCase() === 'common' ? 'var(--pf-text)' : rarityColor,
                      border: `1px solid ${rarityColor}60`,
                    }}
                  >
                    <span>{rarityIcon}</span>
                    <span>{displayCard.rarity}</span>
                  </span>
                  {displayCard.expansion && (
                    <span className="text-[11px] font-semibold px-2 py-0.5 rounded bg-primary-500/15 text-primary-600 dark:text-primary-400">
                      {displayCard.expansion}
                    </span>
                  )}
                </div>

                <h3 className="relative pf-display text-lg sm:text-xl font-bold leading-snug">
                  {displayCard.name}
                </h3>

                <p className="relative text-sm text-[var(--pf-muted)] leading-relaxed mt-2">
                  {renderInlineMarkdown(displayCard.description || '')}
                </p>

                {displayCard.flavorText && (
                  <p className="relative text-xs italic text-[var(--pf-muted)] mt-3 pt-2.5 border-t border-[var(--pf-border)]">
                    &ldquo;{displayCard.flavorText}&rdquo;
                  </p>
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Revealed Stage Content */}
        {stage === 'revealed' && (
          <div className="space-y-3.5 pt-1">
            {activePending ? (
              /* Inline Interactive Selection */
              <div className="space-y-3">
                {activePending.magicianNote && (
                  <div className="rounded-md bg-purple-500/10 border border-purple-500/30 px-3 py-2 text-xs font-medium text-purple-600 dark:text-purple-300">
                    ✨ {activePending.magicianNote}
                  </div>
                )}

                <div className="text-sm font-semibold">{activePending.prompt}</div>

                {activePending.choices.length > 6 && (
                  <div className="relative">
                    <Search className="w-4 h-4 text-[var(--pf-muted)] absolute left-3 top-1/2 -translate-y-1/2" />
                    <input
                      type="text"
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                      placeholder="Filter choices..."
                      className="pf-input w-full pl-9 pr-3 py-1.5 text-sm"
                    />
                  </div>
                )}

                <div className="max-h-56 overflow-y-auto space-y-1.5 pr-1">
                  {filteredChoices.length === 0 ? (
                    <div className="text-xs text-[var(--pf-muted)] text-center py-4">
                      No matching options found.
                    </div>
                  ) : (
                    filteredChoices.map((choice) => {
                      const selected = selectedValue === choice.value;
                      return (
                        <button
                          key={choice.value}
                          type="button"
                          onClick={() => {
                            setSelectedValue(choice.value);
                            setError(null);
                          }}
                          className={`w-full text-left rounded-lg border px-3 py-2.5 transition cursor-pointer flex items-center justify-between gap-2 ${
                            selected
                              ? 'border-primary-500 bg-primary-500/12'
                              : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)] hover:border-primary-500/60'
                          }`}
                        >
                          <div className="min-w-0">
                            <div className="text-sm font-semibold truncate">{choice.label}</div>
                            {choice.sublabel && (
                              <div className="text-xs text-[var(--pf-muted)] line-clamp-2 mt-0.5">
                                {renderInlineMarkdown(choice.sublabel)}
                              </div>
                            )}
                          </div>
                          {choice.rarity && (
                            <span
                              className="shrink-0 text-[10px] font-bold uppercase px-2 py-0.5 rounded"
                              style={{
                                backgroundColor: `${choice.rarityColor || '#95A5A6'}25`,
                                color: choice.rarityColor || 'var(--pf-text)',
                              }}
                            >
                              {choice.rarityIcon} {choice.rarity}
                            </span>
                          )}
                        </button>
                      );
                    })
                  )}
                </div>

                {error && (
                  <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-400">
                    {error}
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={handleForfeit}
                    className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--pf-muted)] hover:text-red-500 transition cursor-pointer disabled:opacity-50"
                  >
                    <Trash2 className="w-3.5 h-3.5" /> Forfeit Card
                  </button>

                  <div className="flex items-center gap-2 ml-auto">
                    {activePending.kind === 'magician_card' && (
                      <button
                        type="button"
                        disabled={submitting}
                        onClick={() => handleResolveSubmit(true)}
                        className="px-3 py-2 rounded-md border border-[var(--pf-border)] text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
                      >
                        Cancel
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={submitting || !selectedValue}
                      onClick={() => handleResolveSubmit(false)}
                      className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-primary-500 hover:bg-primary-600 disabled:opacity-50 text-white text-xs font-semibold transition cursor-pointer"
                    >
                      {submitting && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                      Confirm Selection
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              /* Final Outcome View */
              <div className="space-y-3">
                {finalMessage && (
                  <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-2.5 text-sm leading-relaxed">
                    {renderInlineMarkdown(finalMessage)}
                  </div>
                )}

                {/* Spy Kids 3D Private Intel */}
                {drawData.spyKidsInfo && (
                  <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3.5 space-y-2">
                    <div className="flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-amber-700 dark:text-amber-300">
                      <Eye className="w-4 h-4" /> Top Secret Spy Intel (Private)
                    </div>
                    <div className="grid grid-cols-2 gap-2.5 text-xs">
                      <div className="rounded-md bg-[var(--pf-card)] border border-[var(--pf-border)] p-2.5">
                        <div className="text-[var(--pf-muted)]">Next Guaranteed Epic</div>
                        <div className="font-bold text-sm text-purple-600 dark:text-purple-400 mt-0.5">
                          {drawData.spyKidsInfo.epicText}
                        </div>
                      </div>
                      <div className="rounded-md bg-[var(--pf-card)] border border-[var(--pf-border)] p-2.5">
                        <div className="text-[var(--pf-muted)]">Next Guaranteed Mythic</div>
                        <div className="font-bold text-sm text-amber-600 dark:text-amber-400 mt-0.5">
                          {drawData.spyKidsInfo.mythicText}
                        </div>
                      </div>
                    </div>
                  </div>
                )}

                {/* The High Priestess Private Hand Reveal */}
                {privateReveal && (
                  <div className="rounded-lg border border-purple-500/40 bg-purple-500/10 p-3.5 space-y-2">
                    <div className="flex items-center gap-1.5 text-xs font-bold uppercase tracking-wider text-purple-600 dark:text-purple-300">
                      <Eye className="w-4 h-4" /> {privateReveal.title}
                    </div>
                    {privateReveal.empty ? (
                      <div className="text-xs text-[var(--pf-muted)]">
                        {privateReveal.targetUsername}&apos;s hand is empty.
                      </div>
                    ) : (
                      <div className="space-y-1">
                        {privateReveal.items.map((item, idx) => (
                          <div
                            key={idx}
                            className="flex items-center justify-between text-xs bg-[var(--pf-card)] border border-[var(--pf-border)] rounded px-2.5 py-1.5"
                          >
                            <span className="font-medium">
                              {item.name}
                              {item.count > 1 ? ` (x${item.count})` : ''}
                            </span>
                            <span className="text-[10px] uppercase font-bold text-[var(--pf-muted)]">
                              {item.rarity}
                            </span>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {/* Rick Roll link (Discord Activity safe) */}
                {drawData.rickRollUrl && (
                  <button
                    type="button"
                    onClick={() => openExternalUrl(drawData.rickRollUrl!)}
                    className="w-full inline-flex items-center justify-center gap-2 rounded-md border border-primary-500/40 bg-primary-500/10 hover:bg-primary-500/20 px-3 py-2 text-xs font-semibold text-primary-600 dark:text-primary-400 transition cursor-pointer"
                  >
                    <ExternalLink className="w-3.5 h-3.5" /> Claim Your Mystery Prize
                  </button>
                )}

                {/* Metrics Row */}
                <div className="flex flex-wrap gap-2 text-xs">
                  <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-mono">
                    <Coins className="w-3.5 h-3.5 text-primary-500" />
                    {isStore ? 'Cost' : 'Draw Cost'}:{' '}
                    {drawData.drawCost === 0 ? 'FREE' : `-${formatPts(drawData.drawCost)} pts`}
                  </span>
                  {finalPointsDelta !== 0 && (
                    <span
                      className={`px-2.5 py-1 rounded-md font-mono font-semibold ${
                        finalPointsDelta > 0
                          ? 'bg-green-100 dark:bg-pf-win/20 text-green-800 dark:text-green-400'
                          : 'bg-red-100/80 dark:bg-pf-loss/15 text-red-800 dark:text-red-400'
                      }`}
                    >
                      Effect: {finalPointsDelta > 0 ? `+${formatPts(finalPointsDelta)}` : formatPts(finalPointsDelta)} pts
                    </span>
                  )}
                  {finalPoolDelta !== 0 && (
                    <span className="px-2.5 py-1 rounded-md bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-mono">
                      Pool: {finalPoolDelta > 0 ? `+${formatPts(finalPoolDelta)}` : formatPts(finalPoolDelta)} pts
                    </span>
                  )}
                  <span className="px-2.5 py-1 rounded-md bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-mono">
                    Balance: {formatPts(finalUserPoints)} pts • Pool: {formatPts(finalPool)} pts
                  </span>
                </div>

                {(drawData.donorName || drawData.bagmanCut > 0) && (
                  <div className="text-[11px] text-[var(--pf-muted)] space-y-0.5">
                    {drawData.donorName && (
                      <div>✨ Paid for by generous donation from {drawData.donorName}!</div>
                    )}
                    {drawData.bagmanCut > 0 && (
                      <div>🥃 Bagman&apos;s Cut diverted {formatPts(drawData.bagmanCut)} pts.</div>
                    )}
                  </div>
                )}

                {finalWarning && (
                  <div className="rounded-md bg-amber-500/10 border border-amber-500/30 px-3 py-2 text-xs text-amber-800 dark:text-amber-300 flex items-start gap-2">
                    <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                    <span>{finalWarning}</span>
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
                  {!isStore && onDrawAgain && nextDrawStatus?.canDraw && (
                    <button
                      type="button"
                      onClick={() => onDrawAgain(nextDrawStatus)}
                      className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md border border-primary-500/60 text-primary-600 dark:text-primary-400 hover:bg-primary-500/10 text-xs font-semibold transition cursor-pointer"
                    >
                      <Sparkles className="w-3.5 h-3.5" />
                      Draw Again ({nextDrawStatus.nextCost === 0 ? 'FREE!' : `${formatPts(nextDrawStatus.nextCost)} pts`})
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={onClose}
                    className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-primary-500 hover:bg-primary-600 text-white text-xs font-semibold transition cursor-pointer"
                  >
                    <CheckCircle2 className="w-3.5 h-3.5" /> Done
                  </button>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
