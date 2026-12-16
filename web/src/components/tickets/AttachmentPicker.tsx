import React, { useEffect, useMemo, useRef, useState } from 'react';
import { ImagePlus, Paperclip, X } from 'lucide-react';
import { useToast } from '../Toast';

export const MAX_TICKET_ATTACHMENTS = 4;
export const MAX_TICKET_ATTACHMENT_BYTES = 5 * 1024 * 1024; // 5 MB

const ALLOWED_IMAGE_MIME_TYPES = new Set([
  'image/png',
  'image/jpeg',
  'image/webp',
  'image/gif',
]);

export function formatAttachmentSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function extractPastedImages(e: React.ClipboardEvent): File[] {
  const items = e.clipboardData?.items;
  if (!items || items.length === 0) return [];
  const files: File[] = [];
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (item.kind === 'file' && ALLOWED_IMAGE_MIME_TYPES.has(item.type.toLowerCase())) {
      const f = item.getAsFile();
      if (f) {
        const ext = item.type.split('/')[1] || 'png';
        const named =
          f.name && f.name !== 'image.png'
            ? f
            : new File([f], `screenshot-${Date.now()}-${i + 1}.${ext === 'jpeg' ? 'jpg' : ext}`, {
                type: f.type,
              });
        files.push(named);
      }
    }
  }
  return files;
}

export function validateAndMergeAttachments(
  existing: File[],
  incoming: File[],
  onError: (msg: string) => void
): File[] {
  if (incoming.length === 0) return existing;
  const next = [...existing];
  for (const file of incoming) {
    if (next.length >= MAX_TICKET_ATTACHMENTS) {
      onError(`You can attach up to ${MAX_TICKET_ATTACHMENTS} screenshots per message.`);
      break;
    }
    const mime = (file.type || '').toLowerCase();
    if (!ALLOWED_IMAGE_MIME_TYPES.has(mime)) {
      onError(`"${file.name}" is not a supported image (PNG, JPG, WebP, or GIF only).`);
      continue;
    }
    if (file.size <= 0) {
      onError(`"${file.name}" is empty.`);
      continue;
    }
    if (file.size > MAX_TICKET_ATTACHMENT_BYTES) {
      onError(`"${file.name}" exceeds the 5 MB screenshot limit.`);
      continue;
    }
    const dup = next.some(
      (f) => f.name === file.name && f.size === file.size && f.lastModified === file.lastModified
    );
    if (!dup) {
      next.push(file);
    }
  }
  return next;
}

interface Props {
  files: File[];
  onChange: (next: File[]) => void;
  disabled?: boolean;
  compact?: boolean;
}

