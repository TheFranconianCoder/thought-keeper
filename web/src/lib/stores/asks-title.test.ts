import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AskSummary } from '../api/types';
import { asks, askDisplayTitle } from './asks.svelte';

const originalFetch = globalThis.fetch;

const row = (overrides: Partial<AskSummary> = {}): AskSummary => ({
  id: 'a1',
  question: 'What is caching?',
  created_at: '2026-12-11T08:00:00Z',
  updated_at: '2026-12-11T08:00:00Z',
  ...overrides,
});

afterEach(() => {
  globalThis.fetch = originalFetch;
  asks.items = [];
  asks.recent = [];
  asks.unseen = null;
  asks.selected = null;
  asks.selectedId = '';
});

describe('ask titles', () => {
  it('prefers the title and falls back to the question', () => {
    expect(askDisplayTitle({ question: 'What is caching?', title: 'Caching stores results' })).toBe(
      'Caching stores results',
    );
    expect(askDisplayTitle({ question: 'What is caching?', title: '  ' })).toBe('What is caching?');
    expect(askDisplayTitle({ question: 'What is caching?' })).toBe('What is caching?');
  });

  it('backfills the title everywhere the ask is shown', async () => {
    const untitled = row();
    asks.items = [untitled];
    asks.recent = [untitled];
    asks.unseen = { count: 1, asks: [untitled] };
    asks.selectedId = 'a1';
    asks.selected = { ...untitled, answer: 'Caching stores a computed result.' };
    globalThis.fetch = vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            ...untitled,
            title: 'Caching stores computed results',
            answer: 'Caching stores a computed result.',
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
    ) as typeof fetch;

    await asks.ensureTitle('a1');

    expect(asks.items[0].title).toBe('Caching stores computed results');
    expect(asks.recent[0].title).toBe('Caching stores computed results');
    expect(asks.unseen?.asks[0].title).toBe('Caching stores computed results');
    expect(asks.selected?.title).toBe('Caching stores computed results');
    expect(askDisplayTitle(asks.items[0])).toBe('Caching stores computed results');
    expect(vi.mocked(globalThis.fetch)).toHaveBeenCalledTimes(1);
  });

  it('loads at most the latest eight asks for the Start list', async () => {
    const rows = Array.from({ length: 10 }, (_, index) => row({ id: `a${index}` }));
    let requested = '';
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
      requested = String(input);
      return new Response(JSON.stringify({ asks: rows, count: rows.length }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }) as typeof fetch;

    await asks.loadRecent();

    expect(requested).toContain('limit=8');
    expect(asks.recent).toHaveLength(8);
    expect(asks.recent[0].id).toBe('a0');
  });

  it('keeps the question when the backfill fails and retries on the next open', async () => {
    const untitled = row();
    asks.items = [untitled];
    globalThis.fetch = vi.fn(async () => new Response('boom', { status: 500 })) as typeof fetch;

    await asks.ensureTitle('a1');
    expect(askDisplayTitle(asks.items[0])).toBe('What is caching?');

    globalThis.fetch = vi.fn(
      async () =>
        new Response(JSON.stringify({ ...untitled, title: 'Caching stores results', answer: 'A.' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
    ) as typeof fetch;
    await asks.ensureTitle('a1');
    expect(askDisplayTitle(asks.items[0])).toBe('Caching stores results');
  });
});
