import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  ChevronLeft,
  Inbox,
  Loader2,
  Lock,
  Mail,
  MessageSquare,
  Paperclip,
  Plus,
  RefreshCw,
} from 'lucide-react';
import { apiFetch } from '../api';
import { TicketThread, TicketThreadSubmitPayload } from '../components/tickets/TicketThread';
import { useToast } from '../components/Toast';
import {
  TicketDetailDTO,
  TicketReplyDTO,
  UserProfile,
  UserTicketListResponse,
  UserTicketSummary,
} from '../types';

type UserInboxFilter = 'all' | 'open' | 'resolved';

interface Props {
  user?: UserProfile;
  selectedTicketId: number | null;
  refreshSignal?: number;
  onSelectTicketId: (id: number | null) => void;
  onNewTicket: () => void;
  onBack: () => void;
  onUnreadCountChange?: (count: number) => void;
}

function formatRelativeTime(iso?: string | null): string {
  if (!iso) return '';
  const ts = new Date(iso).getTime();
  if (!Number.isFinite(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 10) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDay = Math.floor(diffHr / 24);
  return `${diffDay}d ago`;
}

export const UserInboxPage: React.FC<Props> = ({
  user,
  selectedTicketId,
  refreshSignal = 0,
  onSelectTicketId,
  onNewTicket,
  onBack,
  onUnreadCountChange,
}) => {
  const toast = useToast();
  const [filter, setFilter] = useState<UserInboxFilter>('all');
  const [listData, setListData] = useState<UserTicketListResponse | null>(null);
  const [loadingList, setLoadingList] = useState(true);
  const [detail, setDetail] = useState<TicketDetailDTO | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [sendingReply, setSendingReply] = useState(false);
  const [updatingStatus, setUpdatingStatus] = useState(false);
  const listReqIdRef = useRef(0);
  const detailReqIdRef = useRef(0);

  const loadTickets = useCallback(
    async (nextFilter: UserInboxFilter = filter, silent = false) => {
      const reqId = ++listReqIdRef.current;
      if (!silent) setLoadingList(true);
      try {
        const qs = nextFilter !== 'all' ? `?status=${encodeURIComponent(nextFilter)}` : '';
        const res = await apiFetch<UserTicketListResponse>(`/api/tickets${qs}`);
        if (listReqIdRef.current !== reqId) return;
        setListData(res);
        onUnreadCountChange?.(res.counts.unread);
      } catch (e) {
        if (listReqIdRef.current !== reqId || silent) return;
        toast.error(e instanceof Error ? e.message : 'Failed loading support inbox');
      } finally {
        if (listReqIdRef.current === reqId && !silent) setLoadingList(false);
      }
    },
    [filter, onUnreadCountChange, toast]
  );

  const loadTicketDetail = useCallback(
    async (ticketId: number, silent = false) => {
      const reqId = ++detailReqIdRef.current;
      if (!silent) setLoadingDetail(true);
      try {
        const res = await apiFetch<TicketDetailDTO>(`/api/tickets/${ticketId}`);
        if (detailReqIdRef.current !== reqId) return;
        setDetail(res);
        onUnreadCountChange?.(res.unreadTicketsCount);
        // Keep the list summary in sync (especially clearing userUnread)
        setListData((prev) => {
          if (!prev) return prev;
          return {
            ...prev,
            tickets: prev.tickets.map((t) => (t.id === res.ticket.id ? res.ticket : t)),
            counts: {
              ...prev.counts,
              unread: res.unreadTicketsCount,
            },
          };
        });
      } catch (e) {
        if (detailReqIdRef.current !== reqId || silent) return;
        toast.error(e instanceof Error ? e.message : 'Failed loading ticket');
        onSelectTicketId(null);
      } finally {
        if (detailReqIdRef.current === reqId && !silent) setLoadingDetail(false);
      }
    },
    [onSelectTicketId, onUnreadCountChange, toast]
  );

  useEffect(() => {
    void loadTickets(filter);
  }, [filter, refreshSignal, loadTickets]);

  useEffect(() => {
    if (!selectedTicketId) {
      setDetail(null);
      return;
    }
    void loadTicketDetail(selectedTicketId);
  }, [selectedTicketId, refreshSignal, loadTicketDetail]);

  // 15-second live polling for the actively viewed ticket while browser tab is visible
  useEffect(() => {
    if (!selectedTicketId) return;
    const id = window.setInterval(() => {
      if (document.hidden) return;
      void loadTicketDetail(selectedTicketId, true);
      void loadTickets(filter, true);
    }, 15_000);
    return () => window.clearInterval(id);
  }, [selectedTicketId, filter, loadTicketDetail, loadTickets]);

  const tickets = useMemo(() => listData?.tickets ?? [], [listData]);

  // Auto-select first ticket on desktop if none is selected and tickets exist
  useEffect(() => {
    if (selectedTicketId !== null || tickets.length === 0) return;
    if (typeof window !== 'undefined' && window.innerWidth >= 1024) {
      onSelectTicketId(tickets[0].id);
    }
  }, [selectedTicketId, tickets, onSelectTicketId]);

  const handleSubmitReply = async (payload: TicketThreadSubmitPayload): Promise<boolean> => {
    if (!detail) return false;
    setSendingReply(true);
    try {
      const formData = new FormData();
      formData.append('body', payload.body);
      for (const file of payload.attachments) {
        formData.append('attachments', file);
      }
      const res = await apiFetch<{ ok: boolean; reply: TicketReplyDTO; ticket: UserTicketSummary }>(
        `/api/tickets/${detail.ticket.id}/replies`,
        {
          method: 'POST',
          body: formData,
        }
      );
      setDetail((prev) =>
        prev
          ? {
              ...prev,
              ticket: res.ticket,
              replies: [...prev.replies, res.reply],
            }
          : prev
      );
      void loadTickets(filter, true);
      toast.success('Reply sent to support');
      return true;
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed sending reply');
      return false;
    } finally {
      setSendingReply(false);
    }
  };

  const handleToggleResolve = async () => {
    if (!detail || detail.ticket.locked) return;
    const nextStatus = detail.ticket.status === 'resolved' ? 'open' : 'resolved';
    setUpdatingStatus(true);
    try {
      const res = await apiFetch<{ ok: boolean; ticket: UserTicketSummary }>(
        `/api/tickets/${detail.ticket.id}`,
        {
          method: 'PATCH',
          body: JSON.stringify({ status: nextStatus }),
        }
      );
      setDetail((prev) => (prev ? { ...prev, ticket: res.ticket } : prev));
      void loadTickets(filter, true);
      toast.success(nextStatus === 'resolved' ? 'Ticket marked resolved' : 'Ticket reopened');
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Failed updating ticket status');
    } finally {
      setUpdatingStatus(false);
    }
  };

  const authorLabel = user?.displayName || user?.username || 'You';
  const showDetailOnMobile = selectedTicketId !== null;

  return (
    <main className="flex-1 w-full max-w-[1280px] mx-auto p-4 sm:p-6 space-y-4">
      {/* Top Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={onBack}
            className="inline-flex items-center gap-1 rounded-md border border-[var(--pf-border)] px-2.5 py-1.5 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
          >
            <ChevronLeft className="w-3.5 h-3.5" /> Back
          </button>
          <div className="flex items-center gap-2 min-w-0">
            <div className="w-8 h-8 rounded-lg bg-primary-500/15 border border-primary-500/35 text-primary-500 flex items-center justify-center shrink-0">
              <Mail className="w-4 h-4" />
            </div>
            <div className="min-w-0">
              <h1 className="pf-display text-base sm:text-lg font-bold leading-tight truncate">
                Support Inbox
              </h1>
              <p className="text-xs text-[var(--pf-muted)] truncate">
                Two-way support tickets, screenshots &amp; replies
              </p>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              void loadTickets(filter);
              if (selectedTicketId) void loadTicketDetail(selectedTicketId);
            }}
            disabled={loadingList}
            className="inline-flex items-center gap-1 rounded-md border border-[var(--pf-border)] px-2.5 py-1.5 text-xs font-semibold hover:border-primary-500 transition cursor-pointer disabled:opacity-50"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loadingList ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">Refresh</span>
          </button>
          <button
            type="button"
            onClick={onNewTicket}
            className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-3 py-1.5 text-xs font-semibold transition cursor-pointer"
          >
            <Plus className="w-3.5 h-3.5" /> New Ticket
          </button>
        </div>
      </div>

      {/* Master-Detail Workspace */}
      <div className="grid grid-cols-1 lg:grid-cols-[340px_1fr] gap-4 items-start">
        {/* Ticket List Pane */}
        <section
          className={`pf-card p-3.5 space-y-3 ${showDetailOnMobile ? 'hidden lg:block' : 'block'}`}
        >
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                { key: 'all', label: `All (${listData?.counts.total ?? 0})` },
                { key: 'open', label: `Open (${listData?.counts.open ?? 0})` },
                { key: 'resolved', label: `Resolved (${listData?.counts.resolved ?? 0})` },
              ] as Array<{ key: UserInboxFilter; label: string }>
            ).map((f) => (
              <button
                key={f.key}
                type="button"
                onClick={() => setFilter(f.key)}
                className={`px-2.5 py-1 rounded-md text-xs font-semibold transition cursor-pointer ${
                  filter === f.key
                    ? 'bg-primary-500 text-white'
                    : 'border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                }`}
              >
                {f.label}
              </button>
            ))}
          </div>

          {loadingList && !listData ? (
            <div className="py-10 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading tickets...
            </div>
          ) : tickets.length === 0 ? (
            <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] p-6 text-center space-y-3">
              <Inbox className="w-8 h-8 text-[var(--pf-muted)] mx-auto opacity-70" />
              <div className="space-y-1">
                <div className="text-xs font-semibold">
                  {filter === 'all' ? 'No support tickets yet' : `No ${filter} tickets`}
                </div>
                <p className="text-[11px] text-[var(--pf-muted)] leading-relaxed">
                  Need help with a server, bet, or bug? Submit a ticket and attach screenshots anytime.
                </p>
              </div>
              <button
                type="button"
                onClick={onNewTicket}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-3.5 py-1.5 text-xs font-semibold transition cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" /> Submit a Support Ticket
              </button>
            </div>
          ) : (
            <div className="space-y-2 max-h-[70vh] overflow-y-auto pr-0.5">
              {tickets.map((t) => {
                const isSelected = selectedTicketId === t.id;
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => onSelectTicketId(t.id)}
                    className={`w-full text-left rounded-lg border p-3 space-y-1.5 transition cursor-pointer ${
                      isSelected
                        ? 'border-primary-500 bg-primary-500/10'
                        : t.userUnread
                        ? 'border-primary-500/60 bg-primary-500/[0.04] hover:border-primary-500'
                        : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]/50 hover:border-primary-500/60'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2 text-[11px]">
                      <div className="flex items-center gap-1.5 min-w-0">
                        {t.userUnread && (
                          <span
                            className="w-2 h-2 rounded-full bg-primary-500 shrink-0"
                            title="New reply from Support"
                          />
                        )}
                        <span className="font-mono font-bold text-[var(--pf-muted)]">#{t.id}</span>
                        <span
                          className={`px-1.5 py-0.5 rounded text-[10px] font-bold uppercase ${
                            t.status === 'resolved'
                              ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                              : 'bg-primary-500/15 text-primary-600 dark:text-primary-400'
                          }`}
                        >
                          {t.status === 'resolved' ? 'Resolved' : 'Open'}
                        </span>
                        {t.locked && (
                          <span className="inline-flex items-center gap-0.5 text-[10px] font-semibold text-amber-600 dark:text-amber-400">
                            <Lock className="w-2.5 h-2.5" />
                          </span>
                        )}
                      </div>
                      <span className="text-[10px] text-[var(--pf-muted)] shrink-0">
                        {formatRelativeTime(t.lastMessageAt || t.createdAt)}
                      </span>
                    </div>

                    <div className="text-xs font-bold leading-snug line-clamp-2 break-words">
                      {t.subject}
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-2 text-[10px] text-[var(--pf-muted)]">
                      <span className="uppercase font-semibold">{t.category}</span>
                      <div className="flex items-center gap-2">
                        {t.attachmentCount > 0 && (
                          <span className="inline-flex items-center gap-0.5">
                            <Paperclip className="w-3 h-3" /> {t.attachmentCount}
                          </span>
                        )}
                        <span className="inline-flex items-center gap-0.5">
                          <MessageSquare className="w-3 h-3" /> {t.replyCount}
                        </span>
                      </div>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </section>

        {/* Ticket Thread Detail Pane */}
        <section
          className={`pf-card p-4 sm:p-5 space-y-4 ${showDetailOnMobile ? 'block' : 'hidden lg:block'}`}
        >
          {selectedTicketId === null ? (
            <div className="py-16 text-center space-y-2 text-xs text-[var(--pf-muted)]">
              <Mail className="w-8 h-8 mx-auto opacity-50" />
              <div className="font-semibold text-[var(--pf-text)]">Select a ticket to view the conversation</div>
              <p>Or click &ldquo;New Ticket&rdquo; to contact PerfectOddsBot support.</p>
            </div>
          ) : loadingDetail && (!detail || detail.ticket.id !== selectedTicketId) ? (
            <div className="py-16 text-center text-xs text-[var(--pf-muted)] flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-primary-500" /> Loading ticket #{selectedTicketId}...
            </div>
          ) : detail ? (
            <>
              <div className="flex flex-wrap items-start justify-between gap-3 pb-3 border-b border-[var(--pf-border)]">
                <div className="space-y-1.5 min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                    <button
                      type="button"
                      onClick={() => onSelectTicketId(null)}
                      className="lg:hidden inline-flex items-center gap-1 rounded border border-[var(--pf-border)] px-2 py-0.5 text-[11px] font-semibold mr-1 cursor-pointer"
                    >
                      <ChevronLeft className="w-3 h-3" /> Tickets
                    </button>
                    <span className="font-mono font-bold text-[var(--pf-muted)]">#{detail.ticket.id}</span>
                    <span
                      className={`px-1.5 py-0.5 rounded text-[10px] font-bold uppercase ${
                        detail.ticket.status === 'resolved'
                          ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                          : 'bg-primary-500/15 text-primary-600 dark:text-primary-400'
                      }`}
                    >
                      {detail.ticket.status === 'resolved' ? 'Resolved' : 'Open'}
                    </span>
                    <span className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[10px] font-semibold uppercase text-[var(--pf-muted)]">
                      {detail.ticket.category}
                    </span>
                    {detail.ticket.guildName && (
                      <span className="px-2 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] font-semibold">
                        {detail.ticket.guildName}
                      </span>
                    )}
                    {detail.ticket.locked && (
                      <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300 text-[10px] font-bold uppercase">
                        <Lock className="w-3 h-3" /> Locked
                      </span>
                    )}
                  </div>
                  <h2 className="text-base font-bold leading-snug break-words">{detail.ticket.subject}</h2>
                </div>

                {!detail.ticket.locked && (
                  <button
                    type="button"
                    disabled={updatingStatus}
                    onClick={() => void handleToggleResolve()}
                    className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-50 shrink-0 ${
                      detail.ticket.status === 'resolved'
                        ? 'border border-[var(--pf-border)] hover:border-primary-500'
                        : 'border border-emerald-500/40 text-emerald-700 dark:text-emerald-400 hover:bg-emerald-500/15'
                    }`}
                  >
                    {updatingStatus ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <CheckCircle2 className="w-3.5 h-3.5" />
                    )}
                    {detail.ticket.status === 'resolved' ? 'Reopen Ticket' : 'Mark Resolved'}
                  </button>
                )}
              </div>

              <TicketThread
                ticketId={detail.ticket.id}
                initialAuthorName={authorLabel}
                initialBody={detail.ticket.message}
                initialCreatedAt={detail.ticket.createdAt}
                initialAttachments={detail.attachments}
                replies={detail.replies}
                status={detail.ticket.status}
                locked={detail.ticket.locked}
                mode="user"
                sending={sendingReply}
                onSubmitReply={handleSubmitReply}
              />
            </>
          ) : null}
        </section>
      </div>
    </main>
  );
};
