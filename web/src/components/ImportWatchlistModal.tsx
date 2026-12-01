import React, { useEffect, useState } from 'react';
import { FileJson, Upload, X } from 'lucide-react';
import { apiFetch } from '../api';
import { WatchlistList } from '../types';

export interface ImportResult {
  listId: number;
  listName: string;
  imported: number;
  skipped: number;
  unresolvedUsers: number;
}

interface Props {
  guildId: string;
  lists?: WatchlistList[];
  defaultListId?: number;
  onClose: () => void;
  onImported: (result: ImportResult) => void;
}

export const ImportWatchlistModal: React.FC<Props> = ({
  guildId,
  lists: providedLists,
  defaultListId,
  onClose,
  onImported,
}) => {
  const [lists, setLists] = useState<WatchlistList[]>(providedLists || []);
  const [targetListId, setTargetListId] = useState<number>(defaultListId || 0);
  const [rawJson, setRawJson] = useState('');
  const [fileName, setFileName] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (providedLists && providedLists.length > 0) {
      setLists(providedLists);
      if (targetListId === 0) {
        const def = providedLists.find((l) => l.IsDefault) || providedLists[0];
        setTargetListId(def.ID);
      }
      return;
    }
    apiFetch<{ lists: WatchlistList[] }>(`/api/guilds/${guildId}/lists`)
      .then((res) => {
        const fetched = res.lists || [];
        setLists(fetched);
        if (fetched.length > 0) {
          const def = fetched.find((l) => l.IsDefault) || fetched[0];
          setTargetListId(def.ID);
        }
      })
      .catch((e: any) => setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [guildId]);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setError(null);
    setFileName(file.name);
    try {
      const text = await file.text();
      setRawJson(text);
    } catch {
      setError('Failed to read selected file.');
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    const trimmed = rawJson.trim();
    if (!trimmed) {
      setError('Upload a JSON file or paste your exported watchlist JSON first.');
      return;
    }

    let parsed: unknown;
    try {
      parsed = JSON.parse(trimmed);
    } catch {
      setError('Invalid JSON syntax. Please make sure you pasted the full JSON export.');
      return;
    }

    setImporting(true);
    try {
      const res = await apiFetch<ImportResult>(`/api/guilds/${guildId}/import`, {
        method: 'POST',
        body: JSON.stringify({
          listId: targetListId,
          payload: parsed,
        }),
      });
      onImported(res);
    } catch (err: any) {
      setError(err.message || 'Import failed');
    } finally {
      setImporting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-3 sm:p-4">
      <form onSubmit={handleSubmit} className="pf-card w-full max-w-xl max-h-[90dvh] overflow-y-auto p-4 sm:p-5 space-y-4">
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="pf-micro text-primary-400">Watchlist Migration</div>
            <h3 className="pf-display text-base font-bold mt-0.5">Import Watchlist JSON</h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close modal"
            className="p-1.5 -mr-1.5 rounded-md cursor-pointer text-[var(--pf-muted)] hover:text-[var(--pf-text)] shrink-0"
          >
            <X className="w-5 h-5" />
          </button>
        </div>

        <p className="text-xs text-[var(--pf-muted)] leading-relaxed">
          Supports full JSON exports from your existing Watchlist bot (<code>watchlist_full_export</code>) as well as PerfectOddsBot backups. Duplicates already in the target list are automatically skipped, and any requester not found in this server will be labeled <strong>User not found</strong> so you can edit and assign them manually.
        </p>

        {error && (
          <div className="rounded-md bg-red-100/80 dark:bg-pf-loss/15 border border-red-400/50 dark:border-pf-loss/40 px-3.5 py-2 text-xs text-red-800 dark:text-red-400">
            {error}
          </div>
        )}

        <div>
          <label className="text-xs font-medium block mb-1">Target Watchlist</label>
          <select
            value={targetListId}
            onChange={(e) => setTargetListId(Number(e.target.value))}
            className="pf-input w-full px-3 py-2 text-sm"
          >
            {lists.length === 0 ? (
              <option value={0}>Default Watchlist</option>
            ) : (
              lists.map((l) => (
                <option key={l.ID} value={l.ID}>
                  {l.Name}
                  {l.IsDefault ? ' (Default)' : ''}
                </option>
              ))
            )}
          </select>
        </div>

        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <label className="text-xs font-medium">Upload Export File or Paste JSON</label>
            <label className="inline-flex items-center gap-1.5 text-xs font-semibold text-primary-400 hover:text-primary-300 cursor-pointer">
              <FileJson className="w-3.5 h-3.5" />
              {fileName ? `Loaded: ${fileName}` : 'Choose .json file'}
              <input type="file" accept=".json,application/json" onChange={handleFileChange} className="hidden" />
            </label>
          </div>
          <textarea
            rows={8}
            value={rawJson}
            onChange={(e) => setRawJson(e.target.value)}
            placeholder='{"type":"watchlist_full_export","watchlist":[...]}'
            className="pf-input w-full px-3 py-2 text-xs font-mono"
          />
        </div>

        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 text-xs rounded-md border border-[var(--pf-border)] hover:border-primary-500 cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={importing}
            className="inline-flex items-center gap-1.5 px-4 py-2 text-xs rounded-md bg-primary-500 hover:bg-primary-600 text-white font-semibold cursor-pointer disabled:opacity-50"
          >
            <Upload className="w-3.5 h-3.5" />
            {importing ? 'Importing...' : 'Import Watchlist'}
          </button>
        </div>
      </form>
    </div>
  );
};
