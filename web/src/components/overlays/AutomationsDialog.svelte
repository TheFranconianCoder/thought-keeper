<script lang="ts">
  import { untrack } from 'svelte';
  import type { Automation, AutomationSchedule } from '../../lib/api/types';
  import { humanError } from '../../lib/api/errors';
  import { confirm } from '../../lib/confirm.svelte';
  import { t } from '../../lib/i18n/index.svelte';
  import { automationsOpen, closeAutomations } from '../../lib/overlays';
  import { automations } from '../../lib/stores/automations.svelte';
  import { toast } from '../../lib/toast.svelte';
  import { tooltip } from '../../lib/tooltip.svelte';
  import Icon from '../ui/Icon.svelte';
  import Modal from '../ui/Modal.svelte';

  const open = $derived(automationsOpen());
  const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  const WEEKDAYS = [0, 1, 2, 3, 4, 5, 6];

  let mode = $state<'list' | 'edit'>('list');
  let editingSlug = $state('');
  let name = $state('');
  let question = $state('');
  let source = $state('');
  let kind = $state<'daily' | 'weekly' | 'monthly'>('daily');
  let time = $state('18:00');
  let weekday = $state(1);
  let day = $state(1);
  let zone = $state(browserZone);
  let enabled = $state(true);
  let saving = $state(false);
  let error = $state('');
  let busySlug = $state('');

  let seeded = false;

  $effect(() => {
    if (!open) {
      seeded = false;
      return;
    }
    // The list is a read of the vault's rules; a run may have changed their state since the last
    // look. Untracked, because the store's own update must not re-trigger this.
    untrack(() => {
      void automations.refresh();
      if (!seeded) {
        seeded = true;
        const draft = automations.draft;
        automations.draft = null;
        if (draft) startNew(draft.question, draft.source);
        else mode = 'list';
      }
    });
  });

  function resetDraft(): void {
    name = '';
    question = '';
    source = '';
    kind = 'daily';
    time = '18:00';
    weekday = 1;
    day = 1;
    zone = browserZone;
    enabled = true;
    error = '';
  }

  function startNew(prefillQuestion = '', prefillSource = ''): void {
    resetDraft();
    editingSlug = '';
    question = prefillQuestion;
    source = prefillSource;
    mode = 'edit';
  }

  function startEdit(rule: Automation): void {
    resetDraft();
    editingSlug = rule.slug;
    name = rule.name;
    question = rule.question;
    source = rule.source ?? '';
    kind = (rule.schedule.kind as 'daily' | 'weekly' | 'monthly') || 'daily';
    time = rule.schedule.time || '18:00';
    weekday = rule.schedule.weekday ?? 0;
    day = rule.schedule.day ?? 1;
    zone = rule.zone || browserZone;
    enabled = rule.enabled;
    mode = 'edit';
  }

  function scheduleOf(): AutomationSchedule {
    if (kind === 'weekly') return { kind, time, weekday };
    if (kind === 'monthly') return { kind, time, day };
    return { kind, time };
  }

  async function save(): Promise<void> {
    if (saving) return;
    saving = true;
    error = '';
    try {
      const saved = await automations.save(editingSlug, {
        name: name.trim(),
        question: question.trim(),
        source: source.trim() || undefined,
        schedule: scheduleOf(),
        zone: zone.trim() || browserZone,
        enabled,
      });
      toast(
        t(editingSlug ? 'automations.updated' : 'automations.created', { name: saved.name }),
        'success',
      );
      mode = 'list';
    } catch (err) {
      error = humanError(err);
    } finally {
      saving = false;
    }
  }

  async function toggle(rule: Automation): Promise<void> {
    error = '';
    try {
      await automations.save(rule.slug, {
        name: rule.name,
        question: rule.question,
        source: rule.source,
        schedule: rule.schedule,
        zone: rule.zone,
        enabled: !rule.enabled,
      });
    } catch (err) {
      error = humanError(err);
    }
  }

  async function runNow(rule: Automation): Promise<void> {
    busySlug = rule.slug;
    error = '';
    try {
      await automations.runNow(rule.slug);
      toast(t('automations.runStarted'), 'success');
    } catch (err) {
      toast(t('automations.runFailed', { error: humanError(err) }), 'error');
    } finally {
      busySlug = '';
    }
  }

  async function remove(rule: Automation): Promise<void> {
    const ok = await confirm({
      title: t('automations.deleteTitle', { name: rule.name }),
      message: t('automations.deleteMessage'),
      confirmLabel: t('automations.deleteConfirm'),
      danger: true,
    });
    if (!ok) return;
    try {
      await automations.remove(rule.slug);
      toast(t('automations.deleted', { name: rule.name }), 'success');
    } catch (err) {
      toast(t('automations.deleteFailed', { error: humanError(err) }), 'error');
    }
  }

  function scheduleSummary(rule: Automation): string {
    const at = rule.schedule.time;
    let phrase: string;
    if (rule.schedule.kind === 'weekly') {
      phrase = t('automations.everyWeek', {
        weekday: t(`automations.weekday.${rule.schedule.weekday ?? 0}`),
        time: at,
      });
    } else if (rule.schedule.kind === 'monthly') {
      phrase = t('automations.everyMonth', { day: rule.schedule.day ?? 1, time: at });
    } else {
      phrase = t('automations.everyDay', { time: at });
    }
    // The wall clock belongs to the rule, not the browser: naming the zone keeps the summary honest
    // on a device whose own zone differs (the next run is formatted in the same zone).
    return rule.zone ? `${phrase} (${rule.zone})` : phrase;
  }

  function formatAt(iso: string | undefined, inZone: string): string {
    if (!iso) return '';
    try {
      return new Intl.DateTimeFormat(undefined, {
        dateStyle: 'medium',
        timeStyle: 'short',
        timeZone: inZone || undefined,
      }).format(new Date(iso));
    } catch {
      return new Date(iso).toLocaleString();
    }
  }

  function outcome(rule: Automation): string {
    switch (rule.last_status) {
      case 'running':
        return t('automations.running');
      case 'succeeded':
        return t('automations.succeeded');
      case 'failed':
        return t('automations.failed');
      case 'aborted':
        return t('automations.aborted');
      default:
        return t('automations.never');
    }
  }
