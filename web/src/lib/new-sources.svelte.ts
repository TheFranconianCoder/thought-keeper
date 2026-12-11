import { api } from './api';
import type { ReaderScope } from './api/types';
import { readSignal } from './read';

/**
 * The reader's seen watermarks: ONE instant per batch.
 *
 * The vault keeps two batches. The Sources list owns the source batch — the arrivals and real
 * content changes it has not been opened on yet. The Ask list owns the answer batch — the finished
 * answers it has not been opened on yet. The Start lens summarizes both and settles neither, so its
 * statistics and the lists' marks can never disagree: both mark from these instants. Each watermark
 * is ONE per vault, never per client (`.thought-keeper/reader/seen.md`): the first client that opens
 * a list acknowledges that batch for every client.
 *
 * This module only decides WHEN to acknowledge. It keeps the active phase and the baselines in
 * memory; no client identity and no per-client storage exist.
 *
 * Opening an item is the reader's own answer for that ONE row: its mark drops for the rest of the
 * window, in memory. The shared watermark is untouched.
 *
 * An active phase is a visible window with input in the last 15 minutes. Hiding the window or going
 * idle ends it; the next input starts a new one, which acknowledges again and therefore sees what
 * arrived in between as new.
 */

const IDLE_MS = 15 * 60 * 1000;
const ACTIVITY_EVENTS = ['pointerdown', 'keydown', 'wheel', 'touchstart'] as const;

/** Ack is the acknowledgment state inside one active phase. `failed` is retried by a resync. */
type Ack = 'idle' | 'pending' | 'done' | 'failed';

/** Watermark is this window's view of one shared instant: the baseline it marks from and the value
 *  it knows of. `since` is empty when nothing is unseen (a vault's first acknowledgment). */
interface Watermark {
  since: string;
  seenAt: string;
  ack: Ack;
}

const emptyWatermark = (): Watermark => ({ since: '', seenAt: '', ack: 'idle' });

export const newSources = $state<{
  /** The source batch: what the Sources list has not been opened on yet. Start summarizes it. */
  sources: Watermark;
  /** The answer batch: what the Ask list has not been opened on yet. Start summarizes it too. */
  asks: Watermark;
  /** A visible window with recent input is running. */
  active: boolean;
  /** The window won the single-window election. A duplicate window must never acknowledge. */
  primary: boolean;
  /** The sources this window opened: their own mark is dropped, without touching the watermark. */
  opened: string[];
  /** The asks this window opened, by id: same rule for the answer batch. */
  openedAsks: string[];
  /** The baselines have been read at least once, so the front door can tell "nothing is unseen"
   *  from "not known yet". */
  loaded: boolean;
}>({
  sources: emptyWatermark(),
  asks: emptyWatermark(),
  active: false,
  primary: false,
  opened: [],
  openedAsks: [],
  loaded: false,
});

let phase = 0;
let idleTimer: ReturnType<typeof setTimeout> | undefined;

/** isNew is the one definition of a mark: a creation later than the baseline. */
export function isNew(at: string | undefined, since: string): boolean {
  if (!since || !at) return false;
  const then = Date.parse(at);
  const base = Date.parse(since);
  return Number.isFinite(then) && Number.isFinite(base) && then > base;
}

/** isSourceNew is the mark a row shows: the source arrived after the baseline AND this window has
 *  not opened it yet. */
export function isSourceNew(source: { hash: string; imported_at?: string }): boolean {
  if (newSources.opened.includes(source.hash)) return false;
  return isNew(source.imported_at, newSources.sources.since);
}

/** isSourceUpdated is the mark a row shows for a page whose stored snapshot content was rewritten
 *  since the batch started. It is NOT "new": the source already existed. */
export function isSourceUpdated(source: {
  hash: string;
  imported_at?: string;
  url_changed_at?: string;
}): boolean {
  if (newSources.opened.includes(source.hash)) return false;
  if (!source.url_changed_at) return false;
  if (isSourceNew(source)) return false;
  return isNew(source.url_changed_at, newSources.sources.since);
}

/** isAskNew is the mark an Ask row shows: the answer was created after the answer batch's baseline
 *  AND this window has not opened it yet. */
export function isAskNew(ask: { id: string; created_at?: string }): boolean {
  if (newSources.openedAsks.includes(ask.id)) return false;
  return isNew(ask.created_at, newSources.asks.since);
}

/** markSourceOpened drops a source's own mark for the rest of the window. */
export function markSourceOpened(hash: string): void {
  if (!hash || newSources.opened.includes(hash)) return;
  newSources.opened.push(hash);
}

/** markAskOpened drops an answer's own mark for the rest of the window. */
export function markAskOpened(id: string): void {
  if (!id || newSources.openedAsks.includes(id)) return;
  newSources.openedAsks.push(id);
}

