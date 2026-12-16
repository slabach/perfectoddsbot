import React, { useEffect, useRef, useState } from 'react';
import { Loader2, Lock, MessageSquare, Send, ShieldCheck, User } from 'lucide-react';
import { TicketAttachmentDTO, TicketReplyDTO } from '../../types';
import { AttachmentGallery } from './AttachmentGallery';
import {
  AttachmentPicker,
  extractPastedImages,
  validateAndMergeAttachments,
} from './AttachmentPicker';
import { useToast } from '../Toast';

function formatRelativeTime(iso: string): string {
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

export interface TicketThreadSubmitPayload {
  body: string;
  attachments: File[];
  markResolved?: boolean;
  sendDmNotification?: boolean;
}

interface Props {
  ticketId: number;
  initialAuthorName: string;
  initialBody: string;
  initialCreatedAt: string;
  initialAttachments: TicketAttachmentDTO[];
  replies: TicketReplyDTO[];
  status: string;
  locked: boolean;
  mode: 'user' | 'admin';
  hasDiscordUser?: boolean;
  sending?: boolean;
  onSubmitReply: (payload: TicketThreadSubmitPayload) => Promise<boolean>;
}

export const TicketThread: React.FC<Props> = ({
  ticketId,
  initialAuthorName,
  initialBody,
  initialCreatedAt,
  initialAttachments,
  replies,
  status,
  locked,
  mode,
  hasDiscordUser = false,
  sending = false,
  onSubmitReply,
}) => {
  const toast = useToast();
  const [draft, setDraft] = useState('');
  const [files, setFiles] = useState<File[]>([]);
  const [sendDmPing, setSendDmPing] = useState(true);
  const [markResolved, setMarkResolved] = useState(false);

  const threadEndRef = useRef<HTMLDivElement | null>(null);
  const prevTicketIdRef = useRef<number>(ticketId);
  const prevReplyCountRef = useRef<number>(replies.length);
  const justSubmittedRef = useRef<boolean>(false);

  useEffect(() => {
    if (prevTicketIdRef.current !== ticketId) {
      prevTicketIdRef.current = ticketId;
      prevReplyCountRef.current = replies.length;
      setDraft('');
      setFiles([]);
      setMarkResolved(false);
      setSendDmPing(true);
      return;
    }

    if (replies.length > prevReplyCountRef.current || justSubmittedRef.current) {
      justSubmittedRef.current = false;
      threadEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }
    prevReplyCountRef.current = replies.length;
  }, [ticketId, replies.length]);

  const canSubmit = (draft.trim().length > 0 || files.length > 0) && !sending;
  const userBlockedByLock = mode === 'user' && locked;

  const submitNow = async () => {
    if (!canSubmit || userBlockedByLock) return;
    justSubmittedRef.current = true;
    const ok = await onSubmitReply({
      body: draft.trim(),
      attachments: files,
      markResolved: mode === 'admin' ? markResolved : undefined,
      sendDmNotification: mode === 'admin' ? sendDmPing : undefined,
    });
    if (ok) {
      setDraft('');
      setFiles([]);
      if (mode === 'admin') {
        setMarkResolved(false);
      }
    } else {
      justSubmittedRef.current = false;
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      e.preventDefault();
      void submitNow();
    }
  };

  const handlePaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const pasted = extractPastedImages(e);
    if (pasted.length === 0) return;
    e.preventDefault();
    setFiles((prev) => validateAndMergeAttachments(prev, pasted, (msg) => toast.error(msg)));
  };

  return (
    <div className="space-y-4">
      {/* Conversation Timeline */}
      <div className="space-y-3">
        {/* Initial Ticket Message */}
        <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-3.5 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div className="flex items-center gap-2 min-w-0">
              <div className="w-6 h-6 rounded-full bg-[var(--pf-card-alt)] border border-[var(--pf-border)] flex items-center justify-center shrink-0">
                <User className="w-3.5 h-3.5 text-[var(--pf-muted)]" />
              </div>
              <span className="font-semibold truncate">{initialAuthorName}</span>
              <span className="px-1.5 py-0.5 rounded bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[10px] font-semibold uppercase text-[var(--pf-muted)]">
                Original Ticket
              </span>
            </div>
            <span
              className="text-[11px] text-[var(--pf-muted)] shrink-0"
              title={new Date(initialCreatedAt).toLocaleString()}
            >
              {formatRelativeTime(initialCreatedAt)}
            </span>
          </div>
          <div className="text-xs sm:text-[13px] leading-relaxed whitespace-pre-wrap break-words">
            {initialBody}
          </div>
          <AttachmentGallery attachments={initialAttachments} />
        </div>

        {/* Chronological Replies */}
        {replies.map((rep) => {
          const isSupport = rep.authorRole === 'admin';
          return (
            <div
              key={rep.id}
              className={`rounded-lg border p-3.5 space-y-2 ${
                isSupport
                  ? 'border-primary-500/40 bg-primary-500/[0.04]'
                  : 'border-[var(--pf-border)] bg-[var(--pf-card)]'
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                  <div
                    className={`w-6 h-6 rounded-full flex items-center justify-center shrink-0 ${
                      isSupport
                        ? 'bg-primary-500/20 text-primary-500'
                        : 'bg-[var(--pf-card-alt)] border border-[var(--pf-border)] text-[var(--pf-muted)]'
                    }`}
                  >
                    {isSupport ? <ShieldCheck className="w-3.5 h-3.5" /> : <User className="w-3.5 h-3.5" />}
                  </div>
                  <span className="font-semibold truncate">{rep.authorName}</span>
                  {isSupport && (
                    <span className="px-1.5 py-0.5 rounded bg-primary-500 text-white text-[10px] font-bold uppercase tracking-wide">
                      Support
                    </span>
                  )}
                  {rep.sentViaDm && (
                    <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 text-[10px] font-semibold">
                      <MessageSquare className="w-2.5 h-2.5" /> DM sent
                    </span>
                  )}
                </div>
                <span
                  className="text-[11px] text-[var(--pf-muted)] shrink-0"
                  title={new Date(rep.createdAt).toLocaleString()}
                >
                  {formatRelativeTime(rep.createdAt)}
                </span>
              </div>

              {rep.body && (
                <div className="text-xs sm:text-[13px] leading-relaxed whitespace-pre-wrap break-words">
                  {rep.body}
                </div>
              )}

              <AttachmentGallery attachments={rep.attachments} />
            </div>
          );
        })}

        <div ref={threadEndRef} />
      </div>

      {/* Reply Composer */}
      {userBlockedByLock ? (
        <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-xs text-amber-900 dark:text-amber-200 flex items-center gap-2.5">
          <Lock className="w-4 h-4 shrink-0" />
          <span>
            This ticket has been locked by support and can no longer receive replies. Need more help? Start a new ticket from your Support Inbox.
          </span>
        </div>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void submitNow();
          }}
          className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card)] p-3.5 space-y-3"
        >
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="font-semibold">
              {mode === 'admin' ? 'Reply in Support Portal' : 'Add a Reply'}
            </span>
            <span className="font-mono text-[11px] text-[var(--pf-muted)]">{draft.length} / 3000</span>
          </div>

          {mode === 'user' && status === 'resolved' && (
            <div className="text-[11px] text-[var(--pf-muted)] bg-[var(--pf-card-alt)] border border-[var(--pf-border)] rounded px-2.5 py-1.5">
              This ticket is currently marked resolved. Sending a reply will automatically reopen it for support.
            </div>
          )}

          <textarea
            rows={3}
            maxLength={3000}
            value={draft}
            disabled={sending}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={handleKeyDown}
            onPaste={handlePaste}
            placeholder={
              mode === 'admin'
                ? 'Write your reply (Cmd/Ctrl+Enter to send, paste screenshots directly)...'
                : 'Reply to support (Cmd/Ctrl+Enter to send, paste screenshots directly)...'
            }
            className="pf-input w-full px-3 py-2 text-xs sm:text-[13px] leading-relaxed resize-y"
          />

          <AttachmentPicker files={files} onChange={setFiles} disabled={sending} compact />

          <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
            {mode === 'admin' ? (
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-[var(--pf-muted)]">
                {hasDiscordUser && (
                  <label className="inline-flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={sendDmPing}
                      onChange={(e) => setSendDmPing(e.target.checked)}
                      className="rounded border-[var(--pf-border)] accent-primary-500"
                    />
                    Also notify via Discord DM
                  </label>
                )}
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={markResolved}
                    onChange={(e) => setMarkResolved(e.target.checked)}
                    className="rounded border-[var(--pf-border)] accent-primary-500"
                  />
                  Mark resolved after sending
                </label>
              </div>
            ) : (
              <span className="text-[11px] text-[var(--pf-muted)]">
                Support will be notified right away.
              </span>
            )}

            <button
              type="submit"
              disabled={!canSubmit}
              className="ml-auto inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
            >
              {sending ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}
              Send Reply
            </button>
          </div>
        </form>
      )}
    </div>
  );
};
