<script lang="ts">
  import { clearable } from '../../lib/clearable';
  import { untrack } from 'svelte';
  import { askAgain, deleteSavedAsk } from '../../lib/actions';
  import { api } from '../../lib/api';
  import { clockTime, relTime, shortDate } from '../../lib/format';
  import { n, t } from '../../lib/i18n/index.svelte';
  import { askPath, navigate, previousRoute, router, sourcePath, withQuery } from '../../lib/router.svelte';
  import type { AskSummary } from '../../lib/api/types';
  import { rememberScroll } from '../../lib/scroll-memory';
  import { scrollFade } from '../../lib/scroll-fade';
  import { scrollTopTarget } from '../../lib/scroll-top.svelte';
  import { asks, askDisplayTitle, type PendingAsk } from '../../lib/stores/asks.svelte';
  import { automations } from '../../lib/stores/automations.svelte';
  import { activateAsks, askSeen, isAskNew, markAskOpened } from '../../lib/ask-seen.svelte';
  import { openAutomations } from '../../lib/overlays';
  import { visibleCloud } from '../../lib/cloud';
  import { claims } from '../../lib/stores/claims.svelte';
  import { tooltip } from '../../lib/tooltip.svelte';
  import CloudMore from '../ui/CloudMore.svelte';
  import CopyId from '../ui/CopyId.svelte';
  import EmptyState from '../ui/EmptyState.svelte';
  import Icon from '../ui/Icon.svelte';
  import ListHead from '../ui/ListHead.svelte';
  import Markdown from '../ui/Markdown.svelte';
  import VirtualList from '../ui/VirtualList.svelte';

  type AskRow =
    | { kind: 'run'; key: string; run: PendingAsk }
    | { kind: 'saved'; key: string; ask: AskSummary };

  const route = $derived(router.current);
  const detailOpen = $derived(route.view === 'ask' && !!route.id);
  const selected = $derived(asks.selected);
  const topics = $derived(claims.topics.map((topic) => topic.topic));

  // The composer's scope comes from the address: the source page's Ask button links here with
  // ?source=<hash>. It is a boundary for the answer, not a suggestion.
  const routeSource = $derived(route.view === 'ask' ? (route.params.get('source') ?? '') : '');
  let sourceNames = $state<Record<string, string>>({});
  const loadingSources = new Set<string>();

  let question = $state('');
  let tagFilter = $state('');
  // The list pane is rendered on the wide layout even when one answer is open. Only a view that
  // actually shows the list settles the answer batch; a narrow detail-only view answers for one row.
  let wide = $state(
    typeof window === 'undefined' ? true : window.matchMedia('(min-width: 861px)').matches,
  );

  const tagCloud = $derived.by(() => {
    const counts = new Map<string, number>();
    for (const ask of asks.items) {
      for (const tag of ask.tags ?? []) counts.set(tag, (counts.get(tag) ?? 0) + 1);
    }
    return [...counts.entries()]
      .map(([tag, count]) => ({ tag, count }))
      .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));
  });

  let tagsExpanded = $state(false);
  const askTagView = $derived(
    visibleCloud(tagCloud, {
      expanded: tagsExpanded,
      active: tagFilter,
      key: (item) => item.tag,
      count: (item) => item.count,
    }),
  );

  const visibleAsks = $derived(
    tagFilter ? asks.items.filter((ask) => (ask.tags ?? []).includes(tagFilter)) : asks.items,
  );

  // One list, two row kinds: a question in flight sits where its saved answer will appear. The
  // reader never has to look at a separate "thinking" box to know what the app is doing.
  const rows = $derived<AskRow[]>([
    ...asks.pending.map((run) => ({ kind: 'run' as const, key: `run-${run.key}`, run })),
    ...visibleAsks.map((ask) => ({ kind: 'saved' as const, key: ask.id, ask })),
  ]);

  $effect(() => {
    const current = router.current;
    if (current.view !== 'ask') return;
    // Store methods read their own reactive fields. Call them untracked, or this effect would
    // depend on the state it just changed and reload the open query in a loop.
    untrack(() => {
      if (current.id) void asks.open(current.id);
      else asks.clearSelection();
      if (!asks.loaded) void asks.load();
      if (claims.topics.length === 0 || claims.topicsStale) void claims.loadTopics();
      if (!automations.loaded) void automations.load();
    });
  });

  $effect(() => {
    const mq = window.matchMedia('(min-width: 861px)');
    const onChange = (): void => {
      wide = mq.matches;
    };
    onChange();
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  });

  $effect(() => {
    // The list is the one lens that settles the answer batch: opening the front door only summarizes
    // the batch, and a narrow detail-only view answers for one row. Track the presence
    // preconditions, so a phase that becomes active again (or the single-window election resolving
    // after mount) retries the acknowledgment instead of leaving the rows marked.
    if (route.view !== 'ask') return;
    if (!route.id || wide) {
      if (askSeen.primary && askSeen.active && askSeen.asks.ack === 'idle') void activateAsks();
    }
  });

  // Opening one answer is the reader's answer for that row: its mark drops in memory. On the wide
  // layout the list itself already settled the batch.
  $effect(() => {
    const id = selected?.id ?? '';
    if (id) untrack(() => markAskOpened(id));
  });

  $effect(() => {
    const hash = routeSource;
    if (hash) untrack(() => void ensureSourceName(hash));
  });

  $effect(() => {
    const hash = selected?.source ?? '';
    if (hash) untrack(() => void ensureSourceName(hash));
  });

  function sourceName(hash: string): string {
    return sourceNames[hash] || hash.slice(0, 12);
  }

  /** ensureSourceName resolves the readable title of a source for the reference chip. The hash is
   *  the fallback: the boundary still has a name when the source can no longer be read. */
  async function ensureSourceName(hash: string): Promise<void> {
    if (!hash || sourceNames[hash] || loadingSources.has(hash)) return;
    loadingSources.add(hash);
    try {
      const source = await api.source(hash);
      sourceNames = { ...sourceNames, [hash]: source.title || hash.slice(0, 12) };
    } catch {
      sourceNames = { ...sourceNames, [hash]: hash.slice(0, 12) };
    } finally {
      loadingSources.delete(hash);
    }
  }

  function clearSource(): void {
    navigate(withQuery('source', ''));
  }

  function submit(): void {
    const value = question.trim();
    if (!value) return;
    question = '';
    tagFilter = '';
    void asks.submit(value, routeSource);
  }

  function openSaved(id: string): void {
    markAskOpened(id);
    navigate(askPath(id));
  }

  /** openScheduler prefills the editor with the current question and scope and opens the manager. */
  function openScheduler(): void {
    automations.draft = { question: question.trim(), source: routeSource };
    openAutomations();
  }

  function openManager(): void {
    automations.draft = null;
    openAutomations();
  }

  /** automationWindow is the covered window a detail or a tooltip renders. */
  function automationWindow(ask: AskSummary): string {
    const from = ask.automation?.from;
    const to = ask.automation?.to;
    if (!from || !to) return '';
    const fmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
    return `${fmt.format(new Date(from))} – ${fmt.format(new Date(to))}`;
  }

  /** backToList returns to the saved-query list: a REAL back when the reader came from it, so the
   *  list keeps its scroll position; anything else targets the list. */
  function backToList(): void {
    const previous = previousRoute();
    if (previous.view === 'ask' && !previous.id) {
      history.back();
      return;
    }
    navigate('#/ask');
  }

  function chooseTag(tag: string): void {
    tagFilter = tagFilter === tag ? '' : tag;
    if (detailOpen) navigate('#/ask');
  }

  function act(event: MouseEvent, action: () => void): void {
    event.stopPropagation();
    action();
    if (event.detail > 0) (event.currentTarget as HTMLElement | null)?.blur();
  }
