<script lang="ts">
  import { clearable } from '../../lib/clearable';
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import type { QueueCounts, Source } from '../../lib/api/types';
  import { relTime } from '../../lib/format';
  import { t, tn } from '../../lib/i18n/index.svelte';
  import { openAdd } from '../../lib/overlays';
  import { askPath, navigate, router, sourcePath } from '../../lib/router.svelte';
  import { pipelineLabel } from '../../lib/source-state';
  import { askSeen } from '../../lib/ask-seen.svelte';
  import { asks, askDisplayTitle } from '../../lib/stores/asks.svelte';
  import { automations } from '../../lib/stores/automations.svelte';
  import { interests } from '../../lib/stores/interests.svelte';
  import { sourceWindow } from '../../lib/stores/source-window.svelte';
  import { system } from '../../lib/stores/system.svelte';
  import { tooltip } from '../../lib/tooltip.svelte';
  import Icon from '../ui/Icon.svelte';

  let question = $state('');
  // The queue is a LINE, not a card: the oldest entry and its numbers say everything the door owes
  // it.
  let readLaterOldest = $state<Source | null>(null);
  let readLaterCount = $state(0);
  let readLaterQueue = $state<QueueCounts | null>(null);
  let readLaterLoaded = $state(false);

  const status = $derived(system.status);
  const recentAsks = $derived(asks.recent.slice(0, 8));
  // The answer batch the Ask list has not been opened on yet. It is a summary: Start settles
  // nothing, and the card is absent when nothing is unseen.
  const askBatch = $derived(asks.unseen);
  const showAskCard = $derived((askBatch?.count ?? 0) > 0);
  const failedAutomations = $derived(
    automations.items.filter((item) => item.enabled && item.last_status === 'failed'),
  );

  // The rules BEHIND the queue, by name and with their share: that is what makes the line say WHY
  // it is long. A slug whose rule was deleted is dropped, exactly as a queue row drops its label.
  const readLaterRules = $derived(
    (readLaterQueue?.interests ?? [])
      .filter((share) => !!interests.bySlug(share.slug))
      .map((share) => ({ slug: share.slug, name: interests.nameOf(share.slug), count: share.count })),
  );

  // What the application is doing RIGHT NOW. The front door is the one place a reader looks to
  // see whether a run is alive, so the pipeline speaks here instead of only in the top bar.
  const live = $derived(pipelineLabel(system.pipeline));

  const needs = $derived.by(() => {
    const index = status?.index;
    if (!index) return [];
    const items: { key: string; text: string; path: string; tooltip?: string }[] = [];
    if (index.failed > 0) {
      items.push({ key: 'failed', text: tn('home.needsFailed', index.failed), path: '#/attention' });
    }
    if (index.findings > 0) {
      items.push({ key: 'findings', text: tn('home.needsFindings', index.findings), path: '#/attention' });
    }
    if (index.unclustered > 0) {
      items.push({ key: 'unclustered', text: tn('home.needsUnclustered', index.unclustered), path: '#/status' });
    }
    if (failedAutomations.length > 0) {
      // Name the failing rule and carry its reason: the reader learns WHY it failed on Start itself,
      // without opening the manager. `last_error` rides the tooltip, as the manager's error line does.
      const first = failedAutomations[0];
      items.push({
        key: 'automation',
        text: tn('home.needsAutomation', failedAutomations.length, { name: first.name }),
        path: '#/ask?automations=1',
        tooltip: first.last_error || '',
      });
    }
    return items;
  });

  // The vault in one line: the head says how much knowledge there is, not what the app is for.
  const pulse = $derived.by(() => {
    const index = status?.index;
    if (!index) return '';
    return [
      tn('home.pulse.sources', index.sources),
      tn('home.pulse.claims', index.atoms),
      tn('home.pulse.clusters', index.clusters),
    ].join(' · ');
  });

  // A vault with nothing in it is not a page with empty cards: it is one gesture.
  const emptyVault = $derived(!!status && status.index.sources === 0 && status.index.atoms === 0);

  $effect(() => {
    if (router.current.view !== 'home') return;
    // The Start page does not need the full list, only the queue. `epoch` moves when the sources
    // are invalidated, never when a page of some list happens to arrive.
    void sourceWindow.epoch;
    untrack(() => void loadReadLater());
  });

  $effect(() => {
    if (router.current.view !== 'home') return;
    // The answer batch and the latest-ask list re-read when a run lands (revision) or the Ask list
    // acknowledges it (the asks baseline). The card only summarizes, so this read writes nothing.
    void askSeen.asks.since;
    void asks.revision;
    void automations.revision;
    untrack(() => {
      void asks.refreshUnseen();
      void asks.loadRecent();
    });
  });

  $effect(() => {
    if (router.current.view !== 'home') return;
    // Everything else is owned by the event stream (sync.ts). What is read here is only what it
    // does not carry: the rules that name a queue entry.
    untrack(() => {
      if (!system.status) void system.loadStatus();
      void interests.load();
      void automations.load();
    });
  });

  async function loadReadLater(): Promise<void> {
    try {
      // One row is enough: the line names the oldest entry and the numbers come with the answer.
      const result = await api.sources({ readLaterOnly: true }, 1, 0);
      readLaterOldest = result.sources?.[0] ?? null;
      readLaterCount = result.queue?.open ?? result.count ?? 0;
      readLaterQueue = result.queue ?? null;
      readLaterLoaded = true;
    } catch {
      readLaterLoaded = true;
    }
  }

  function submit(): void {
    const value = question.trim();
    if (!value) return;
    question = '';
    // The question becomes a row in the Ask list with its status; that list is where it belongs.
    void asks.submit(value);
    navigate('#/ask');
  }

