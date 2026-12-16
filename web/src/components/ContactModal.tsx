import React, { useEffect, useState } from 'react';
import { ArrowRight, Check, CheckCircle2, Copy, Inbox, Loader2, Mail, Send, X } from 'lucide-react';
import { apiFetch } from '../api';
import { resolveImageUrl } from '../discordActivity';
import { ContactCategory, MutualGuild, UserProfile } from '../types';
import { useToast } from './Toast';
import {
  AttachmentPicker,
  extractPastedImages,
  validateAndMergeAttachments,
} from './tickets/AttachmentPicker';

export const SUPPORT_EMAIL = 'admin@perfectfall.com';

const CATEGORIES: Array<{ key: ContactCategory; label: string }> = [
  { key: 'support', label: 'Support' },
  { key: 'bug', label: 'Bug Report' },
  { key: 'feature', label: 'Feature Request' },
  { key: 'billing', label: 'Premium / Billing' },
  { key: 'privacy', label: 'Privacy / Data' },
  { key: 'other', label: 'Other' },
];

interface Props {
  open: boolean;
  onClose: () => void;
  user?: UserProfile;
  guilds?: MutualGuild[];
  defaultGuildId?: string | null;
  defaultGuildName?: string | null;
  onOpenInbox?: () => void;
  onOpenTicket?: (ticketId: number) => void;
  onTicketCreated?: (ticketId: number) => void;
}

