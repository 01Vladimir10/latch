import { useEffect, useRef, useState } from 'react';
import type { Account } from './api';

export const title = (a: { issuer: string; account: string }) => a.issuer || a.account;
export const subtitle = (a: { issuer: string; account: string }) => (a.issuer ? a.account : '');

/** 123456 → "123 456", 12345678 → "1234 5678" */
export function formatCode(code: string) {
  const half = Math.floor(code.length / 2);
  return `${code.slice(0, half)} ${code.slice(half)}`;
}

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase();

/** Every word must match somewhere; matches at the start of the name go first. */
export function search(accounts: Account[], query: string) {
  const words = fold(query).split(/\s+/).filter(Boolean);
  if (!words.length) return accounts;
  const hits = accounts.filter((a) => {
    const text = fold([a.issuer, a.account, ...a.tags].join(' '));
    return words.every((w) => text.includes(w));
  });
  const starts = (a: Account) => (fold(title(a)).startsWith(words[0]) ? 0 : 1);
  return hits.sort((a, b) => starts(a) - starts(b));
}

const TAG_COLORS = ['blue', 'green', 'orange', 'purple', 'pink', 'yellow', 'red', 'brown', 'gray'];

/** A stable colour per tag name. */
export function tagColor(tag: string) {
  let h = 0x811c9dc5; // FNV-1a
  for (const c of tag.toLowerCase()) h = Math.imul(h ^ c.codePointAt(0)!, 0x01000193) >>> 0;
  return TAG_COLORS[((h ^ (h >>> 15)) >>> 0) % TAG_COLORS.length];
}

export function allTags(accounts: Account[]) {
  const seen = new Map<string, { name: string; count: number }>();
  for (const a of accounts)
    for (const t of a.tags) {
      const entry = seen.get(t.toLowerCase());
      if (entry) entry.count++;
      else seen.set(t.toLowerCase(), { name: t, count: 1 });
    }
  return [...seen.values()].sort((a, b) => a.name.localeCompare(b.name));
}

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });

export function ago(unixSeconds: number) {
  const days = Math.round((unixSeconds * 1000 - Date.now()) / 86_400_000);
  if (days > -30) return relative.format(days, 'day');
  if (days > -365) return relative.format(Math.round(days / 30), 'month');
  return relative.format(Math.round(days / 365), 'year');
}

/** Like ago, but to the minute. */
export function agoExact(unixSeconds: number) {
  const minutes = Math.floor((Date.now() / 1000 - unixSeconds) / 60);
  if (minutes < 1) return 'just now';
  if (minutes < 60) return relative.format(-minutes, 'minute');
  if (minutes < 24 * 60) return relative.format(-Math.floor(minutes / 60), 'hour');
  return ago(unixSeconds);
}

export function formatDate(unixSeconds: number) {
  return new Date(unixSeconds * 1000).toLocaleDateString('en', { dateStyle: 'medium' });
}

/** Current time, updated right after each full second while visible. */
export function useNow() {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    let timer = 0;
    const tick = () => {
      setNow(Date.now());
      timer = window.setTimeout(tick, 1005 - (Date.now() % 1000));
    };
    const onVisible = () => {
      window.clearTimeout(timer);
      if (!document.hidden) tick();
    };
    tick();
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, []);
  return now;
}

/** Always calls the latest version of a handler without re-subscribing. */
export function useWindowEvent<K extends keyof WindowEventMap>(
  type: K,
  handler: (e: WindowEventMap[K]) => void,
) {
  const ref = useRef(handler);
  useEffect(() => {
    ref.current = handler;
  });
  useEffect(() => {
    const listener = (e: WindowEventMap[K]) => ref.current(e);
    window.addEventListener(type, listener);
    return () => window.removeEventListener(type, listener);
  }, [type]);
}

export async function toBase64(blob: Blob) {
  const bytes = new Uint8Array(await blob.arrayBuffer());
  let s = '';
  for (let i = 0; i < bytes.length; i += 0x8000)
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}
