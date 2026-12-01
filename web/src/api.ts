export async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const { headers: initHeaders, ...restInit } = init || {};
  const resp = await fetch(url, {
    credentials: 'include',
    ...restInit,
    headers: {
      'Content-Type': 'application/json',
      ...(initHeaders ?? {}),
    },
  });

  if (resp.status === 204) {
    return {} as T;
  }

  const contentType = resp.headers.get('content-type') || '';
  let data: any = {};
  if (contentType.includes('application/json')) {
    data = await resp.json().catch(() => ({}));
  } else if (!resp.ok) {
    data = await resp.json().catch(() => ({}));
  } else {
    throw new Error('Unexpected non-JSON response from API server');
  }

  if (!resp.ok) {
    throw new Error(data.error || `Request failed (${resp.status})`);
  }
  return data as T;
}

export function trackPortalEvent(payload: {
  kind?: 'view' | 'heartbeat';
  tab?: string;
  guildId?: string | null;
  guildName?: string | null;
}): void {
  try {
    const device = typeof window !== 'undefined' && window.innerWidth < 768 ? 'mobile' : 'desktop';
    void fetch('/api/portal/track', {
      method: 'POST',
      credentials: 'include',
      keepalive: true,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        kind: payload.kind || 'view',
        tab: payload.tab || '',
        guildId: payload.guildId || '',
        guildName: payload.guildName || '',
        device,
      }),
    }).catch(() => {});
  } catch {
    // Telemetry is strictly best-effort and never blocks UI
  }
}
