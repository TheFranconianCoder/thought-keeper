import { api } from '../api';
import type { Automation, AutomationRequest } from '../api/types';
import { readError } from '../read';

/**
 * The reader's standing questions. The list is small, so it is read whole and kept: the Ask rows need
 * the rule's NAME (an answer stores the slug, and a deleted rule falls back to it), and the manager
 * needs the same list.
 *
 * The rules are the truth in the vault (automations/<slug>.md); this store is a read of them.
 */
class AutomationsStore {
  items = $state<Automation[]>([]);
  loaded = $state(false);
  loading = $state(false);
  error = $state('');
  /** revision moves when a rule or one of its runs changed, so views re-read without a full load. */
  revision = $state(0);
  /** draft prefills the editor from the composer. It is local state, never an address. */
  draft = $state<{ question: string; source: string } | null>(null);

  private seq = 0;

  async load(force = false): Promise<void> {
    if (this.loaded && !force && this.items.length > 0) return;
    const seq = ++this.seq;
    this.loading = true;
    try {
      const result = await api.automations();
      if (seq !== this.seq) return;
      this.items = result.automations ?? [];
      this.loaded = true;
      this.error = '';
    } catch (error) {
      if (seq !== this.seq) return;
      this.loaded = true;
      this.error = readError(error);
    } finally {
      if (seq === this.seq) this.loading = false;
    }
  }

  async refresh(): Promise<void> {
    await this.load(true);
  }

  /** apply is the event-stream path: a rule or its run state changed somewhere. */
  apply(): void {
    this.revision++;
    void this.refresh();
  }

  bySlug(slug: string): Automation | undefined {
    return this.items.find((item) => item.slug === slug);
  }

  /** nameOf is what an answer's badge shows; a deleted rule falls back to its slug. */
  nameOf(slug: string): string {
    return this.bySlug(slug)?.name ?? slug;
  }

  async save(slug: string, body: AutomationRequest): Promise<Automation> {
    const saved = await api.saveAutomation(slug, body);
    this.merge(saved);
    return saved;
  }

  async remove(slug: string): Promise<void> {
    await api.deleteAutomation(slug);
    this.items = this.items.filter((item) => item.slug !== slug);
    this.revision++;
  }

  async runNow(slug: string): Promise<string> {
    const result = await api.runAutomation(slug);
    this.apply();
    return result.run_id;
  }

  /** merge keeps the list in step after a save without a full read. */
  private merge(rule: Automation): void {
    const index = this.items.findIndex((item) => item.slug === rule.slug);
    if (index >= 0) this.items = this.items.map((item, i) => (i === index ? rule : item));
    else this.items = [...this.items, rule];
    this.revision++;
  }
}

export const automations = new AutomationsStore();
