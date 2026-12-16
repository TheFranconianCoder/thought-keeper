/** Formatting helpers shared by every view. No domain logic lives here. */
import { i18n, t, tn } from './i18n/index.svelte';

let sizeFormat: { locale: string; format: Intl.NumberFormat } | undefined;

/** fmtSize keeps one decimal but writes it the way the interface language does: 1.5 in English,
 *  1,5 in German. */
function fmtSize(value: number): string {
  if (sizeFormat?.locale !== i18n.locale) {
    sizeFormat = {
      locale: i18n.locale,
      format: new Intl.NumberFormat(i18n.locale, {
        minimumFractionDigits: 1,
        maximumFractionDigits: 1,
      }),
    };
  }
  return sizeFormat.format.format(value);
}

export function fmtBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${fmtSize(bytes / 1024)} KiB`;
  if (bytes < 1024 * 1024 * 1024) return `${fmtSize(bytes / (1024 * 1024))} MiB`;
  return `${fmtSize(bytes / (1024 * 1024 * 1024))} GiB`;
}

export function relTime(iso?: string, now = Date.now()): string {
  if (!iso) return '';
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return iso;
  const seconds = Math.max(0, Math.round((now - then) / 1000));
  if (seconds < 45) return t('format.justNow');
  if (seconds < 3600) return t('format.minutesAgo', { count: Math.round(seconds / 60) });
  if (seconds < 86_400) return t('format.hoursAgo', { count: Math.round(seconds / 3600) });
  if (seconds < 2_592_000) return tn('format.daysAgo', Math.round(seconds / 86_400));
  return new Date(then).toLocaleDateString(i18n.locale, { day: '2-digit', month: 'short', year: 'numeric' });
}

export function elapsed(iso: string | undefined, now = Date.now()): string {
  if (!iso) return '';
  const started = Date.parse(iso);
  if (Number.isNaN(started)) return '';
  const seconds = Math.max(0, Math.round((now - started) / 1000));
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ${seconds % 60}s`;
  const hours = Math.floor(minutes / 60);
  return `${hours}h ${minutes % 60}m`;
}

/** pubDate is the date a source declares for itself: "27. Okt. 2026" in German, "27 Oct 2026" in
 *  English. The year is always shown — an article from 2019 must not read like one from last week.
 *
 *  A date WITHOUT a time is stored at midnight UTC; rendering it in the reader's zone would show the
 *  previous day west of UTC, so such a value is shown in UTC. A value with a real time is the
 *  publisher's instant and is shown where the reader is. */
export function pubDate(iso?: string): string {
  if (!iso) return '';
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const date = new Date(parsed);
  const dateOnly =
    date.getUTCHours() === 0 && date.getUTCMinutes() === 0 && date.getUTCSeconds() === 0;
  return date.toLocaleDateString(i18n.locale, {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    ...(dateOnly ? { timeZone: 'UTC' } : {}),
  });
}

export function shortDate(iso?: string): string {
  if (!iso) return '';
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  return new Date(parsed).toLocaleDateString(i18n.locale, { day: '2-digit', month: 'short' });
}

export function clockTime(iso?: string): string {
  if (!iso) return '';
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  return new Date(parsed).toLocaleTimeString(i18n.locale, {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  });
}

/** dateTime is an absolute instant with its time: "18 Nov 2026, 09:12" in English. The change
 *  record names the exact moment of the last event, so the relative time alone is not enough. */
export function dateTime(iso?: string): string {
  if (!iso) return '';
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  return new Date(parsed).toLocaleString(i18n.locale, {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function plural(count: number, singular: string, pluralForm = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : pluralForm}`;
}

export function hostOf(url?: string): string {
  if (!url) return '';
  try {
    return new URL(url).host.replace(/^www\./, '');
  } catch {
    return '';
  }
}

/** splitFrontmatter exposes a document's YAML header instead of hiding it.
 *
 *  The header is what a source declares about itself (a URL's address and fetch time, a page's
 *  provenance). A reader that strips it hides exactly the provenance the app exists to preserve.
 */
export function splitFrontmatter(text: string): { front: string; body: string } {
  if (!text.startsWith('---')) return { front: '', body: text };
  const end = text.indexOf('\n---', 3);
  if (end < 0) return { front: '', body: text };
  const front = text
    .slice(3, end)
    .split('\n')
    .map((line) => line.replace(/\s+$/, ''))
    .join('\n')
    .replace(/^\n+/, '')
    .replace(/\n+$/, '');
  return { front, body: text.slice(end + 4).replace(/^\s*\n/, '') };
}

const PRETTY_CAP = 512 * 1024;

/** prettyJson formats JSON that is meant to be read, but never blocks the UI on a huge file. */
export function prettyJson(text: string): string {
  if (text.length > PRETTY_CAP) return text;
  const trimmed = text.trim();
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return text;
  try {
    return `${JSON.stringify(JSON.parse(trimmed), null, 2)}\n`;
  } catch {
    return text;
  }
}

export function isURL(value: string): boolean {
  return /^https?:\/\//i.test(value.trim());
}

/** firstLine keeps a server error readable in a one-line notice. */
export function firstLine(text: string): string {
  return (text.split('\n').find((line) => line.trim()) ?? '').trim();
}

export function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}