</script>

<Modal
  open={open}
  title={mode === 'edit'
    ? t(editingSlug ? 'automations.editTitle' : 'automations.newTitle')
    : t('automations.title')}
  description={t('automations.description')}
  width="620px"
  onClose={closeAutomations}
>
  {#if mode === 'list'}
    {#if error}<p class="notice notice--error">{error}</p>{/if}
    {#if !automations.loaded && automations.items.length === 0}
      <div class="stack">
        {#each Array(3) as _, index (index)}<span class="skeleton" style="height:54px"></span>{/each}
      </div>
    {:else if automations.items.length === 0}
      <div class="empty">
        <p class="empty-title">{t('automations.emptyTitle')}</p>
        <p class="empty-text">{t('automations.emptyText')}</p>
      </div>
    {:else}
      <div class="rules">
        {#each automations.items as rule (rule.slug)}
          <div class="rule" class:rule--paused={!rule.enabled}>
            <label class="rule-toggle" use:tooltip={t('automations.enabledHint')}>
              <input type="checkbox" checked={rule.enabled} onchange={() => void toggle(rule)} />
              <span class="sr-only">{t('automations.enabled')}</span>
            </label>
            <div class="rule-main">
              <div class="rule-name">
                {rule.name}
                {#if rule.running}<span class="pill">{t('automations.running')}</span>{/if}
              </div>
              <div class="rule-question">{rule.question}</div>
              <div class="rule-meta">
                <span>{scheduleSummary(rule)}</span>
                {#if rule.enabled}
                  <span class="sep">·</span>
                  <span>{t('automations.nextRun', { at: formatAt(rule.next_run_at, rule.zone) })}</span>
                {/if}
                <span class="sep">·</span>
                <span class:meta-error={rule.last_status === 'failed'}>{outcome(rule)}</span>
              </div>
              {#if rule.last_status === 'failed' && rule.last_error}
                <p class="rule-error">{t('automations.lastError', { error: rule.last_error })}</p>
              {/if}
            </div>
            <div class="rule-actions">
              <button
                class="icon-btn"
                use:tooltip={t('automations.runNow')}
                aria-label={t('automations.runNow')}
                disabled={busySlug === rule.slug}
                onclick={() => void runNow(rule)}
              >
                <Icon name="refresh" size={14} />
              </button>
              <button
                class="icon-btn"
                use:tooltip={t('automations.edit')}
                aria-label={t('automations.edit')}
                onclick={() => startEdit(rule)}
              >
                <Icon name="edit" size={14} />
              </button>
              <button
                class="icon-btn icon-btn--danger"
                use:tooltip={t('automations.delete')}
                aria-label={t('automations.delete')}
                onclick={() => void remove(rule)}
              >
                <Icon name="trash" size={14} />
              </button>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  {:else}
    {#if error}<p class="notice notice--error">{error}</p>{/if}
    <div class="field">
      <label for="automation-name">{t('automations.name')}</label>
      <input id="automation-name" class="input" bind:value={name} placeholder={t('automations.namePlaceholder')} maxlength="80" />
    </div>
    <div class="field">
      <label for="automation-question">{t('automations.question')}</label>
      <textarea id="automation-question" class="input input--area" bind:value={question} placeholder={t('automations.questionPlaceholder')} rows="3"></textarea>
    </div>
    <div class="field">
      <label for="automation-source">{t('automations.scope')}</label>
      <input id="automation-source" class="input" bind:value={source} placeholder={t('automations.wholeVault')} autocomplete="off" />
      <p class="hint">{t('automations.sourceHint')}</p>
    </div>
    <div class="field">
      <span class="label">{t('automations.schedule')}</span>
      <div class="schedule-row">
        <select class="input" bind:value={kind}>
          <option value="daily">{t('automations.daily')}</option>
          <option value="weekly">{t('automations.weekly')}</option>
          <option value="monthly">{t('automations.monthly')}</option>
        </select>
        {#if kind === 'weekly'}
          <select class="input" bind:value={weekday}>
            {#each WEEKDAYS as value (value)}
              <option {value}>{t(`automations.weekday.${value}`)}</option>
            {/each}
          </select>
        {/if}
        {#if kind === 'monthly'}
          <input class="input input--short" type="number" min="1" max="31" bind:value={day} aria-label={t('automations.day')} />
        {/if}
        <input class="input input--time" type="time" bind:value={time} aria-label={t('automations.time')} />
      </div>
    </div>
    <div class="field">
      <label for="automation-zone">{t('automations.zone')}</label>
      <input id="automation-zone" class="input" bind:value={zone} />
      <p class="hint">{t('automations.zoneHint')}</p>
    </div>
    <label class="toggle-row">
      <input type="checkbox" bind:checked={enabled} />
      <span>{t('automations.enabled')}</span>
      <span class="hint">{t('automations.enabledHint')}</span>
    </label>
  {/if}

  {#snippet footer()}
    {#if mode === 'list'}
      <button class="btn btn--primary btn--sm" onclick={() => startNew()}>
        <Icon name="plus" size={13} /> {t('automations.new')}
      </button>
      <span class="grow"></span>
      <button class="btn btn--ghost btn--sm" onclick={closeAutomations}>{t('automations.close')}</button>
    {:else}
      <button
        class="btn btn--primary btn--sm"
        disabled={saving || !name.trim() || !question.trim()}
        onclick={() => void save()}
      >
        {editingSlug ? t('automations.save') : t('automations.create')}
      </button>
      <button class="btn btn--ghost btn--sm" onclick={() => (mode = 'list')}>
        {t('common.cancel')}
      </button>
    {/if}
  {/snippet}
</Modal>

<style>
  .stack {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .empty {
    padding: 12px 0 6px;
  }

  .empty-title {
    margin: 0 0 6px;
    color: var(--ink);
    font-size: 14px;
    font-weight: 600;
  }

  .empty-text {
    margin: 0;
    color: var(--muted);
    font-size: 12.5px;
    line-height: 1.55;
  }

  .rules {
    display: flex;
    flex-direction: column;
  }

  .rule {
    display: flex;
    align-items: flex-start;
    gap: 9px;
    padding: 11px 2px;
    border-bottom: 1px solid var(--line);
  }

  .rule:last-child {
    border-bottom: 0;
  }

  .rule--paused .rule-main {
    opacity: 0.62;
  }

  .rule-toggle {
    display: flex;
    padding-top: 2px;
  }

  .rule-main {
    flex: 1;
    min-width: 0;
  }

  .rule-name {
    display: flex;
    align-items: center;
    gap: 7px;
    color: var(--ink);
    font-size: 13.5px;
    font-weight: 600;
  }

  .pill {
    padding: 1px 6px;
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-size: 10px;
    font-weight: 600;
  }

  .rule-question {
    margin: 3px 0;
    overflow: hidden;
    color: var(--muted);
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .rule-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    color: var(--faint);
    font-size: 11.5px;
  }

  .meta-error {
    color: var(--danger);
  }

  .rule-error {
    margin: 4px 0 0;
    color: var(--danger);
    font-size: 11.5px;
  }

  .rule-actions {
    display: flex;
    flex: none;
    align-items: center;
    gap: 1px;
  }

  .rule-actions .icon-btn {
    width: 26px;
    height: 26px;
  }

  .field {
    margin-bottom: 12px;
  }

  .field > label,
  .field > .label {
    display: block;
    margin-bottom: 5px;
    color: var(--faint);
    font-size: 10.5px;
    font-weight: 650;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }

  .input--area {
    min-height: 66px;
    resize: vertical;
  }

  .input--short {
    width: 74px;
  }

  .input--time {
    width: 120px;
  }

  .schedule-row {
    display: flex;
    flex-wrap: wrap;
    gap: 7px;
  }

  .schedule-row .input {
    flex: 1;
    min-width: 110px;
  }

  .hint {
    margin: 5px 0 0;
    color: var(--faint);
    font-size: 11.5px;
    line-height: 1.5;
  }

  .toggle-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
  }

  .toggle-row .hint {
    flex-basis: 100%;
    margin: 0;
  }

  .sep {
    color: var(--faint);
  }

  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
    white-space: nowrap;
  }
</style>
