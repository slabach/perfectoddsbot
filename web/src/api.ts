let inMemoryAuthToken: string | null = null;

export function setAuthToken(token: string | null): void {
  inMemoryAuthToken = token && token.trim() ? token.trim() : null;
}

export function getAuthToken(): string | null {
  return inMemoryAuthToken;
}

function buildAuthHeaders(extra?: HeadersInit): Record<string, string> {
  const headers: Record<string, string> = {};
  if (extra) {
    if (extra instanceof Headers) {
      extra.forEach((value, key) => {
        headers[key] = value;
      });
    } else if (Array.isArray(extra)) {
      for (const [key, value] of extra) {
        headers[key] = value;
      }
    } else {
      Object.assign(headers, extra);
    }
  }
  if (inMemoryAuthToken && !headers['Authorization'] && !headers['authorization']) {
    headers['Authorization'] = `Bearer ${inMemoryAuthToken}`;
  }
  return headers;
}

export async function apiFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const { headers: initHeaders, ...restInit } = init || {};
  const isFormData = typeof FormData !== 'undefined' && restInit.body instanceof FormData;
  const headers: Record<string, string> = isFormData
    ? buildAuthHeaders(initHeaders)
    : {
        'Content-Type': 'application/json',
        ...buildAuthHeaders(initHeaders),
      };

  const resp = await fetch(url, {
    credentials: 'include',
    ...restInit,
    headers,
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

export async function downloadAuthenticatedFile(url: string, fallbackFilename: string): Promise<void> {
  const resp = await fetch(url, {
    credentials: 'include',
    headers: buildAuthHeaders(),
  });
  if (!resp.ok) {
    throw new Error(`Download failed (${resp.status})`);
  }
  const blob = await resp.blob();
  const disposition = resp.headers.get('content-disposition') || '';
  const match = disposition.match(/filename="?([^";]+)"?/i);
  const filename = match?.[1] || fallbackFilename;

  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = objectUrl;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
}

export async function fetchAuthenticatedBlobUrl(url: string): Promise<string> {
  const resp = await fetch(url, {
    credentials: 'include',
    headers: buildAuthHeaders(),
  });
  if (!resp.ok) {
    throw new Error(`Failed loading image (${resp.status})`);
  }
  const blob = await resp.blob();
  return URL.createObjectURL(blob);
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
      headers: {
        'Content-Type': 'application/json',
        ...buildAuthHeaders(),
      },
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
