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