function clearIdle(): void {
  if (idleTimer !== undefined) {
    clearTimeout(idleTimer);
    idleTimer = undefined;
  }
}

function armIdle(): void {
  clearIdle();
  idleTimer = setTimeout(() => endPhase(), IDLE_MS);
}

function resetSlot(slot: Watermark): void {
  slot.ack = 'idle';
  // Start from the newest watermark we know; the acknowledgment replaces it with the server's
  // previous value, which may be newer if another client acknowledged while this one was away.
  slot.since = slot.seenAt;
}

function beginPhase(): void {
  if (newSources.active) return;
  phase++;
  newSources.active = true;
  resetSlot(newSources.sources);
  resetSlot(newSources.asks);
  armIdle();
}

function endPhase(): void {
  if (!newSources.active) return;
  newSources.active = false;
  newSources.sources.ack = 'idle';
  newSources.asks.ack = 'idle';
  clearIdle();
}

function noteActivity(): void {
  if (!newSources.active) {
    beginPhase();
    return;
  }
  armIdle();
}

/** initNewSources wires the presence engine once, before the app renders. */
export function initNewSources(): void {
  if (typeof window === 'undefined' || typeof document === 'undefined') return;
  if (document.visibilityState !== 'hidden') beginPhase();
  for (const event of ACTIVITY_EVENTS) {
    window.addEventListener(event, noteActivity, { passive: true });
  }
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') endPhase();
    else noteActivity();
  });
  window.addEventListener('pagehide', () => {
    if (document.visibilityState === 'visible') endPhase();
  });
  window.addEventListener('pageshow', () => {
    if (document.visibilityState === 'visible') noteActivity();
  });
}

/**
 * activateSources acknowledges the source batch, once per active phase. Only the Sources list calls
 * it: the front door only summarizes.
 */
export async function activateSources(): Promise<void> {
  await activate('sources');
}

/**
 * activateAsks acknowledges the answer batch, once per active phase. Only the Ask list calls it,
 * and only when the list is actually rendered: a narrow detail-only view answers for one row.
 */
export async function activateAsks(): Promise<void> {
  await activate('asks');
}

async function activate(scope: 'sources' | 'asks'): Promise<void> {
  const slot = scope === 'asks' ? newSources.asks : newSources.sources;
  if (!newSources.primary || !newSources.active || slot.ack !== 'idle') return;
  const myPhase = phase;
  slot.ack = 'pending';
  try {
    // A local acknowledgment answers in milliseconds; a stuck connection must not hold the marks on
    // their old baseline forever.
    const result = await api.readerActive(scope, readSignal(10_000));
    if (phase !== myPhase) return;
    const seen = result.seen_at ?? '';
    const seenAt = Date.parse(seen);
    const known = Date.parse(slot.seenAt);
    // A newer watermark may have arrived while this call was in flight. A stale response must not
    // re-open marks another client already cleared.
    if (Number.isFinite(known) && Number.isFinite(seenAt) && known > seenAt) {
      slot.since = slot.seenAt;
    } else {
      slot.since = result.first || !result.since ? '' : result.since;
      if (seen) slot.seenAt = seen;
    }
    slot.ack = 'done';
  } catch {
    if (phase === myPhase) {
      slot.since = slot.seenAt;
      slot.ack = 'failed';
    }
  }
}

/**
 * applySharedSeen applies a watermark another client acknowledged (an SSE frame or a resync) to its
 * OWN batch. It only moves forward, and it clears this window's marks for that batch.
 */
export function applySharedSeen(scope: ReaderScope | string, seenAt: string): void {
  if (!seenAt) return;
  const slot = scope === 'asks' ? newSources.asks : scope === 'sources' ? newSources.sources : null;
  if (!slot) return;
  const next = Date.parse(seenAt);
  const current = Date.parse(slot.seenAt);
  if (!Number.isFinite(next)) return;
  if (Number.isFinite(current) && next <= current) return;
  slot.seenAt = seenAt;
  slot.since = seenAt;
}

/** refreshNewSources reads both watermarks after a reconnect or a return to the window. It never
 *  acknowledges. */
export async function refreshNewSources(): Promise<void> {
  try {
    const state = await api.reader(readSignal(10_000));
    applySharedSeen('sources', state.sources_seen_at ?? '');
    applySharedSeen('asks', state.asks_seen_at ?? '');
  } catch {
    /* the stream and the next reads try again */
  } finally {
    newSources.loaded = true;
  }
}

/** retryNewSources gives a failed acknowledgment another chance, on the next resync. */
export function retryNewSources(): void {
  if (!newSources.active) return;
  if (newSources.sources.ack === 'failed') newSources.sources.ack = 'idle';
  if (newSources.asks.ack === 'failed') newSources.asks.ack = 'idle';
}