export const ContactModal: React.FC<Props> = ({
  open,
  onClose,
  user,
  guilds = [],
  defaultGuildId,
  defaultGuildName,
  onOpenInbox,
  onOpenTicket,
  onTicketCreated,
}) => {
  const toast = useToast();
  const [category, setCategory] = useState<ContactCategory>('support');
  const [subject, setSubject] = useState('');
  const [message, setMessage] = useState('');
  const [contactName, setContactName] = useState('');
  const [contactEmail, setContactEmail] = useState('');
  const [selectedGuildId, setSelectedGuildId] = useState('');
  const [attachments, setAttachments] = useState<File[]>([]);
  const [website, setWebsite] = useState(''); // hidden honeypot
  const [submitting, setSubmitting] = useState(false);
  const [submittedId, setSubmittedId] = useState<number | null>(null);
  const [copiedEmail, setCopiedEmail] = useState(false);

  useEffect(() => {
    if (!open) return;
    setSelectedGuildId(defaultGuildId || '');
    setSubmittedId(null);
    setAttachments([]);
  }, [open, defaultGuildId]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const isSignedIn = Boolean(user);

  const handleCopyEmail = async () => {
    try {
      await navigator.clipboard.writeText(SUPPORT_EMAIL);
      setCopiedEmail(true);
      window.setTimeout(() => setCopiedEmail(false), 2000);
    } catch {
      // Fallback: mailto link is still right beside it
    }
  };

  const resetForm = () => {
    setCategory('support');
    setSubject('');
    setMessage('');
    setContactName('');
    setContactEmail('');
    setAttachments([]);
    setWebsite('');
    setSubmittedId(null);
  };

  const handlePaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    if (!isSignedIn) return;
    const pasted = extractPastedImages(e);
    if (pasted.length === 0) return;
    e.preventDefault();
    setAttachments((prev) => validateAndMergeAttachments(prev, pasted, (msg) => toast.error(msg)));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();

    const trimmedSubject = subject.trim();
    const trimmedMessage = message.trim();
    const trimmedEmail = contactEmail.trim();

    if (trimmedSubject.length < 2) {
      toast.error('Please enter a short subject (at least 2 characters).');
      return;
    }
    if (trimmedMessage.length < 10) {
      toast.error('Please enter a message with at least 10 characters.');
      return;
    }
    if (!isSignedIn && !trimmedEmail) {
      toast.error('Please provide your email address so we can reply.');
      return;
    }

    let guildName = '';
    if (selectedGuildId) {
      const matched = guilds.find((g) => g.id === selectedGuildId);
      guildName = matched?.name || (selectedGuildId === defaultGuildId ? defaultGuildName || '' : '');
    }

    setSubmitting(true);
    try {
      let res: { ok: boolean; id: number; ticketUrl?: string };
      if (isSignedIn) {
        const formData = new FormData();
        formData.append('category', category);
        formData.append('subject', trimmedSubject);
        formData.append('message', trimmedMessage);
        formData.append('contactName', contactName.trim());
        formData.append('contactEmail', trimmedEmail);
        formData.append('guildId', selectedGuildId);
        formData.append('guildName', guildName);
        formData.append('website', website);
        for (const file of attachments) {
          formData.append('attachments', file);
        }
        res = await apiFetch<{ ok: boolean; id: number; ticketUrl?: string }>('/api/contact', {
          method: 'POST',
          body: formData,
        });
      } else {
        res = await apiFetch<{ ok: boolean; id: number }>('/api/contact', {
          method: 'POST',
          body: JSON.stringify({
            category,
            subject: trimmedSubject,
            message: trimmedMessage,
            contactName: contactName.trim(),
            contactEmail: trimmedEmail,
            guildId: selectedGuildId,
            guildName,
            website,
          }),
        });
      }
      const createdId = res.id ?? 0;
      setSubmittedId(createdId);
      if (createdId > 0) {
        onTicketCreated?.(createdId);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed sending message. You can also email ' + SUPPORT_EMAIL);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-black/65 backdrop-blur-xs flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="contact-modal-title"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="pf-card w-full max-w-lg max-h-[90vh] overflow-y-auto p-5 space-y-4 shadow-2xl">
        {/* Header */}
        <div className="flex items-start justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <div className="w-9 h-9 rounded-lg bg-primary-500/15 border border-primary-500/35 text-primary-500 flex items-center justify-center shrink-0">
              <Mail className="w-4 h-4" />
            </div>
            <div>
              <div className="pf-micro text-primary-500 dark:text-primary-400">Support &amp; Feedback</div>
              <h2 id="contact-modal-title" className="pf-display text-base font-bold leading-tight">
                {isSignedIn ? 'Open Support Ticket' : 'Contact Us'}
              </h2>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-md hover:bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)] transition cursor-pointer"
            aria-label="Close contact dialog"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Shortcut to User Support Inbox (signed in) OR Sign-in Callout (signed out) */}
        {isSignedIn && onOpenInbox ? (
          <div className="rounded-lg border border-primary-500/30 bg-primary-500/[0.06] px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs">
            <span className="text-[var(--pf-muted)]">
              Looking for an existing conversation or reply?
            </span>
            <button
              type="button"
              onClick={() => {
                onClose();
                onOpenInbox();
              }}
              className="inline-flex items-center gap-1 font-semibold text-primary-600 dark:text-primary-400 hover:underline shrink-0 cursor-pointer"
            >
              <Inbox className="w-3.5 h-3.5" /> View My Tickets <ArrowRight className="w-3 h-3" />
            </button>
          </div>
        ) : !isSignedIn ? (
          <div className="rounded-lg border border-primary-500/30 bg-primary-500/[0.06] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="text-[var(--pf-muted)]">
              Sign in with Discord to attach screenshots and track two-way replies in your Support Inbox.
            </span>
            <a
              href="/auth/discord/login"
              className="font-semibold text-primary-600 dark:text-primary-400 hover:underline shrink-0"
            >
              Sign in
            </a>
          </div>
        ) : null}

        {/* Direct Email Callout */}
        <div className="rounded-lg border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="min-w-0">
            <span className="text-[var(--pf-muted)]">Prefer email? Reach us at </span>
            <a
              href={`mailto:${SUPPORT_EMAIL}`}
              className="font-semibold text-primary-600 dark:text-primary-400 hover:underline break-all"
            >
              {SUPPORT_EMAIL}
            </a>
          </div>
          <button
            type="button"
            onClick={() => void handleCopyEmail()}
            className="inline-flex items-center gap-1 rounded border border-[var(--pf-border)] bg-[var(--pf-card)] hover:border-primary-500 px-2 py-1 text-[11px] font-semibold transition cursor-pointer shrink-0"
          >
            {copiedEmail ? (
              <>
                <Check className="w-3 h-3 text-emerald-500" /> Copied
              </>
            ) : (
              <>
                <Copy className="w-3 h-3" /> Copy
              </>
            )}
          </button>
        </div>

        {submittedId !== null ? (
          <div className="py-5 text-center space-y-3">
            <div className="w-12 h-12 rounded-full bg-emerald-500/15 text-emerald-500 flex items-center justify-center mx-auto">
              <CheckCircle2 className="w-6 h-6" />
            </div>
            <div className="space-y-1">
              <h3 className="text-sm font-bold">
                {submittedId > 0 ? `Ticket #${submittedId} Created!` : 'Message Received!'}
              </h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed max-w-sm mx-auto">
                {isSignedIn
                  ? 'Your ticket is now open in your Support Inbox. If your Discord DMs are open, we also sent a confirmation link there. Reply or add screenshots anytime inside the portal.'
                  : 'Thanks for reaching out. We’ll review your message and follow up by email as soon as possible.'}
              </p>
            </div>
            <div className="pt-2 flex flex-wrap items-center justify-center gap-2">
              {isSignedIn && submittedId > 0 && onOpenTicket && (
                <button
                  type="button"
                  onClick={() => {
                    const id = submittedId;
                    onClose();
                    onOpenTicket(id);
                  }}
                  className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-1.5 text-xs font-semibold transition cursor-pointer"
                >
                  <Inbox className="w-3.5 h-3.5" /> Open Ticket #{submittedId}
                </button>
              )}
              <button
                type="button"
                onClick={resetForm}
                className="rounded-md border border-[var(--pf-border)] px-3.5 py-1.5 text-xs font-semibold hover:border-primary-500 transition cursor-pointer"
              >
                Send Another
              </button>
              <button
                type="button"
                onClick={onClose}
                className={`rounded-md px-4 py-1.5 text-xs font-semibold transition cursor-pointer ${
                  isSignedIn && submittedId > 0 && onOpenTicket
                    ? 'border border-[var(--pf-border)] hover:bg-[var(--pf-card-alt)]'
                    : 'bg-primary-500 hover:bg-primary-600 text-white'
                }`}
              >
                Done
              </button>
            </div>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="space-y-3.5">
            {/* Hidden honeypot field to catch automated spam bots */}
            <input
              type="text"
              name="website"
              value={website}
              onChange={(e) => setWebsite(e.target.value)}
              tabIndex={-1}
              autoComplete="off"
              aria-hidden="true"
              className="hidden"
            />

            {/* Category Pills */}
            <div className="space-y-1.5">
              <label className="block text-xs font-semibold">Topic</label>
              <div className="flex flex-wrap gap-1.5">
                {CATEGORIES.map((c) => (
                  <button
                    key={c.key}
                    type="button"
                    onClick={() => setCategory(c.key)}
                    className={`px-2.5 py-1 rounded-md text-xs font-semibold transition cursor-pointer ${
                      category === c.key
                        ? 'bg-primary-500 text-white'
                        : 'border border-[var(--pf-border)] bg-[var(--pf-card-alt)] text-[var(--pf-muted)] hover:text-[var(--pf-text)]'
                    }`}
                  >
                    {c.label}
                  </button>
                ))}
              </div>
            </div>

            {/* Identity / Contact Info */}
            {isSignedIn && user ? (
              <div className="space-y-2.5">
                <div className="flex items-center gap-2 rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] px-3 py-2 text-xs">
                  {user.avatarUrl ? (
                    <img src={resolveImageUrl(user.avatarUrl)} alt={user.displayName} className="w-5 h-5 rounded-full object-cover shrink-0" />
                  ) : (
                    <div className="w-5 h-5 rounded-full bg-primary-500/20 text-primary-500 flex items-center justify-center text-[9px] font-bold shrink-0">
                      {user.displayName.slice(0, 2).toUpperCase()}
                    </div>
                  )}
                  <span className="text-[var(--pf-muted)]">Submitting as</span>
                  <span className="font-semibold truncate">{user.displayName}</span>
                  <span className="text-[var(--pf-muted)] truncate">(@{user.username})</span>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  {guilds.length > 0 && (
                    <div>
                      <label className="block text-xs font-semibold mb-1">Related Server (Optional)</label>
                      <select
                        value={selectedGuildId}
                        onChange={(e) => setSelectedGuildId(e.target.value)}
                        className="pf-input w-full min-w-0 px-2.5 py-1.5 text-xs"
                      >
                        <option value="">General / Not server-specific</option>
                        {guilds.map((g) => (
                          <option key={g.id} value={g.id}>
                            {g.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                  <div className={guilds.length > 0 ? '' : 'sm:col-span-2'}>
                    <label className="block text-xs font-semibold mb-1">Reply Email (Optional)</label>
                    <input
                      type="email"
                      maxLength={255}
                      value={contactEmail}
                      onChange={(e) => setContactEmail(e.target.value)}
                      placeholder="you@example.com"
                      className="pf-input w-full px-3 py-1.5 text-xs"
                    />
                  </div>
                </div>
              </div>
            ) : (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <div>
                  <label className="block text-xs font-semibold mb-1">Your Name (Optional)</label>
                  <input
                    type="text"
                    maxLength={128}
                    value={contactName}
                    onChange={(e) => setContactName(e.target.value)}
                    placeholder="Your name or Discord handle"
                    className="pf-input w-full px-3 py-1.5 text-xs"
                  />
                </div>
                <div>
                  <label className="block text-xs font-semibold mb-1">
                    Email Address <span className="text-red-500">*</span>
                  </label>
                  <input
                    type="email"
                    required
                    maxLength={255}
                    value={contactEmail}
                    onChange={(e) => setContactEmail(e.target.value)}
                    placeholder="you@example.com"
                    className="pf-input w-full px-3 py-1.5 text-xs"
                  />
                </div>
              </div>
            )}

            {/* Subject */}
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label className="font-semibold">
                  Subject <span className="text-red-500">*</span>
                </label>
                <span className="text-[11px] font-mono text-[var(--pf-muted)]">{subject.length} / 160</span>
              </div>
              <input
                type="text"
                required
                maxLength={160}
                value={subject}
                onChange={(e) => setSubject(e.target.value)}
                placeholder="Brief summary of your question or issue"
                className="pf-input w-full px-3 py-2 text-xs"
              />
            </div>

            {/* Message */}
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label className="font-semibold">
                  Message <span className="text-red-500">*</span>
                </label>
                <span className="text-[11px] font-mono text-[var(--pf-muted)]">{message.length} / 3000</span>
              </div>
              <textarea
                rows={4}
                required
                maxLength={3000}
                value={message}
                onChange={(e) => setMessage(e.target.value)}
                onPaste={handlePaste}
                placeholder={
                  isSignedIn
                    ? 'Tell us how we can help... (you can also paste screenshots here)'
                    : 'Tell us how we can help...'
                }
                className="pf-input w-full px-3 py-2 text-xs leading-relaxed resize-y"
              />
            </div>

            {/* Screenshots (Signed-in users only) */}
            {isSignedIn && (
              <AttachmentPicker files={attachments} onChange={setAttachments} disabled={submitting} />
            )}

            <div className="pt-2 border-t border-[var(--pf-border)] flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={onClose}
                className="rounded-md border border-[var(--pf-border)] px-3.5 py-2 text-xs font-semibold hover:bg-[var(--pf-card-alt)] cursor-pointer"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="inline-flex items-center gap-1.5 rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-2 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
              >
                {submitting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}
                {isSignedIn ? 'Create Ticket' : 'Send Message'}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