</script>

<div class="page home-page">
  <div class="page-head">
    <div class="head-row">
      <h1>{t('home.title')}</h1>
      <span class="spacer"></span>
      <button class="btn btn--primary" onclick={openAdd}>
        <Icon name="plus" size={14} /> <span class="btn-text">{t('nav.addSource')}</span>
      </button>
    </div>
    <p class="sub" aria-busy={!pulse}>
      {#if pulse}
        {pulse}
      {:else}
        <span class="skeleton pulse-placeholder" aria-hidden="true"></span>
      {/if}
    </p>
  </div>

  <section class="home-ask" aria-label={t('home.ask')}>
    <div class="ask-label">{t('home.ask')}</div>
    <form
      class="ask-row"
      onsubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <input
        use:clearable
        class="input ask-input"
        bind:value={question}
        placeholder={t('home.askPlaceholder')}
        autocomplete="off"
        aria-label={t('home.askPlaceholder')}
      />
      <button class="btn btn--primary" type="submit" disabled={!question.trim()}>
        {t('home.askButton')}
      </button>
    </form>
    <p class="ask-note">{t('home.askNote')}</p>
    {#if recentAsks.length > 0}
      <div class="recent-asks">
        <div class="recent-asks-head">
          <span class="mini-label">{t('home.recentQuestions')}</span>
        </div>
        {#each recentAsks as ask (ask.id)}
          <button
            class="recent-ask"
            onclick={() => navigate(askPath(ask.id))}
            use:tooltip={ask.title?.trim() ? ask.question : ''}
          >
            <Icon name="ask" size={14} />
            <span class="recent-ask-main">
              <span class="recent-ask-title">{askDisplayTitle(ask)}</span>
              <span class="recent-ask-meta">
                {relTime(ask.updated_at)}{#if ask.tags?.length} · {ask.tags.slice(0, 2).join(' / ')}{/if}
                {#if ask.automation}
                  · <span class="recent-ask-rule"><Icon name="clock" size={10} /> {ask.automation.name}</span>
                {/if}
              </span>
            </span>
          </button>
        {/each}
      </div>
    {/if}
  </section>

  {#if live || needs.length > 0 || readLaterCount > 0}
    <div class="home-signals">
      {#if live}
        <a class="signal signal--live" href="#/status">
          <span class="pulse-dot" aria-hidden="true"></span>
          <span class="signal-text">{t('home.working', { what: live })}</span>
          <Icon name="chevronRight" size={13} />
        </a>
      {/if}
      {#if needs.length > 0}
        <div class="signal signal--needs">
          <Icon name="warning" size={13} />
          <span class="signal-text">{t('home.needsYou')}</span>
          {#each needs as item, index (item.key)}
            {#if index > 0}<span class="sep">·</span>{/if}
            <a class="signal-chip" href={item.path} use:tooltip={item.tooltip ?? ''}>{item.text}</a>
          {/each}
        </div>
      {/if}
      {#if readLaterLoaded && readLaterCount > 0}
        <a class="signal signal--queue" href="#/sources?readlater=1">
          <Icon name="clock" size={13} />
          <span class="signal-text">{t('home.readLater')}</span>
          <span class="queue-fact">{tn('home.readLaterOpen', readLaterCount)}</span>
          {#each readLaterRules as rule (rule.slug)}
            <span class="sep">·</span>
            <span class="queue-fact">{rule.name} {rule.count}</span>
          {/each}
          {#if readLaterOldest}
            <span class="sep">·</span>
            <span class="queue-fact">
              {t('home.readLaterOldest', { age: relTime(readLaterOldest.read_later_at ?? readLaterOldest.imported_at) })}
            </span>
          {/if}
          <span class="queue-open">
            {t('home.allReadLater')} <Icon name="chevronRight" size={12} />
          </span>
        </a>
      {/if}
    </div>
  {/if}

  {#if emptyVault}
    <section class="home-card onboarding">
      <p class="empty-title">{t('home.emptySourcesTitle')}</p>
      <p class="empty-text">{t('home.emptySourcesText')}</p>
      <p class="empty-text empty-text--quiet">{t('home.emptyInbox')}</p>
      <button class="btn btn--primary btn--sm" onclick={openAdd}>
        <Icon name="plus" size={13} /> {t('home.emptySourcesAction')}
      </button>
    </section>
  {/if}

  {#if showAskCard}
    <section class="home-card home-asks" aria-label={t('home.unseenAsks')}>
      <div class="card-head">
        <h2>{t('home.unseenAsks')}</h2>
        {#if askBatch?.oldest_at}
          <span class="card-window">{t('home.unseenOldest', { age: relTime(askBatch.oldest_at) })}</span>
        {/if}
        <button class="card-cta" onclick={() => navigate('#/ask')}>
          {t('home.openAsks')} <Icon name="chevronRight" size={12} />
        </button>
      </div>
      <div class="activity-group">
        <div class="activity-head">
          <span class="activity-count activity-count--new">{tn('home.newAnswers', askBatch?.count ?? 0)}</span>
        </div>
        <div class="activity-chips">
          {#each askBatch?.asks ?? [] as ask (ask.id)}
            <button class="source-chip" use:tooltip={ask.question} onclick={() => navigate(askPath(ask.id))}>
              <Icon name="ask" size={12} />
              <span class="source-chip-name">{askDisplayTitle(ask)}</span>
              {#if ask.automation}<span class="ask-rule">{ask.automation.name}</span>{/if}
            </button>
          {/each}
          {#if (askBatch?.count ?? 0) > (askBatch?.asks?.length ?? 0)}
            <span class="activity-more">
              {t('home.moreSources', { count: (askBatch?.count ?? 0) - (askBatch?.asks?.length ?? 0) })}
            </span>
          {/if}
        </div>
      </div>
    </section>
  {/if}
</div>

<style>
  .home-page {
    padding-top: 24px;
  }

  /* The pulse arrives asynchronously. Its line is in the head from the first paint, so the counts
     cannot push the Ask box down when they arrive. The bar and its margins add up to exactly one
     text line (1.55em), independent of the font's line metrics. */
  .home-page .page-head .sub {
    display: flow-root;
    min-height: 1.55em;
  }

  .pulse-placeholder {
    display: block;
    width: 230px;
    max-width: 70%;
    height: 0.85em;
    margin: 0.35em 0;
  }

  /* The same inner rhythm as the Ask lens's composer: one box, one set of paddings. */
  .home-ask {
    margin-bottom: 14px;
    padding: 13px 14px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }

  .ask-label {
    margin-bottom: 7px;
    color: var(--faint);
    font-size: 10.5px;
    font-weight: 650;
    letter-spacing: 0.08em;
    text-transform: uppercase;
  }

  .ask-row {
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .ask-input {
    height: 38px;
    font-size: 14px;
  }

  .ask-note {
    margin: 7px 0 0;
    color: var(--faint);
    font-size: 11.5px;
  }

  .recent-asks {
    margin-top: 13px;
    padding-top: 10px;
    border-top: 1px solid var(--line);
  }

  .recent-asks-head {
    margin-bottom: 3px;
  }

  .mini-label {
    margin-right: 3px;
    color: var(--faint);
    font-size: 10.5px;
    font-weight: 650;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }

  .recent-ask {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    padding: 8px 2px;
    border: 0;
    border-bottom: 1px solid var(--line);
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
  }

  .recent-ask:last-child {
    padding-bottom: 2px;
    border-bottom: 0;
  }

  .recent-ask :global(.ico) {
    flex: none;
    color: var(--muted);
  }

  .recent-ask:hover .recent-ask-title {
    color: var(--accent);
  }

  .recent-ask-main {
    display: flex;
    flex: 1;
    min-width: 0;
    flex-direction: column;
    gap: 1px;
  }

  .recent-ask-title {
    overflow: hidden;
    color: var(--ink);
    font-size: 13px;
    font-weight: 500;
    line-height: 1.4;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .recent-ask-meta {
    overflow: hidden;
    color: var(--faint);
    font-size: 11px;
    line-height: 1.4;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .recent-ask-rule {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    color: var(--info);
  }

  /* Two thin signals, never cards: what runs and what waits. Both are absent when quiet. The 6px
     binds the two lines into ONE group; every gap between one surface and the next is 14px. */
  .home-signals {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0 0 14px;
  }

  .signal {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 7px;
    min-height: 30px;
    padding: 6px 11px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--bg-muted);
    color: var(--ink-2);
    font-size: 12px;
    text-align: left;
  }

  a.signal:hover {
    border-color: var(--line-strong);
    color: var(--ink);
  }

  .signal :global(.ico) {
    flex: none;
    color: var(--faint);
  }

  .signal--needs :global(.ico) {
    color: var(--warning);
  }

  .signal-text {
    flex: none;
    color: var(--faint);
  }

  .signal--live .signal-text {
    color: var(--ink-2);
  }

  .signal-chip {
    overflow: hidden;
    color: var(--ink-2);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .signal-chip:hover {
    color: var(--accent);
    text-decoration: underline;
  }

  /* The queue is a STATE of the reader, not a second card: one line with the numbers behind it,
  and the way into the full list at the end. */
  .signal--queue {
    color: var(--ink-2);
  }

  .queue-fact {
    flex: none;
    color: var(--ink-2);
  }

  .queue-open {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    margin-left: auto;
    color: var(--muted);
  }

  a.signal:hover .queue-open {
    color: var(--accent);
  }

  .sep {
    color: var(--faint);
  }

  .pulse-dot {
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--info);
    animation: breathe 1.4s var(--ease) infinite;
  }

  @keyframes breathe {
    50% {
      opacity: 0.35;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .pulse-dot {
      animation: none;
    }
  }

  .home-card {
    min-width: 0;
    padding: 15px 17px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }

  .card-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    margin-bottom: 8px;
  }

  .card-head h2 {
    margin: 0;
    color: var(--ink);
    font-size: 13.5px;
    font-weight: 600;
    letter-spacing: 0.01em;
  }

  /* Where the batch starts, said instead of assumed: everything above happened after it. */
  .card-window {
    color: var(--faint);
    font-size: 11px;
    letter-spacing: 0.01em;
  }

  /* The way into the list the card summarizes. The rows there carry the marks for this phase. */
  .card-cta {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    margin-left: auto;
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    font: inherit;
    font-size: 11.5px;
    cursor: pointer;
  }

  .card-cta:hover {
    color: var(--accent);
    text-decoration: underline;
  }

  /* The statistic is two quiet groups, not two cards: a count and the names that make it concrete.
     A group with nothing to say is absent, so the card never shows an empty half. */
  .activity-group {
    padding: 9px 0 2px;
    border-top: 1px solid var(--line);
  }

  .activity-group:first-of-type {
    padding-top: 2px;
    border-top: 0;
  }

  .activity-head {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin-bottom: 6px;
  }

  .activity-count {
    font-size: 13px;
    font-weight: 600;
  }

  .activity-count--new {
    color: var(--accent);
  }

  .activity-chips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
  }

  .source-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    max-width: 100%;
    padding: 3px 8px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg-muted);
    color: var(--ink-2);
    font: inherit;
    font-size: 11.5px;
    line-height: 1.4;
  }

  .source-chip:hover {
    border-color: var(--line-strong);
    background: var(--bg-hover);
    color: var(--ink);
  }

  .source-chip :global(.ico) {
    flex: none;
    color: var(--faint);
  }

  .source-chip-name {
    min-width: 0;
    max-width: 24ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .ask-rule {
    flex: none;
    padding-left: 6px;
    border-left: 1px solid var(--line);
    color: var(--info);
    font-size: 10.5px;
  }

  .activity-more {
    color: var(--faint);
    font-size: 11.5px;
  }

  .onboarding {
    padding: 22px 24px;
  }

  .empty-title {
    margin: 0 0 6px;
    color: var(--ink);
    font-size: 15px;
    font-weight: 550;
  }

  .empty-text {
    margin: 0 0 10px;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 1.55;
  }

  .empty-text--quiet {
    color: var(--faint);
    font-size: 11.5px;
  }

  @media (max-width: 640px) {
    .ask-row {
      align-items: stretch;
      flex-direction: column;
    }

    .ask-row .btn {
      height: 38px;
    }
  }
</style>
