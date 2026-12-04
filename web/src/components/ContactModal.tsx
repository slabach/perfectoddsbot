import React, { useEffect, useState } from 'react';
import { Check, CheckCircle2, Copy, Loader2, Mail, Send, X } from 'lucide-react';
import { apiFetch } from '../api';
import { resolveImageUrl } from '../discordActivity';
import { ContactCategory, MutualGuild, UserProfile } from '../types';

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
}

export const ContactModal: React.FC<Props> = ({
  open,
  onClose,
  user,
  guilds = [],
  defaultGuildId,
  defaultGuildName,
}) => {
  const [category, setCategory] = useState<ContactCategory>('support');
  const [subject, setSubject] = useState('');
  const [message, setMessage] = useState('');
  const [contactName, setContactName] = useState('');
  const [contactEmail, setContactEmail] = useState('');
  const [selectedGuildId, setSelectedGuildId] = useState('');
  const [website, setWebsite] = useState(''); // hidden honeypot
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submittedId, setSubmittedId] = useState<number | null>(null);
  const [copiedEmail, setCopiedEmail] = useState(false);

  useEffect(() => {
    if (!open) return;
    setSelectedGuildId(defaultGuildId || '');
    setError(null);
    setSubmittedId(null);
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
    setWebsite('');
    setError(null);
    setSubmittedId(null);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    const trimmedSubject = subject.trim();
    const trimmedMessage = message.trim();
    const trimmedEmail = contactEmail.trim();

    if (trimmedSubject.length < 2) {
      setError('Please enter a short subject (at least 2 characters).');
      return;
    }
    if (trimmedMessage.length < 10) {
      setError('Please enter a message with at least 10 characters.');
      return;
    }
    if (!isSignedIn && !trimmedEmail) {
      setError('Please provide your email address so we can reply.');
      return;
    }

    let guildName = '';
    if (selectedGuildId) {
      const matched = guilds.find((g) => g.id === selectedGuildId);
      guildName = matched?.name || (selectedGuildId === defaultGuildId ? defaultGuildName || '' : '');
    }

    setSubmitting(true);
    try {
      const res = await apiFetch<{ ok: boolean; id: number }>('/api/contact', {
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
      setSubmittedId(res.id ?? 0);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed sending message. You can also email ' + SUPPORT_EMAIL);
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
                Contact Us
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
              <h3 className="text-sm font-bold">Message Received!</h3>
              <p className="text-xs text-[var(--pf-muted)] leading-relaxed max-w-sm mx-auto">
                Thanks for reaching out{submittedId > 0 ? ` (Reference #${submittedId})` : ''}. We&apos;ll review your
                message and follow up{isSignedIn ? ' via Discord DM or email' : ' by email'} as soon as possible.
              </p>
            </div>
            <div className="pt-2 flex items-center justify-center gap-2">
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
                className="rounded-md bg-primary-500 hover:bg-primary-600 text-white px-4 py-1.5 text-xs font-semibold transition cursor-pointer"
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

            {error && (
              <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3 py-2 text-xs text-red-800 dark:text-red-300">
                {error}
              </div>
            )}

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
                placeholder="Tell us how we can help..."
                className="pf-input w-full px-3 py-2 text-xs leading-relaxed resize-y"
              />
            </div>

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
                Send Message
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
};
