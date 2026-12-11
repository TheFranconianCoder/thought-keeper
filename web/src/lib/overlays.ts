import { buildHash, navigate, router, withQuery, withoutQuery } from './router.svelte';

export function searchOpen(): boolean {
  return router.current.params.get('search') === '1';
}

export function addOpen(): boolean {
  return router.current.params.get('add') === '1';
}

export function openSearch(): void {
  navigate(withQuery('search', '1'));
}

export function closeSearch(): void {
  navigate(withoutQuery('search'));
}

export function openAdd(): void {
  navigate(withQuery('add', '1'));
}

export function closeAdd(): void {
  navigate(withoutQuery('add'));
}

/** The interests manager is an overlay too: it is a rule book, not a lens. Opening it from the
 *  Start card, the queue banner or the Sources filter row never loses the reader's place. */
export function interestsOpen(): boolean {
  return router.current.params.get('interests') === '1';
}

/** openInterests opens the manager. A seed (a source hash) prefills the editor from that source's
 *  topics and labels — never free text, so the address stays a name and not a sentence. */
export function openInterests(seed = ''): void {
  const params = new URLSearchParams(router.current.params);
  params.set('interests', '1');
  if (seed) params.set('seed', seed);
  else params.delete('seed');
  navigate(buildHash(router.current.view, router.current.id, params));
}

export function closeInterests(): void {
  navigate(withoutQuery('interests', 'seed'));
}

/** The assistant's field is an overlay on the current route, like search and add: closing it never
 *  loses the reader's place. */
export function assistantOpen(): boolean {
  return router.current.params.get('assistant') === '1';
}

export function openAssistant(): void {
  navigate(withQuery('assistant', '1'));
}

export function closeAssistant(): void {
  navigate(withoutQuery('assistant'));
}

/** The Config overlay reads the running configuration. It is a query parameter on the current route,
 *  like the interests manager: opening it never loses the reader's place, and a link to one knob is a
 *  NAME in the address (never free text). */
export function configOpen(): boolean {
  return router.current.params.get('config') === '1';
}

/** openConfig opens the overlay, optionally at one knob (the Status capability chips do). */
export function openConfig(field = ''): void {
  const params = new URLSearchParams(router.current.params);
  params.set('config', '1');
  if (field) params.set('field', field);
  else params.delete('field');
  navigate(buildHash(router.current.view, router.current.id, params));
}

export function closeConfig(): void {
  navigate(withoutQuery('config', 'field'));
}

/** The automations manager is an overlay on the Ask lens, like the interests book: opening it from
 *  the composer or the head never loses the reader's place. The question a draft was seeded with is
 *  local store state, never an address — free text never enters one. */
export function automationsOpen(): boolean {
  return router.current.params.get('automations') === '1';
}

export function openAutomations(): void {
  navigate(withQuery('automations', '1'));
}

export function closeAutomations(): void {
  navigate(withoutQuery('automations'));
}
