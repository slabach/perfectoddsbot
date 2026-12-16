import React, { useEffect, useState } from 'react';
import { Download, Expand, Image as ImageIcon, Loader2, X } from 'lucide-react';
import { downloadAuthenticatedFile, fetchAuthenticatedBlobUrl } from '../../api';
import { isDiscordActivity } from '../../discordActivity';
import { TicketAttachmentDTO } from '../../types';
import { formatAttachmentSize } from './AttachmentPicker';

const AuthenticatedThumbnail: React.FC<{
  attachment: TicketAttachmentDTO;
  onOpen: (att: TicketAttachmentDTO, resolvedSrc: string) => void;
}> = ({ attachment, onOpen }) => {
  const inActivity = isDiscordActivity();
  const [blobSrc, setBlobSrc] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!inActivity) {
      setBlobSrc(null);
      return;
    }
    let cancelled = false;
    let createdUrl: string | null = null;
    setFailed(false);

    fetchAuthenticatedBlobUrl(attachment.url)
      .then((url) => {
        if (cancelled) {
          URL.revokeObjectURL(url);
          return;
        }
        createdUrl = url;
        setBlobSrc(url);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });

    return () => {
      cancelled = true;
      if (createdUrl) URL.revokeObjectURL(createdUrl);
    };
  }, [attachment.url, inActivity]);

  const resolvedSrc = inActivity ? blobSrc || '' : attachment.url;

  return (
    <button
      type="button"
      onClick={() => {
        if (resolvedSrc) onOpen(attachment, resolvedSrc);
      }}
      className="group relative rounded-md border border-[var(--pf-border)] bg-[var(--pf-card-alt)] overflow-hidden text-left hover:border-primary-500 transition cursor-pointer"
      title={`View ${attachment.filename} (${formatAttachmentSize(attachment.sizeBytes)})`}
    >
      <div className="w-32 h-24 sm:w-36 sm:h-28 bg-black/20 flex items-center justify-center overflow-hidden">
        {failed ? (
          <div className="text-[11px] text-[var(--pf-muted)] flex flex-col items-center gap-1 p-2 text-center">
            <ImageIcon className="w-4 h-4" />
            <span>Failed to load</span>
          </div>
        ) : !resolvedSrc ? (
          <Loader2 className="w-4 h-4 animate-spin text-primary-500" />
        ) : (
          <img
            src={resolvedSrc}
            alt={attachment.filename}
            loading="lazy"
            className="w-full h-full object-cover group-hover:scale-[1.03] transition-transform"
          />
        )}
      </div>
      <div className="absolute top-1.5 right-1.5 w-6 h-6 rounded-md bg-black/65 text-white opacity-0 group-hover:opacity-100 transition flex items-center justify-center">
        <Expand className="w-3.5 h-3.5" />
      </div>
      <div className="px-2 py-1 text-[10px] leading-tight max-w-[144px]">
        <div className="font-medium truncate">{attachment.filename}</div>
        <div className="text-[var(--pf-muted)]">{formatAttachmentSize(attachment.sizeBytes)}</div>
      </div>
    </button>
  );
};

export const AttachmentGallery: React.FC<{
  attachments?: TicketAttachmentDTO[];
}> = ({ attachments }) => {
  const [lightbox, setLightbox] = useState<{
    att: TicketAttachmentDTO;
    src: string;
  } | null>(null);
  const [downloading, setDownloading] = useState(false);

  useEffect(() => {
    if (!lightbox) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setLightbox(null);
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [lightbox]);

  if (!attachments || attachments.length === 0) return null;

  const handleDownload = async (att: TicketAttachmentDTO) => {
    setDownloading(true);
    try {
      const sep = att.url.includes('?') ? '&' : '?';
      await downloadAuthenticatedFile(`${att.url}${sep}download=1`, att.filename);
    } catch {
      // Ignore transient download cancel
    } finally {
      setDownloading(false);
    }
  };

  return (
    <>
      <div className="flex flex-wrap gap-2 pt-2">
        {attachments.map((att) => (
          <AuthenticatedThumbnail
            key={att.id}
            attachment={att}
            onOpen={(a, src) => setLightbox({ att: a, src })}
          />
        ))}
      </div>

      {lightbox && (
        <div
          className="fixed inset-0 z-[70] bg-black/85 backdrop-blur-xs flex flex-col items-center justify-center p-4"
          role="dialog"
          aria-modal="true"
          aria-label={lightbox.att.filename}
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setLightbox(null);
          }}
        >
          <div className="w-full max-w-5xl flex items-center justify-between gap-3 text-white mb-3">
            <div className="min-w-0">
              <div className="text-sm font-semibold truncate">{lightbox.att.filename}</div>
              <div className="text-xs text-white/70">{formatAttachmentSize(lightbox.att.sizeBytes)}</div>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <button
                type="button"
                disabled={downloading}
                onClick={() => void handleDownload(lightbox.att)}
                className="inline-flex items-center gap-1.5 rounded-md bg-white/15 hover:bg-white/25 px-3 py-1.5 text-xs font-semibold transition cursor-pointer disabled:opacity-50"
              >
                {downloading ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Download className="w-3.5 h-3.5" />}
                Download
              </button>
              <button
                type="button"
                onClick={() => setLightbox(null)}
                aria-label="Close image preview"
                className="p-1.5 rounded-md bg-white/15 hover:bg-white/25 transition cursor-pointer"
              >
                <X className="w-5 h-5" />
              </button>
            </div>
          </div>

          <img
            src={lightbox.src}
            alt={lightbox.att.filename}
            className="max-w-full max-h-[82vh] object-contain rounded-lg shadow-2xl border border-white/10"
          />
        </div>
      )}
    </>
  );
};