export const AttachmentPicker: React.FC<Props> = ({
  files,
  onChange,
  disabled = false,
  compact = false,
}) => {
  const toast = useToast();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [dragActive, setDragActive] = useState(false);

  const previews = useMemo(
    () =>
      files.map((file, idx) => ({
        key: `${file.name}-${file.size}-${file.lastModified}-${idx}`,
        file,
        url: URL.createObjectURL(file),
      })),
    [files]
  );

  useEffect(() => {
    return () => {
      for (const p of previews) {
        URL.revokeObjectURL(p.url);
      }
    };
  }, [previews]);

  const handleIncoming = (fileList: FileList | File[] | null) => {
    if (!fileList || disabled) return;
    const arr = Array.from(fileList);
    onChange(validateAndMergeAttachments(files, arr, (msg) => toast.error(msg)));
  };

  const removeAt = (idx: number) => {
    onChange(files.filter((_, i) => i !== idx));
  };

  return (
    <div className="space-y-2">
      <input
        ref={inputRef}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/gif"
        multiple
        disabled={disabled}
        className="hidden"
        onChange={(e) => {
          handleIncoming(e.target.files);
          e.target.value = '';
        }}
      />

      {compact ? (
        <div
          onDragOver={(e) => {
            if (disabled) return;
            e.preventDefault();
            setDragActive(true);
          }}
          onDragLeave={() => setDragActive(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragActive(false);
            handleIncoming(e.dataTransfer.files);
          }}
          className={`flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed px-2.5 py-1.5 text-xs transition ${
            dragActive
              ? 'border-primary-500 bg-primary-500/10'
              : 'border-[var(--pf-border)] bg-[var(--pf-card-alt)]/60'
          }`}
        >
          <button
            type="button"
            disabled={disabled || files.length >= MAX_TICKET_ATTACHMENTS}
            onClick={() => inputRef.current?.click()}
            className="inline-flex items-center gap-1.5 font-semibold text-primary-600 dark:text-primary-400 hover:underline cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
          >
            <Paperclip className="w-3.5 h-3.5" />
            Attach Screenshots ({files.length}/{MAX_TICKET_ATTACHMENTS})
          </button>
          <span className="text-[11px] text-[var(--pf-muted)]">
            PNG/JPG/WebP/GIF up to 5 MB • paste or drop
          </span>
        </div>
      ) : (
        <div
          onDragOver={(e) => {
            if (disabled) return;
            e.preventDefault();
            setDragActive(true);
          }}
          onDragLeave={() => setDragActive(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragActive(false);
            handleIncoming(e.dataTransfer.files);
          }}
          onClick={() => {
            if (!disabled && files.length < MAX_TICKET_ATTACHMENTS) {
              inputRef.current?.click();
            }
          }}
          className={`rounded-lg border border-dashed px-3 py-2.5 text-xs transition flex items-center justify-between gap-3 ${
            disabled || files.length >= MAX_TICKET_ATTACHMENTS
              ? 'border-[var(--pf-border)] opacity-60 cursor-not-allowed bg-[var(--pf-card-alt)]/40'
              : dragActive
              ? 'border-primary-500 bg-primary-500/10 cursor-pointer'
              : 'border-[var(--pf-border)] hover:border-primary-500 bg-[var(--pf-card-alt)]/50 cursor-pointer'
          }`}
        >
          <div className="flex items-center gap-2 min-w-0">
            <div className="w-7 h-7 rounded-md bg-primary-500/15 text-primary-500 flex items-center justify-center shrink-0">
              <ImagePlus className="w-3.5 h-3.5" />
            </div>
            <div className="min-w-0">
              <div className="font-semibold truncate">
                Attach screenshots ({files.length}/{MAX_TICKET_ATTACHMENTS})
              </div>
              <div className="text-[11px] text-[var(--pf-muted)] truncate">
                Click, drag &amp; drop, or paste (Cmd/Ctrl+V) • PNG, JPG, WebP, GIF up to 5 MB
              </div>
            </div>
          </div>
          <span className="shrink-0 rounded border border-[var(--pf-border)] bg-[var(--pf-card)] px-2 py-1 text-[11px] font-semibold">
            Browse
          </span>
        </div>
      )}

      {previews.length > 0 && (
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
          {previews.map((p, idx) => (
            <div
              key={p.key}
              className="group relative rounded-md border border-[var(--pf-border)] bg-[var(--pf-card)] overflow-hidden"
            >
              <img
                src={p.url}
                alt={p.file.name}
                className="w-full h-20 object-cover bg-black/20"
              />
              <button
                type="button"
                disabled={disabled}
                onClick={() => removeAt(idx)}
                aria-label={`Remove ${p.file.name}`}
                className="absolute top-1 right-1 w-5 h-5 rounded-full bg-black/75 text-white hover:bg-red-600 flex items-center justify-center transition cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
              <div className="px-1.5 py-1 text-[10px] leading-tight">
                <div className="font-medium truncate" title={p.file.name}>
                  {p.file.name}
                </div>
                <div className="text-[var(--pf-muted)]">{formatAttachmentSize(p.file.size)}</div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
