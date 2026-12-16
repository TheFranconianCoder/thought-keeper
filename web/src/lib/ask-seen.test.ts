import { afterEach, describe, expect, it, vi } from 'vitest';

// The store's only API calls are the acknowledgment and the resync read; mock them so the phase
// machine can be exercised without a server.
vi.mock('./api', () => ({
  api: { readerActive: vi.fn(), reader: vi.fn() },
}));

import { api } from './api';
import {
  activateAsks,
  applySharedSeen,
  askSeen,
  isAskNew,
  isNew,
  markAskOpened,
  refreshAskSeen,
  retryAskSeen,
} from './ask-seen.svelte';

const reset = (): void => {
  askSeen.asks = { since: '', seenAt: '', ack: 'idle' };
  askSeen.active = false;
  askSeen.primary = false;
  askSeen.opened = [];
};

describe('isNew', () => {
  it('marks a creation after the baseline', () => {
    expect(isNew('2026-11-07T08:00:01Z', '2026-11-07T08:00:00Z')).toBe(true);
  });

  it('does not mark the baseline itself or anything older', () => {
    expect(isNew('2026-11-07T08:00:00Z', '2026-11-07T08:00:00Z')).toBe(false);
    expect(isNew('2026-11-07T07:59:59Z', '2026-11-07T08:00:00Z')).toBe(false);
  });

  it('marks nothing without a baseline', () => {
    expect(isNew('2026-11-07T08:00:00Z', '')).toBe(false);
    expect(isNew(undefined, '2026-11-07T08:00:00Z')).toBe(false);
  });
});

describe('the answer marks', () => {
  afterEach(reset);

  it('marks an answer newer than the baseline and drops the row when opened', () => {
    askSeen.asks.since = '2026-11-07T08:00:00Z';
    const ask = { id: 'a1', created_at: '2026-11-07T09:00:00Z' };
    expect(isAskNew(ask)).toBe(true);
    markAskOpened(ask.id);
    expect(isAskNew(ask)).toBe(false);
  });

  it('drops only the row the reader opened', () => {
    askSeen.asks.since = '2026-11-07T08:00:00Z';
    const opened = { id: 'a1', created_at: '2026-11-07T09:00:00Z' };
    const other = { id: 'a2', created_at: '2026-11-07T09:00:00Z' };
    markAskOpened(opened.id);
    expect(isAskNew(opened)).toBe(false);
    expect(isAskNew(other)).toBe(true);
  });

  it('marks nothing without a baseline, opened or not', () => {
    const ask = { id: 'a3', created_at: '2026-11-07T09:00:00Z' };
    expect(isAskNew(ask)).toBe(false);
    markAskOpened(ask.id);
    expect(isAskNew(ask)).toBe(false);
  });

  it('ignores an empty id and the same ask twice', () => {
    markAskOpened('a4');
    markAskOpened('a4');
    markAskOpened('');
    expect(askSeen.opened).toEqual(['a4']);
  });
});

describe('the shared watermark', () => {
  afterEach(() => {
    reset();
    vi.clearAllMocks();
  });

  it('clears this window\'s marks when another client moves it', () => {
    askSeen.asks.since = '2026-11-07T07:00:00Z';
    askSeen.asks.seenAt = '2026-11-07T07:00:00Z';
    applySharedSeen('2026-11-07T09:00:00Z');
    expect(askSeen.asks.seenAt).toBe('2026-11-07T09:00:00Z');
    expect(askSeen.asks.since).toBe('2026-11-07T09:00:00Z');
  });

  it('ignores an older frame, so a late arrival cannot re-open what was seen', () => {
    askSeen.asks.since = '2026-11-07T09:00:00Z';
    askSeen.asks.seenAt = '2026-11-07T09:00:00Z';
    applySharedSeen('2026-11-07T08:00:00Z');
    expect(askSeen.asks.since).toBe('2026-11-07T09:00:00Z');
  });

  it('applies the resync and names the baseline as known', async () => {
    vi.mocked(api.reader).mockResolvedValue({ asks_seen_at: '2026-11-07T09:00:00Z' });
    await refreshAskSeen();
    expect(askSeen.asks.seenAt).toBe('2026-11-07T09:00:00Z');
    expect(askSeen.asks.since).toBe('2026-11-07T09:00:00Z');
  });

  it('treats an unacknowledged vault as a known, empty baseline', async () => {
    vi.mocked(api.reader).mockResolvedValue({});
    await refreshAskSeen();
    expect(askSeen.asks.since).toBe('');
  });

  it('resolves even when the server cannot be read, so the front door is not stuck', async () => {
    vi.mocked(api.reader).mockRejectedValue(new Error('offline'));
    await expect(refreshAskSeen()).resolves.toBeUndefined();
  });
});

describe('acknowledging a phase', () => {
  function phase(): void {
    reset();
    askSeen.primary = true;
    askSeen.active = true;
  }

  afterEach(() => {
    reset();
    vi.clearAllMocks();
  });

  it('keeps the previous watermark as its baseline and moves the shared one', async () => {
    phase();
    vi.mocked(api.readerActive).mockResolvedValue({
      since: '2026-11-07T07:00:00Z',
      seen_at: '2026-11-07T09:00:00Z',
    });
    await activateAsks();
    expect(vi.mocked(api.readerActive)).toHaveBeenCalledWith(expect.anything());
    // The rows keep the batch this visit settled for the rest of the phase.
    expect(askSeen.asks.since).toBe('2026-11-07T07:00:00Z');
    expect(askSeen.asks.seenAt).toBe('2026-11-07T09:00:00Z');
    expect(askSeen.asks.ack).toBe('done');
  });

  it('marks nothing on a vault\'s first acknowledgment', async () => {
    phase();
    vi.mocked(api.readerActive).mockResolvedValue({
      seen_at: '2026-11-07T09:00:00Z',
      first: true,
    });
    await activateAsks();
    expect(askSeen.asks.since).toBe('');
    expect(askSeen.asks.seenAt).toBe('2026-11-07T09:00:00Z');
  });

  it('never re-opens a newer watermark another client set while the call was in flight', async () => {
    phase();
    askSeen.asks.since = '2026-11-07T10:00:00Z';
    askSeen.asks.seenAt = '2026-11-07T10:00:00Z';
    vi.mocked(api.readerActive).mockResolvedValue({
      since: '2026-11-07T07:00:00Z',
      seen_at: '2026-11-07T09:00:00Z',
    });
    await activateAsks();
    expect(askSeen.asks.since).toBe('2026-11-07T10:00:00Z');
    expect(askSeen.asks.seenAt).toBe('2026-11-07T10:00:00Z');
  });

  it('keeps the last known baseline when the server cannot acknowledge', async () => {
    phase();
    askSeen.asks.since = '2026-11-07T09:00:00Z';
    askSeen.asks.seenAt = '2026-11-07T09:00:00Z';
    vi.mocked(api.readerActive).mockRejectedValue(new Error('repairing'));
    await activateAsks();
    expect(askSeen.asks.since).toBe('2026-11-07T09:00:00Z');
    expect(askSeen.asks.ack).toBe('failed');
    retryAskSeen();
    expect(askSeen.asks.ack).toBe('idle');
  });

  it('never acknowledges from a duplicate window or twice in one phase', async () => {
    askSeen.active = true;
    askSeen.primary = false;
    await activateAsks();
    expect(vi.mocked(api.readerActive)).not.toHaveBeenCalled();

    askSeen.primary = true;
    askSeen.asks.ack = 'done';
    await activateAsks();
    expect(vi.mocked(api.readerActive)).not.toHaveBeenCalled();
  });
});
