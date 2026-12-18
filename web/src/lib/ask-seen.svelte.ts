import { api } from './api';
import { readSignal } from './read';

/**
 * The reader's Ask seen watermark: ONE instant for the answer batch.
 *
 * The Ask list owns the batch — the finished answers it has not been opened on yet. The Start lens
 * marks its recent rows from it and settles nothing, so its marks and the list's can never disagree.
 * The watermark is ONE per vault, never per client (`.thought-keeper/reader/seen.md`): the first
 * client that opens Ask acknowledges the batch for every client.
 *
 * This module only decides WHEN to acknowledge. It keeps the active phase and the baseline in
 * memory; no client identity and no per-client storage exist.
 *
 * Opening an item is the reader's own answer for that ONE row: its mark drops for the rest of the
 * window, in memory. The shared watermark is untouched.
 *
 * An active phase is a visible window with input in the last 15 minutes. Hiding the window or going
 * idle ends it; the next input starts a new one, which acknowledges again and therefore sees what
 * arrived in between as unseen.
 */

const IDLE_MS = 15 * 60 * 1000;
const ACTIVITY_EVENTS = ['pointerdown', 'keydown', 'wheel', 'touchstart'] as const;

/** Ack is the acknowledgment state inside one active phase. `failed` is retried by a resync. */
type Ack = 'idle' | 'pending' | 'done' | 'failed';

/** Watermark is this window's view of the shared instant: the baseline it marks from and the value
 *  it knows of. `since` is empty when nothing is unseen (a vault's first acknowledgment). */
interface Watermark {
  since: string;
  seenAt: string;
  ack: Ack;
}

const emptyWatermark = (): Watermark => ({ since: '', seenAt: '', ack: 'idle' });

export const askSeen = $state<{
  /** The answer batch: what the Ask list has not been opened on yet. Start's recent rows mark from it. */
  asks: Watermark;
  /** A visible window with recent input is running. */
  active: boolean;
  /** The window won the single-window election. A duplicate window must never acknowledge. */
  primary: boolean;
  /** The asks this window opened, by id: their own mark drops without touching the watermark. */
  opened: string[];
}>({
  asks: emptyWatermark(),
  active: false,
  primary: false,
  opened: [],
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

/** isAskNew is the mark an Ask row shows: the answer was created after the answer batch's baseline
 *  AND this window has not opened it yet. */
export function isAskNew(ask: { id: string; created_at?: string }): boolean {
  if (askSeen.opened.includes(ask.id)) return false;
  return isNew(ask.created_at, askSeen.asks.since);
}

/** markAskOpened drops an answer's own mark for the rest of the window. */
export function markAskOpened(id: string): void {
  if (!id || askSeen.opened.includes(id)) return;
  askSeen.opened.push(id);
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

function resetSlot(): void {
  askSeen.asks.ack = 'idle';
  // Start from the newest watermark we know; the acknowledgment replaces it with the server's
  // previous value, which may be newer if another client acknowledged while this one was away.
  askSeen.asks.since = askSeen.asks.seenAt;
}

function beginPhase(): void {
  if (askSeen.active) return;
  phase++;
  askSeen.active = true;
  resetSlot();
  armIdle();
}

function endPhase(): void {
  if (!askSeen.active) return;
  askSeen.active = false;
  askSeen.asks.ack = 'idle';
  clearIdle();
}

function noteActivity(): void {
  if (!askSeen.active) {
    beginPhase();
    return;
  }
  armIdle();
}

/** initAskSeen wires the presence engine once, before the app renders. */
export function initAskSeen(): void {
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
 * activateAsks acknowledges the answer batch, once per active phase. Only the Ask list calls it,
 * and only when the list is actually rendered: a narrow detail-only view answers for one row.
 */
export async function activateAsks(): Promise<void> {
  const slot = askSeen.asks;
  if (!askSeen.primary || !askSeen.active || slot.ack !== 'idle') return;
  const myPhase = phase;
  slot.ack = 'pending';
  try {
    // A local acknowledgment answers in milliseconds; a stuck connection must not hold the marks on
    // their old baseline forever.
    const result = await api.readerActive(readSignal(10_000));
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
 * applySharedSeen applies a watermark another client acknowledged (an SSE frame or a resync). It
 * only moves forward, and it clears this window's marks for the batch.
 */
export function applySharedSeen(seenAt: string): void {
  if (!seenAt) return;
  const next = Date.parse(seenAt);
  const current = Date.parse(askSeen.asks.seenAt);
  if (!Number.isFinite(next)) return;
  if (Number.isFinite(current) && next <= current) return;
  askSeen.asks.seenAt = seenAt;
  askSeen.asks.since = seenAt;
  askSeen.opened = [];
}

/** refreshAskSeen reads the watermark after a reconnect or a return to the window. It never
 *  acknowledges. */
export async function refreshAskSeen(): Promise<void> {
  try {
    const state = await api.reader(readSignal(10_000));
    applySharedSeen(state.asks_seen_at ?? '');
  } catch {
    /* the stream and the next reads try again */
  }
}

/** retryAskSeen gives a failed acknowledgment another chance, on the next resync. */
export function retryAskSeen(): void {
  if (!askSeen.active) return;
  if (askSeen.asks.ack === 'failed') askSeen.asks.ack = 'idle';
}