</script>

{#snippet askRows(compact: boolean)}
  {#if tagCloud.length > 0}
    <div class="tag-cloud" use:scrollFade use:rememberScroll={'ask-tags'} aria-label={t('ask.tagsAria')}>
      {#each askTagView.visible as item (item.tag)}
        <button
          class="chip"
          class:chip--accent={tagFilter === item.tag}
          onclick={() => chooseTag(item.tag)}
        >
          {item.tag}<span class="chip-count">{n(item.count)}</span>
        </button>
      {/each}
    </div>
    <CloudMore
      hidden={askTagView.hidden}
      expanded={tagsExpanded}
      truncated={askTagView.truncated}
      ontoggle={() => (tagsExpanded = !tagsExpanded)}
    />
  {/if}
  {#if tagFilter}
    <div class="tag-filter">
      <span class="muted">{t('ask.tag')}</span>
      <button class="chip chip--accent" onclick={() => (tagFilter = '')}>
        {tagFilter}<Icon name="close" size={10} />
      </button>
    </div>
  {/if}
  <div class="saved-asks" use:scrollFade use:rememberScroll={'ask-list'} use:scrollTopTarget>
    {#if asks.error && rows.length === 0}
      <p class="notice notice--error">{asks.error}</p>
    {:else if !asks.loaded && rows.length === 0}
      <div class="stack">
        {#each Array(4) as _, index (index)}<span class="skeleton" style="height:40px"></span>{/each}
      </div>
    {:else if rows.length === 0}
      <p class="empty-note">{tagFilter ? t('ask.noTagMatch') : t('ask.noSaved')}</p>
    {:else}
      {#if asks.error}<p class="notice notice--error">{asks.error}</p>{/if}
      <VirtualList items={rows} rowHeight={62} key={(row) => row.key}>
        {#snippet row(row: AskRow)}
          {#if row.kind === 'run'}
            <div class="saved-row run-row" class:run-row--failed={row.run.status === 'failed'}>
              <span class="run-mark"><Icon name="ask" size={15} /></span>
              <span class="saved-main">
                <span class="saved-question">{row.run.question}</span>
                {#if row.run.status === 'failed'}
                  <span class="run-status run-status--failed" use:tooltip={row.run.error ?? ''}>
                    <Icon name="error" size={11} />
                    <span class="truncate">{row.run.error}</span>
                  </span>
                {:else}
                  <span class="run-status">
                    <span class="spinner spinner--sm"></span>
                    <span>{row.run.status === 'starting' ? t('ask.starting') : t('ask.searching')}</span>
                  </span>
                {/if}
              </span>
              {#if row.run.status === 'failed' && !compact}
                <div class="saved-actions saved-actions--shown">
                  <button
                    class="icon-btn"
                    use:tooltip={t('ask.askAgain')}
                    aria-label={t('ask.askAgain')}
                    onclick={(event) => act(event, () => asks.retry(row.run.key))}
                  >
                    <Icon name="refresh" size={14} />
                  </button>
                  <button
                    class="icon-btn"
                    use:tooltip={t('ask.dismissRun')}
                    aria-label={t('ask.dismissRun')}
                    onclick={(event) => act(event, () => asks.dismiss(row.run.key))}
                  >
                    <Icon name="close" size={14} />
                  </button>
                </div>
              {/if}
            </div>
          {:else}
            <div class="saved-row" class:active={selected?.id === row.ask.id} class:is-new={isAskNew(row.ask)}>
              <button class="saved-open" onclick={() => openSaved(row.ask.id)}>
                {#if isAskNew(row.ask)}<span class="new-dot" aria-hidden="true"></span>{/if}
                {#if row.ask.automation}
                  <time class="saved-when" datetime={row.ask.created_at}>
                    <span>{shortDate(row.ask.created_at)}</span>
                    <span>{clockTime(row.ask.created_at)}</span>
                  </time>
                {:else}
                  <Icon name="ask" size={15} />
                {/if}
                <span class="saved-main">
                  <span class="saved-question">{askDisplayTitle(row.ask)}</span>
                  <span class="saved-time">
                    {#if !row.ask.automation}
                      {relTime(row.ask.updated_at)}{#if row.ask.tags?.length} · {/if}
                    {/if}
                    {#if row.ask.tags?.length}
                      {row.ask.tags.slice(0, 2).join(' / ')}{#if row.ask.automation} · {/if}
                    {/if}
                    {#if row.ask.automation}
                      <span class="saved-automation" use:tooltip={automationWindow(row.ask)}>
                        <Icon name="clock" size={10} /> {row.ask.automation.name}
                      </span>
                    {/if}
                  </span>
                </span>
              </button>
              {#if !compact}
                <div class="saved-actions">
                  <button
                    class="icon-btn"
                    use:tooltip={t('ask.askAgain')}
                    aria-label={t('ask.askAgain')}
                    onclick={(event) => act(event, () => askAgain(row.ask.question, row.ask.source))}
                  >
                    <Icon name="refresh" size={14} />
                  </button>
                  <button
                    class="icon-btn icon-btn--danger"
                    use:tooltip={t('common.delete')}
                    aria-label={t('common.delete')}
                    onclick={(event) => act(event, () => void deleteSavedAsk(row.ask.id))}
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </div>
              {/if}
            </div>
          {/if}
        {/snippet}
      </VirtualList>
    {/if}
  </div>
{/snippet}

<div class="page ask-page" class:split={detailOpen}>
  {#if detailOpen}
    <section class="ask-list-pane" aria-label={t('ask.savedQueries')}>
      <ListHead title={t('ask.savedQueries')} count={asks.count || null}>
        <p class="list-sub">{t('ask.savedSub')}</p>
      </ListHead>
      {@render askRows(true)}
    </section>
  {/if}

  <section class="ask-main" class:split={detailOpen}>
    {#if detailOpen}
      <button class="btn btn--ghost btn--sm back-btn" onclick={backToList}>
        <Icon name="arrowLeft" size={15} /> <span>{t('common.back')}</span>
      </button>
    {:else}
      <div class="page-head ask-head">
        <div class="head-row">
          <h1>{t('ask.title')}</h1>
          <span class="spacer"></span>
          <button class="btn btn--ghost btn--sm" onclick={openManager}>
            <Icon name="clock" size={13} /> <span class="btn-label">{t('ask.scheduled')}</span>
          </button>
        </div>
        <p class="sub">{t('ask.sub')}</p>
      </div>
    {/if}

    <form class="composer" onsubmit={(event) => { event.preventDefault(); submit(); }}>
      <div class="composer-label">{detailOpen ? t('ask.another') : t('ask.yourQuestion')}</div>
      <div class="composer-row">
        <input
          use:clearable
          class="input composer-input"
          bind:value={question}
          placeholder={t('ask.placeholder')}
          autocomplete="off"
          aria-label={t('ask.ariaQuestion')}
        />
        <button class="btn btn--primary" type="submit" disabled={!question.trim()}>
          {t('ask.submit')}
        </button>
        <button class="btn btn--secondary composer-schedule" type="button" onclick={openScheduler}>
          <Icon name="clock" size={13} /> <span class="btn-label">{t('ask.scheduleThis')}</span>
        </button>
      </div>
      {#if routeSource}
        <div class="composer-scope">
          <Icon name="sources" size={13} />
          <span class="composer-scope-label">{t('ask.onlySource')}</span>
          <span class="composer-scope-title truncate" use:tooltip={sourceName(routeSource)}>{sourceName(routeSource)}</span>
          <span class="spacer"></span>
          <button type="button" class="icon-btn" use:tooltip={t('ask.clearSource')} aria-label={t('ask.clearSource')} onclick={clearSource}>
            <Icon name="close" size={12} />
          </button>
        </div>
      {/if}
    </form>

    {#if detailOpen}
      <div class="ask-reading detail-frame">
        {#if asks.detailError}
          <p class="notice notice--error">{asks.detailError}</p>
        {:else if asks.detailLoading && !selected}
          <div class="stack">
            <span class="skeleton" style="height:28px;width:60%"></span>
            <span class="skeleton" style="height:180px"></span>
          </div>
        {:else if selected}
          <article class="answer">
            <header class="answer-head">
              <div class="kicker">{t('ask.kicker')}</div>
              <h2>{askDisplayTitle(selected)}</h2>
              {#if selected.title?.trim()}
                <p class="answer-question">{selected.question}</p>
              {/if}
              {#if selected.tags?.length}
                <div class="answer-tags">
                  {#each selected.tags as tag (tag)}
                    <button class="chip chip--accent" onclick={() => chooseTag(tag)}>{tag}</button>
                  {/each}
                </div>
              {/if}
              <div class="answer-meta">
                <span class="chip">{relTime(selected.updated_at)}</span>
                {#if selected.source}
                  <a class="chip" href={sourcePath(selected.source)} use:tooltip={t('ask.answeredFrom')}>
                    <Icon name="sources" size={11} /> {sourceName(selected.source)}
                  </a>
                {/if}
                {#if selected.automation}
                  <span class="chip chip--automation" use:tooltip={automationWindow(selected)}>
                    <Icon name="clock" size={11} /> {selected.automation.name}
                    {#if automationWindow(selected)}
                      <span class="automation-window">{automationWindow(selected)}</span>
                    {/if}
                  </span>
                {/if}
                <span class="grow"></span>
                <CopyId text={selected.id} label={t('ask.idLabel')} display={selected.id.slice(0, 10)} />
                <button
                  class="btn btn--secondary btn--sm btn--action"
                  onclick={() => askAgain(selected!.question, selected!.source)}
                >
                  <Icon name="refresh" size={13} /> <span class="btn-label">{t('ask.againShort')}</span>
                </button>
                <button
                  class="btn btn--danger btn--sm btn--action"
                  onclick={() => deleteSavedAsk(selected!.id)}
                >
                  <Icon name="trash" size={13} /> <span class="btn-label">{t('common.delete')}</span>
                </button>
              </div>
            </header>
            <Markdown text={selected.answer} {topics} footnotes />
          </article>
        {/if}
      </div>
    {:else if asks.loaded && rows.length === 0}
      <div class="ask-reading">
        {#if asks.error}
          <p class="notice notice--error">{asks.error}</p>
        {:else}
          <EmptyState icon="ask" title={t('ask.emptyTitle')} text={t('ask.emptyText')} />
        {/if}
      </div>
    {/if}

    {#if !detailOpen && rows.length > 0}
      <section class="saved-section">
        <div class="section-head">
          <h2>{t('ask.savedQueries')}</h2>
          {#if asks.count}<span class="count">{n(asks.count)}</span>{/if}
        </div>
        {@render askRows(false)}
      </section>
    {/if}
  </section>
</div>

<style>
  .ask-page {
    padding-top: 24px;
  }

  .ask-page.split {
    display: grid;
    grid-template-columns: minmax(250px, 310px) minmax(0, 1fr);
    gap: 38px;
    align-items: start;
    height: auto;
    min-height: calc(var(--app-h, 100dvh) - var(--topbar-h));
    max-width: 1280px;
    padding-top: 0;
    padding-bottom: 0;
  }

  .ask-list-pane {
    min-width: 0;
  }

  .split .ask-list-pane {
    position: sticky;
    top: 0;
    display: flex;
    flex-direction: column;
    height: calc(var(--app-h, 100dvh) - var(--topbar-h));
    min-height: 0;
    max-height: calc(var(--app-h, 100dvh) - var(--topbar-h));
    padding: 24px 0;
  }

  .list-sub {
    margin: 0 0 12px;
    color: var(--faint);
    font-size: 11.5px;
  }

  .tag-cloud {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    max-height: 76px;
    margin: 0 0 8px;
    overflow: auto;
  }

  .tag-filter {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 0 0 8px;
    font-size: 11.5px;
  }

  .saved-asks {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    border-top: 1px solid var(--line);
  }

  .saved-row {
    position: relative;
    display: flex;
    align-items: center;
    width: 100%;
    padding: 10px 9px;
    border-bottom: 1px solid var(--line);
    background: transparent;
    color: inherit;
    text-align: left;
    transition: background 0.12s var(--ease);
  }

  .saved-row:hover {
    background: var(--bg-hover);
  }

  .saved-row.active {
    background: var(--accent-soft);
  }

  .saved-open {
    display: flex;
    flex: 1;
    width: 100%;
    min-width: 0;
    align-items: center;
    gap: 9px;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    text-align: left;
  }

  .saved-row :global(.ico) {
    color: var(--muted);
  }

  .run-mark {
    display: flex;
    color: var(--muted);
  }

  .run-row--failed .run-mark :global(.ico) {
    color: var(--danger);
  }

  .saved-when {
    display: flex;
    flex: none;
    flex-direction: column;
    align-items: flex-start;
    justify-content: center;
    gap: 1px;
    color: var(--faint);
    font-size: 10.5px;
    font-variant-numeric: tabular-nums;
    line-height: 1.3;
    text-align: left;
    white-space: nowrap;
  }

  .saved-when span:first-child {
    color: var(--muted);
    font-weight: 550;
  }

  .saved-main {
    display: flex;
    flex: 1;
    min-width: 0;
    flex-direction: column;
    gap: 2px;
  }

  .saved-question {
    overflow: hidden;
    color: var(--ink);
    font-size: 13.5px;
    font-weight: 500;
    line-height: 1.45;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .saved-time {
    overflow: hidden;
    color: var(--faint);
    font-size: 11.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .new-dot {
    flex: none;
    width: 6px;
    height: 6px;
    margin-right: -3px;
    border-radius: 50%;
    background: var(--accent);
  }

  .saved-automation {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    color: var(--info);
  }

  .chip--automation {
    color: var(--info);
  }

  .automation-window {
    color: var(--faint);
    font-size: 10.5px;
  }

  .composer-schedule {
    flex: none;
  }

  @media (max-width: 640px) {
    .composer-schedule .btn-label {
      display: none;
    }
  }

  .run-status {
    display: flex;
    align-items: center;
    gap: 5px;
    overflow: hidden;
    color: var(--muted);
    font-size: 11.5px;
    white-space: nowrap;
  }

  .run-status--failed {
    color: var(--danger);
  }

  .run-status .truncate {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  /* The actions float above the row: they reserve no width while hidden, so the title runs to
     the row's edge. The opaque group keeps the text underneath from showing through. */
  .saved-actions {
    position: absolute;
    top: 50%;
    right: 8px;
    display: flex;
    align-items: center;
    gap: 1px;
    padding: 2px;
    border: 1px solid var(--line);
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
    opacity: 0;
    visibility: hidden;
    pointer-events: none;
    transform: translateY(-50%) translateX(4px);
    transition:
      opacity 0.12s var(--ease),
      transform 0.12s var(--ease),
      visibility 0s linear 0.12s;
  }

  .saved-row:hover .saved-actions,
  .saved-row:focus-within .saved-actions,
  .saved-actions--shown {
    opacity: 1;
    visibility: visible;
    pointer-events: auto;
    transform: translateY(-50%);
    transition-delay: 0s;
  }

  .saved-actions .icon-btn {
    width: 26px;
    height: 26px;
  }

  .empty-note {
    margin: 0;
    padding: 14px 8px;
    color: var(--faint);
    font-size: 12px;
    line-height: 1.55;
  }

  .ask-main {
    min-width: 0;
  }

  .ask-main.split {
    padding-top: 24px;
  }

  .ask-reading.detail-frame {
    margin: 0 0 40px;
  }

  .ask-reading.detail-frame .answer {
    padding-bottom: 0;
  }

  .ask-head {
    /* The same 22px the global .page-head gives Start: the first box starts at the same place on
       both pages, so the two front doors read as one layout. */
    margin-bottom: 22px;
  }

  /* The way back to the list, at the head of the reading surface: a narrow-layout control only, an
     arrow with the word beside it (the list pane stays on the wide page). */
  .back-btn {
    display: none;
    margin: 0 0 12px;
  }

  .composer {
    margin-bottom: 24px;
    padding: 13px 14px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--bg-elevated);
    box-shadow: var(--shadow-1);
  }

  .composer-label {
    margin-bottom: 7px;
    color: var(--faint);
    font-size: 10.5px;
    font-weight: 650;
    letter-spacing: 0.08em;
    text-transform: uppercase;
  }

  .composer-row {
    display: flex;
    align-items: center;
    gap: 7px;
  }

  .composer-input {
    height: 38px;
    font-size: 14px;
  }

  .composer-scope {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    margin-top: 9px;
    padding-top: 9px;
    border-top: 1px solid var(--line);
    color: var(--muted);
    font-size: 11.5px;
  }

  .composer-scope :global(.ico) {
    flex: none;
    color: var(--accent);
  }

  .composer-scope-label {
    flex: none;
    color: var(--faint);
  }

  .composer-scope-title {
    min-width: 0;
    color: var(--ink-2);
    font-weight: 550;
  }

  .composer-scope .spacer {
    flex: 1;
  }

  .composer-scope .icon-btn {
    flex: none;
    width: 24px;
    height: 24px;
  }

  .answer {
    padding-bottom: 30px;
  }

  .answer-head {
    margin-bottom: 20px;
    padding-bottom: 16px;
    border-bottom: 1px solid var(--line);
  }

  .kicker {
    margin-bottom: 5px;
    color: var(--faint);
    font-size: 10.5px;
    font-weight: 650;
    letter-spacing: 0.1em;
    text-transform: uppercase;
  }

  .answer-head h2 {
    margin: 0 0 8px;
    color: var(--ink);
    font-family: var(--font-sans);
    font-size: 27px;
    font-weight: 600;
    line-height: 1.3;
    letter-spacing: -0.015em;
  }

  .answer-question {
    margin: -4px 0 10px;
    color: var(--muted);
    font-size: 13px;
    line-height: 1.5;
  }

  .answer-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 7px;
  }

  .answer-tags {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    margin: 0 0 10px;
  }

  .saved-section {
    margin-top: 30px;
  }

  @media (max-width: 860px) {
    .ask-page.split {
      display: block;
      height: auto;
      min-height: 0;
      max-width: var(--content-max);
      padding: 22px 20px 56px;
    }

    .ask-page.split .ask-list-pane {
      display: none;
    }

    .back-btn {
      display: inline-flex;
    }

    .ask-list-pane {
      position: static;
      max-height: none;
    }

    .saved-asks {
      overflow: visible;
    }

    .ask-main.split {
      height: auto;
      padding-top: 0;
      overflow: visible;
      padding-right: 0;
    }

    .ask-reading.detail-frame {
      margin: 0;
    }

    .saved-actions {
      display: none;
    }

    .saved-actions--shown {
      display: flex;
    }
  }
</style>
