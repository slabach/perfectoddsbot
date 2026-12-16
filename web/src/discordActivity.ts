import type { DiscordSDK } from '@discord/embedded-app-sdk';
import type React from 'react';
import { apiFetch, setAuthToken } from './api';
import type { AuthState } from './types';

interface ActivityConfigResponse {
  clientId: string;
  enabled: boolean;
}

interface ActivityTokenResponse extends AuthState {
  sessionToken: string;
  accessToken: string;
}

export interface ActivityInitResult {
  guildId: string | null;
  channelId: string | null;
  locale: string | null;
  authState: AuthState;
}

const PROXIED_IMAGE_HOSTS = new Set([
  'cdn.discordapp.com',
  'media.discordapp.net',
  'image.tmdb.org',
  'media.themoviedb.org',
  'covers.openlibrary.org',
  'books.google.com',
  'books.googleusercontent.com',
  'm.media-amazon.com',
  'ia.media-imdb.com',
  'images-na.ssl-images-amazon.com',
  'a.espncdn.com',
  'a1.espncdn.com',
]);

let sdkInstance: DiscordSDK | null = null;
let sdkReady = false;
let inFlightInit: Promise<ActivityInitResult> | null = null;

/**
 * Returns true when the app is running inside a Discord Activity iframe.
 */
export function isDiscordActivity(): boolean {
  if (typeof window === 'undefined') return false;
  const host = window.location.hostname.toLowerCase();
  if (host.endsWith('.discordsays.com') || host === 'discordsays.com') {
    return true;
  }
  const params = new URLSearchParams(window.location.search);
  return params.has('frame_id') || params.has('instance_id');
}

/**
 * Returns true when running inside a Discord Activity on iOS/Android mobile,
 * where Discord overlays floating title and Leave pills over the top ~56px.
 */
export function isMobileDiscordActivity(): boolean {
  if (!isDiscordActivity() || typeof window === 'undefined') return false;
  const params = new URLSearchParams(window.location.search);
  const platform = (params.get('platform') || sdkInstance?.platform || '').toLowerCase();
  return platform === 'mobile' || platform === 'ios' || platform === 'android';
}

/**
 * Rewrites allowlisted external image URLs through /api/media-proxy when running
 * inside Discord Activity mode so Discord's external-domain CSP never blocks them.
 * On the regular web dashboard, returns the original URL untouched.
 */
export function resolveImageUrl(url?: string | null): string {
  if (!url) return '';
  if (!isDiscordActivity()) return url;
  try {
    const parsed = new URL(url);
    if (
      (parsed.protocol === 'https:' || parsed.protocol === 'http:') &&
      PROXIED_IMAGE_HOSTS.has(parsed.hostname.toLowerCase())
    ) {
      parsed.protocol = 'https:';
      return `/api/media-proxy?url=${encodeURIComponent(parsed.toString())}`;
    }
  } catch {
    // Relative paths (e.g. /logo.jpg) pass through as-is.
  }
  return url;
}

/**
 * Opens an external URL using Discord's native openExternalLink modal when inside
 * a Discord Activity, or a normal browser tab on the standalone web dashboard.
 */
export function openExternalUrl(url: string): void {
  if (!url) return;
  if (isDiscordActivity() && sdkInstance && sdkReady) {
    void sdkInstance.commands.openExternalLink({ url }).catch(() => {
      window.open(url, '_blank', 'noopener,noreferrer');
    });
    return;
  }
  window.open(url, '_blank', 'noopener,noreferrer');
}

/**
 * Click handler for <a target="_blank"> links so clicks inside a Discord Activity
 * route through Discord's openExternalLink SDK command while normal web clicks work natively.
 */
export function handleExternalLinkClick(e: React.MouseEvent<HTMLAnchorElement>, url?: string): void {
  if (!isDiscordActivity()) return;
  const targetUrl = url || e.currentTarget.href;
  if (!targetUrl) return;
  e.preventDefault();
  openExternalUrl(targetUrl);
}

async function runActivityInit(): Promise<ActivityInitResult> {
  const cfg = await apiFetch<ActivityConfigResponse>('/api/activity/config');
  if (!cfg.enabled || !cfg.clientId) {
    throw new Error('Discord Activity OAuth is not configured on the server.');
  }

  if (!sdkInstance) {
    const { DiscordSDK: DiscordSDKCtor } = await import('@discord/embedded-app-sdk');
    sdkInstance = new DiscordSDKCtor(cfg.clientId);
  }
  if (!sdkReady) {
    await sdkInstance.ready();
    sdkReady = true;
  }

  const { code } = await sdkInstance.commands.authorize({
    client_id: cfg.clientId,
    response_type: 'code',
    state: '',
    prompt: 'none',
    scope: ['identify', 'guilds'],
  });

  const tokenRes = await apiFetch<ActivityTokenResponse>('/api/auth/activity/token', {
    method: 'POST',
    body: JSON.stringify({ code }),
  });

  if (!tokenRes.sessionToken || !tokenRes.accessToken) {
    throw new Error('Server did not return valid Activity session tokens.');
  }

  setAuthToken(tokenRes.sessionToken);

  try {
    await sdkInstance.commands.authenticate({ access_token: tokenRes.accessToken });
  } catch (err) {
    // Keep going if Discord authenticate fails softly after token exchange,
    // though log for diagnostics.
    console.warn('Discord SDK authenticate warning:', err);
  }

  const authState: AuthState = {
    authenticated: tokenRes.authenticated,
    oauthConfigured: tokenRes.oauthConfigured,
    user: tokenRes.user,
    isBotAdmin: tokenRes.isBotAdmin,
    unreadContactCount: tokenRes.unreadContactCount,
    unreadTicketsCount: tokenRes.unreadTicketsCount,
  };

  let activityLocale: string | null = null;
  try {
    const localeRes = await sdkInstance.commands.userSettingsGetLocale();
    if (localeRes && typeof localeRes.locale === 'string' && localeRes.locale.trim()) {
      activityLocale = localeRes.locale.trim();
    }
  } catch {
    const params = new URLSearchParams(window.location.search);
    const paramLocale = params.get('locale');
    if (paramLocale && paramLocale.trim()) {
      activityLocale = paramLocale.trim();
    }
  }

  return {
    guildId: sdkInstance.guildId ?? null,
    channelId: sdkInstance.channelId ?? null,
    locale: activityLocale,
    authState,
  };
}

/**
 * Bootstraps Discord Activity SDK + OAuth2 session. Deduplicates concurrent calls
 * (e.g. React StrictMode double-effect mounts) and resets on error so retries work cleanly.
 */
export function initDiscordActivity(): Promise<ActivityInitResult> {
  if (!inFlightInit) {
    inFlightInit = runActivityInit().catch((err) => {
      inFlightInit = null;
      throw err;
    });
  }
  return inFlightInit;
}
