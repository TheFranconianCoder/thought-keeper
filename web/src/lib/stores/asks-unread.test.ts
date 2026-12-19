import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AskSummary, SavedAsk } from '../api/types';
import { asks } from './asks.svelte';

const originalFetch = globalThis.fetch;

const row = (overrides: Partial<AskSummary> = {}): AskSummary => ({
  id: 'a1',
  title: 'Caching stores results',
  question: 'What is caching?',
  created_at: '2026-12-11T08:00:00Z',
  updated_at: '2026-12-11T08:00:00Z',
  ...overrides,
});

const saved = (overrides: Partial<SavedAsk> = {}): SavedAsk => ({
  ...row(),
  answer: 'Caching stores a computed result.',
  ...overrides,
});

const response = (body: unknown): Response =>
  new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });

afterEach(() => {
  globalThis.fetch = originalFetch;
  asks.items = [];
  asks.recent = [];
  asks.selected = null;
  asks.selectedId = '';
  asks.detailLoading = false;
});

describe('ask unread marks', () => {
  it('marks an unread answer read once the detail was opened', async () => {
    const unread = row({ unread: true });
    asks.items = [unread];
    asks.recent = [unread];
    const calls: { url: string; method: string }[] = [];
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      calls.push({ url, method });
      if (url.endsWith('/read') && method === 'POST') return response(saved({ unread: false }));
      return response(saved({ unread: true }));
    }) as typeof fetch;

    await asks.open('a1');
    await vi.waitFor(() => expect(calls.some((call) => call.method === 'POST')).toBe(true));

    expect(calls).toHaveLength(2);
    expect(calls[1]).toMatchObject({ method: 'POST' });
    expect(calls[1].url).toContain('/asks/a1/read');
    expect(asks.items[0].unread).toBe(false);
    expect(asks.recent[0].unread).toBe(false);
    expect(asks.selected?.unread).toBe(false);
  });

  it('sends no read request when the detail is already read', async () => {
    const read = row({ unread: false });
    asks.items = [read];
    asks.recent = [read];
    const methods: string[] = [];
    globalThis.fetch = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      methods.push(init?.method ?? 'GET');
      return response(saved({ unread: false }));
    }) as typeof fetch;

    await asks.open('a1');

    expect(methods).toEqual(['GET']);
  });

  it('does not send a second read request while the first is in flight', async () => {
    asks.selectedId = 'a1';
    asks.selected = saved({ unread: true });
    let posts = 0;
    let release: (() => void) | undefined;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    globalThis.fetch = vi.fn(async () => {
      posts++;
      await pending;
      return response(saved({ unread: false }));
    }) as typeof fetch;

    const first = asks.markRead('a1');
    const second = asks.markRead('a1');
    expect(posts).toBe(1);
    release?.();
    await Promise.all([first, second]);
    expect(posts).toBe(1);
    expect(asks.selected?.unread).toBe(false);
  });

  it('restores the mark when the read request fails', async () => {
    asks.selectedId = 'a1';
    asks.selected = saved({ unread: true });
    asks.items = [row({ unread: true })];
    globalThis.fetch = vi.fn(async () => new Response('repairing', { status: 503 })) as typeof fetch;

    await asks.markRead('a1');

    expect(asks.selected?.unread).toBe(true);
    expect(asks.items[0].unread).toBe(true);
  });
});
