// Wire shapes of the Thought Keeper HTTP API.
//
// These are the only types that mirror `internal/api/payloads`. The rest of the UI speaks in
// domain-level names (`source`, `claim`, `wiki page`) and never invents a second wire model.

export type StepName = 'capture' | 'outline' | 'distill' | 'cluster';
export type StepState = 'pending' | 'running' | 'ok' | 'failed' | 'skipped' | 'stale';

export interface StepStatus {
  state: StepState;
  at?: string;
  detail?: string;
  error?: string;
}

export interface Status {
  version: string;
  app: {
    addr: string;
    pid: number;
    headless: boolean;
    inbox?: { watched: boolean; error?: string };
    started_at: string;
    uptime: string;
  };
  vault: {
    root: string;
    sources: string;
    inbox: string;
    atoms: string;
    clusters: string;
    writable: boolean;
  };
  index: {
    path: string;
    open: boolean;
    outdated?: string;
    fts5: boolean;
    search: string;
    sources: number;
    /** Vault-wide badges, not counts of the loaded page of the source list. */
    bookmarks: number;
    failed: number;
    findings: number;
    atoms: number;
    clusters: number;
    unclustered: number;
    runs: number;
  };
  tools: {
    pdf: boolean;
    ocr: boolean;
    browser: boolean;
    text_tool: string;
    rasterizer: string;
    tesseract: string;
    browser_tool: string;
  };
  agent: { configured: boolean; model: string; base_url?: string };
  /** The language of what the app writes: the UI default, the claims and the source overviews. */
  language: { ui: string; claims: string; summary: string };
  memory?: {
    heap_mb: number;
    heap_peak_mb: number;
    sys_mb: number;
    num_gc: number;
    peak_work?: string;
    peak_at?: string;
  };
  /** The source-overview backfill: measured backlog plus the summary worker's live state. */
  summary?: {
    missing: number;
    queued: number;
    running: number;
    /** When the backlog was last measured (RFC3339). */
    at?: string;
  };
  runs?: {
    pipeline_queued: number;
    pipeline_running: number;
    pipeline_workers: number;
    query_queued: number;
    lint_queued: number;
    lint_running: number;
  };
  pipeline?: Pipeline;
  /** The index rebuild, while one runs: the vault is read-only until it is done. */
  repair?: Repair;
  message?: string;
}

export interface Pipeline {
  active: 'idle' | 'documents' | 'clusters' | string;
  running: Record<string, number>;
  queued: Record<string, number>;
  asking: number;
  jobs?: Job[];
  repair?: Repair;
  /** The derivation's closed model window: the work waits, nothing is broken. */
  model_window?: ModelWindow;
}

/** ModelWindow is a closed derivation window as the reader sees it (the instants are UTC). */
export interface ModelWindow {
  closed: boolean;
  opens_at?: string;
}

/** Repair is the index rebuild as the reader sees it. */
export interface Repair {
  active: boolean;
  phase?: 'sources' | 'steps' | 'claims' | 'clusters' | string;
  done: number;
  total: number;
  since?: string;
}

export interface Job {
  step: string;
  state: 'running' | 'queued' | 'waiting' | 'pending' | string;
  why?: string;
  target?: string;
  title?: string;
  detail?: string;
  since?: string;
}

export interface Source {
  hash: string;
  kind: string;
  ext: string;
  path: string;
  url?: string;
  title: string;
  language?: string;
  origin?: string;
  wiki_page?: string;
  parent_hash?: string;
  sitemap?: boolean;
  // rss marks a feed: its snapshot is the item list and its children are the pages the items point at.
  rss?: boolean;
  // listing marks a listing: a blog index or a newsletter archive whose cards are the articles.
  listing?: boolean;
  // listing_candidates is how many article cards the detector found on a page stored as a normal
  // source. Present means "this may be a listing": the reader is asked once.
  listing_candidates?: number;
  // from_feed marks a snapshot taken from the feed's own copy of the post (the page may need
  // JavaScript); feed_hash is the feed it came from.
  from_feed?: boolean;
  feed_hash?: string;
  // wall is the last wall the page answered with (login_required, paywalled, consent_required).
  // Readable bytes can survive a later wall; the source page offers a manual Refresh for it.
  wall?: string;
  /** A snapshot the human supplied (a login, a paywall, a JavaScript page). */
  attached?: boolean;
  /** The file the snapshot came from; the receipt, not a path. */
  attached_from?: string;
  bytes: number;
  pages?: number;
  tree_state: string;
  original_name: string;
  /** The human's coarse labels, observed by the source-tags vocabulary. */
  tags?: string[];
  /** The reader's star: a shelf, no lifecycle, never a ranking signal. */
  favorite_at?: string;
  /** The read-later queue entry. `read_later` is the derived OPEN flag the row uses. */
  read_later_at?: string;
  read_later_done_at?: string;
  read_later_manual?: boolean;
  /** The interests that queued the source (slugs); the queue row's explanation. */
  read_later_via?: string[];
  read_later?: boolean;
  /** The agent's derived labels (kept apart from the human's), and when they were derived. */
  auto_tags?: string[];
  auto_tags_at?: string;
  parts_total: number;
  parts_done: number;
  atoms_left: number;
  atom_count: number;
  provenance_rows: number;
  running_step?: string;
  url_status?: number;
  /** The last time the page was FETCHED. A page that answered the same has this and no change time. */
  url_checked_at?: string;
  /** The last time the stored snapshot's readable content actually changed. The list orders by
   *  activity (the later of arrival and change); the row marks a change since the last visit. */
  url_changed_at?: string;
  bookmark?: boolean;
  imported_at: string;
  /** The date the source declares for itself: a page's publication, a feed item's date, a wiki
   *  page's last edit. Never the arrival time. */
  published_at?: string;
  /** Where that date came from: feed, meta, time, text or wiki. */
  published_from?: string;
  steps?: Partial<Record<StepName, StepStatus>>;
  sidecars?: Sidecar[];
  /** How many articles a list source declares. It is larger than `children` when another owner
   *  brought some of them in first (they stay with that owner). */
  declared?: number;
  /** How many sub-sources this source owns (a sitemap's pages, a wiki page's linked URLs). */
  children?: number;
}

export interface Sidecar {
  name: string;
  bytes: number;
  object?: boolean;
}

export interface SourceList {
  sources: Source[];
  /** The TOTAL the list holds, not the page length: more exist past this page. */
  count: number;
  total: number;
  /** Set when the list is an assistant result (see CommandRef). */
  command?: CommandRef;
  /** The read-later queue's split, present only when the list IS the queue. */
  queue?: QueueCounts;
}

/** SourceActivity is the Start statistic: what the front door's own watermark has not seen yet.
 *  `count` is the batch — a feed's five articles count five — `roots` is how many MAIN sources it
 *  touches, and `main` names a few of them: the feed, not its articles. */
export interface SourceActivity {
  new: SourceActivityGroup;
  changed: SourceActivityGroup;
}

/** SourceActivityGroup is one half of the statistic. */
export interface SourceActivityGroup {
  /** The sources in the batch. */
  count: number;
  /** The MAIN sources (owners) the batch touches. `main` names at most a few of them. */
  roots: number;
  main?: Source[];
}

/** InterestShare is one rule's share of the read-later queue. The client knows the rule's name;
 *  a slug whose rule was deleted stays out of the line, like a queue row's label. */
export interface InterestShare {
  slug: string;
  count: number;
}

/** QueueCounts is the read-later queue's own split: the open entries and each rule's share. An
 *  entry can carry more than one rule, so the shares may sum past the open count. */
export interface QueueCounts {
  open: number;
  interests?: InterestShare[];
}

/** ReaderState is the vault's shared reader state: one instant per batch. `sources_seen_at` bounds
 *  the sources that arrived or changed (the Sources list settles it) and `asks_seen_at` the finished
 *  answers (the Ask list settles it). One record per vault, never per client; an absent instant means
 *  that batch has not been acknowledged yet. */
export interface ReaderState {
  sources_seen_at?: string;
  asks_seen_at?: string;
}

/** ReaderActivation is the answer to a client that became active on a lens. `scope` echoes the lens;
 *  `since` is the baseline it marks from (absent on the vault's first acknowledgment, when nothing is
 *  new); `seen_at` is that batch's instant after the call. Opening a list moves its own instant; the
 *  front door answers it unchanged, because it only summarizes the batches the lists still mark. */
export interface ReaderActivation {
  scope: ReaderScope;
  since?: string;
  seen_at: string;
  first?: boolean;
}

/** ReaderScope names the lens a client became active on. Each list settles its own batch: `sources`
 *  advances `sources_seen_at` and `asks` advances `asks_seen_at`; `start` is a summary that settles
 *  nothing. */
export type ReaderScope = 'start' | 'sources' | 'asks';

/** SourceLink is one URL a document links to that already IS a source: the vault's own page for it. */
export interface SourceLink {
  url: string;
  hash: string;
}

/** SourceLinkList is the answer of /sources/resolve: only the URLs that matched a source. */
export interface SourceLinkList {
  links: SourceLink[];
}

/** SourceListFilter is the server-side narrowing of the Sources window. Empty fields mean "all". */
export interface SourceListFilter {
  kind?: string;
  query?: string;
  tag?: string;
  attachedOnly?: boolean;
  /** Only sources whose stored snapshot content actually changed (the "updated" filter). */
  changedOnly?: boolean;
  bookmarksOnly?: boolean;
  failedOnly?: boolean;
  /** A derivation that STOPPED with work left (the Attention lens's second source list). */
  staleOnly?: boolean;
  /** The reader's star. */
  favoriteOnly?: boolean;
  /** The OPEN read-later queue, ordered oldest entry first by the server. */
  readLaterOnly?: boolean;
  /** One interest's share of the queue (a named filter, like a tag). */
  interest?: string;
  /** Which timestamp the window bounds: "added" (arrival, the default), "updated" (the last
   *  material body change of a URL page) or "any". */
  activity?: string;
  /** The window's lower bound, as an absolute instant (RFC3339), inclusive. The Start page asks for
   *  its own week; the server holds no opinion about the length. */
  since?: string;
  /** The window's upper bound (RFC3339), exclusive. */
  until?: string;
  /** Sources that arrived strictly after the instant. Start's statistic's "new" half. */
  arrivedSince?: string;
  /** Sources that already existed whose snapshot content changed after the instant. Start's
   *  statistic's "updated" half; a source that also just arrived is new, never updated. */
  changedSince?: string;
  /**
   * command is an assistant result: the server reads the materialized set from the record instead
   * of filtering. It is one filter dimension, so the window (count, pages, scroll height) works
   * exactly like a tag filter.
   */
  command?: string;
}

export interface SourceTagFacet {
  tag: string;
  count: number;
}

/** SourceFacets is the vault-wide tag cloud and the attached-snapshot count, not window facts. */
export interface SourceFacets {
  tags: SourceTagFacet[];
  attached: number;
  /** Sources whose stored snapshot content changed (the "updated" filter chip). */
  changed: number;
  /** Vault-wide counts behind the filter chips and the queue banner. */
  favorites: number;
  read_later: number;
  read_later_interests: number;
}

export interface SourceNode {
  node_id: string;
  parent_id: string;
  depth: number;
  ord: number;
  title: string;
  summary: string;
  start_page?: number;
  end_page?: number;
  ocr?: boolean;
  text?: string;
  has_text?: boolean;
}

export interface SourceTree {
  hash: string;
  nodes: SourceNode[];
}

export interface SourceTopic {
  name: string;
  count: number;
}

export interface TopicUse {
  topic: string;
  count: number;
}

export interface TopicUseList {
  topics: TopicUse[];
  count: number;
}

export interface AtomSource {
  hash: string;
  title?: string;
  node?: string;
  ocr?: boolean;
}

export interface Atom {
  id: string;
  topic: string;
  path?: string;
  claim: string;
  body: string;
  type: string;
  status: string;
  sources?: AtomSource[];
  source_count: number;
  clusters?: string[];
  cluster_count?: number;
  created_at?: string;
  updated_at: string;
}

/** AtomRelated is the two relations of one claim, kept apart: the claims it travels with in a
 *  cluster (peers) and the claims that merely share its flat topic. */
export interface AtomRelated {
  peers: Atom[];
  same_topic: Atom[];
  count: number;
}

export interface AtomList {
  atoms: Atom[];
  count: number;
  total?: number;
  topics?: SourceTopic[];
  /** Set when the list is an assistant result. */
  command?: CommandRef;
}

export interface Branch {
  topic: string;
  count: number;
}

export interface WikiSummary {
  id: string;
  title: string;
  tags?: string[];
  auto_tags?: string[];
  source_hash?: string;
  /** The reader's star on the page (the frontmatter is the truth). */
  favorite_at?: string;
  updated_at?: string;
}

export interface WikiTag {
  tag: string;
  count: number;
}

export interface WikiList {
  pages: WikiSummary[];
  tags: WikiTag[];
  count: number;
}

export interface WikiPage extends WikiSummary {
  urls?: string[];
  body: string;
  created_at?: string;
}

/** One standing rule: the words that make a source relevant, and its label in the queue. */
export interface Interest {
  slug: string;
  name: string;
  terms: string[];
  exclude?: string[];
  kinds?: string[];
  enabled: boolean;
  /** How many OPEN read-later entries this rule holds. */
  open: number;
  rejected?: string[];
  created?: string;
  updated?: string;
}

export interface InterestList {
  interests: Interest[];
  count: number;
}

/** One term's evidence in one source. */
export interface InterestTerm {
  term: string;
  topics?: string[];
  claims?: number;
  title?: boolean;
  tags?: string[];
}

/** One source's result for one rule, with the reason. The rail and the preview share it. */
export interface InterestMatch {
  slug?: string;
  name: string;
  band: 'fits' | 'maybe';
  terms?: InterestTerm[];
  topics?: string[];
  hash?: string;
  title?: string;
  kind?: string;
  queued?: boolean;
  rejected?: boolean;
  enabled: boolean;
}

export interface InterestPreview {
  total: number;
  strong: number;
  weak: number;
  examples: InterestMatch[];
}

export interface InterestRequest {
  name: string;
  terms: string[];
  exclude?: string[];
  kinds?: string[];
  enabled?: boolean;
  /** Explicit backfill: queue the sources that already fit. Off by default. */
  queue_existing?: boolean;
}

export interface AskSummary {
  id: string;
  question: string;
  tags?: string[];
  /** The hash of the one source this question was scoped to; absent for a vault-wide answer. */
  source?: string;
  /** The provenance of a scheduled answer: the rule, its current name and the covered window. */
  automation?: AskAutomation;
  created_at: string;
  updated_at: string;
}

/** AskAutomation is the provenance of a scheduled answer. */
export interface AskAutomation {
  slug: string;
  /** The rule's current name, or its slug when the rule is gone. */
  name: string;
  from?: string;
  to?: string;
}

/** AskUnseen is the batch the Ask list has not been opened on. */
export interface AskUnseen {
  count: number;
  asks: AskSummary[];
  oldest_at?: string;
}

export interface SavedAsk extends AskSummary {
  answer: string;
}

export interface AskList {
  asks: AskSummary[];
  count: number;
}

export interface RunStep {
  seq: number;
  tool: string;
  is_error: boolean;
  duration_ms: number;
}

export interface Run {
  id: string;
  op: string;
  model: string;
  target_id?: string;
  status: 'running' | 'succeeded' | 'failed' | 'aborted' | string;
  prompt_tokens?: number;
  completion_tokens?: number;
  total_tokens: number;
  iterations: number;
  question?: string;
  answer: string;
  error: string;
  started_at?: string;
  ended_at?: string;
  steps?: RunStep[];
}

export interface Finding {
  id: string;
  run_id?: string;
  layer: string;
  kind: string;
  severity: 'info' | 'warning' | 'error' | string;
  subject_kind: string;
  subject_id?: string;
  message: string;
}

export interface FindingList {
  findings: Finding[];
  count: number;
}

export interface VocabularyNameUses {
  name: string;
  uses: number;
}

export interface VocabularyGroup {
  reason: 'same-key' | 'shared-words' | string;
  names: VocabularyNameUses[];
}

export interface VocabularyHealth {
  namespace: string;
  names: number;
  uses: number;
  singletons: number;
  singleton_share: number;
  coverage: number;
  collisions?: VocabularyGroup[];
  near_duplicates?: VocabularyGroup[];
  collision_count?: number;
  near_duplicate_count?: number;
  broad_tokens?: number;
  broad_tokens_learned?: boolean;
  oversized_families?: number;
  oversized_names?: number;
  unreviewed_families?: number;
  /** The bounded target vocabulary and the size it was built for. */
  shelf: number;
  target: number;
  /** The names in use that are neither on the shelf nor absorbed: what a coarsening would file. */
  remaining: number;
  /** The names whose claims the per-claim pass still has to re-derive, and how many it has answered. */
  retopic: number;
  retopiced: number;
  /** The retopic queue in CLAIMS: the number the automatic pass measures its progress by. */
  retopic_claims: number;
  /** The CLAIMS still carrying a name outside the shelf: the distance to the invariant. */
  off_shelf: number;
  /** Topics above the catch-all share of the claims, and below the thin share, with the claim mass each carries. */
  catch_all: number;
  catch_all_uses: number;
  thin: number;
  thin_uses: number;
  canonical: number;
  absorbed: number;
  new_count?: number;
  top?: VocabularyNameUses[];
}

export interface AtomDuplicates {
  groups: number;
  files: number;
  collapsed: number;
  example?: string;
}

export interface SearchHit {
  id: string;
  kind: string;
  title: string;
  snippet: string;
}

export interface SearchResult {
  hits: SearchHit[];
  count: number;
}

export interface DistillResponse {
  run_id: string;
  status: string;
}

export interface CaptureResult {
  queued: boolean;
  detail?: string;
}

export interface ClusterResult {
  queued: boolean;
  run_id?: string;
}

export interface ReconcileResult {
  checked: number;
  invalidated?: string[];
  broken?: string[];
  languages?: number;
  identities?: number;
  // A row that had lost its owner (origin/wiki_page) and got it back from the source's record.
  ownerships?: number;
}

export interface ReindexResult {
  scanned: number;
  indexed: number;
  added: number;
  removed: number;
  atoms_removed?: number;
  atoms_orphaned?: number;
  provenance_pruned?: number;
  clusters: number;
  clusters_removed?: number;
  atoms: number;
  steps?: number;
  parts_pruned?: number;
  skipped: number;
  orphans: number;
}

export interface DeleteResult {
  hash: string;
  atoms_removed: number;
  dependents_removed?: number;
}

/** The result of trying the URL again for an attached snapshot. */
export interface RefetchResult {
  /** The page was readable: the attachment was replaced by a regular snapshot. */
  replaced: boolean;
  /** The page is still behind a wall; the attached snapshot was kept. */
  blocked: boolean;
  /** The fetch failed; the attached snapshot was kept. */
  failed: boolean;
  detail?: string;
}

export interface RefreshResult {
  checked: number;
  changed: number;
  // The changes that became an event (snapshot replaced, source updated) and the ones below the
  // threshold, whose snapshot was kept so the drift accumulates. `changed` counts both.
  material?: number;
  deferred?: number;
  // Pages whose title moved while their text did not: a correction, not an event (the title is
  // applied to the record and the snapshot; nothing is derived).
  retitled?: number;
  failed: number;
  // A page that answered with a wall (a login, a paywall) is not a failure: the site is fine, it just
  // did not answer with itself.
  blocked?: number;
  // Sources with a human-supplied snapshot; they are not fetched at all.
  attached?: number;
  // New pages a sitemap or a feed declared in this pass, and pages a sitemap no longer lists.
  discovered?: number;
  removed?: number;
  // Why a ONE-SOURCE refresh failed (the per-source Refresh button).
  detail?: string;
}

export interface SourceReset {
  hash: string;
  atoms: number;
  nodes: number;
  pages: number;
  bookmark?: boolean;
}

export interface RebuildTreeResult {
  hash: string;
  nodes: number;
  pages: number;
  title: string;
  ocr: boolean;
}

export interface RawResponse {
  text: string;
  contentType: string;
}

// ── Automations ───────────────────────────────────────────────────────────

/** AutomationSchedule is a rule's cadence: a wall clock and the fields its kind needs. */
export interface AutomationSchedule {
  kind: 'daily' | 'weekly' | 'monthly' | string;
  /** HH:MM in the rule's zone. */
  time: string;
  /** 0=Sunday..6=Saturday for a weekly rule. */
  weekday?: number;
  /** 1..31 for a monthly rule; a longer day clamps to the month's end. */
  day?: number;
}

/** Automation is one standing question: its definition, its run state and its next run. */
export interface Automation {
  slug: string;
  name: string;
  question: string;
  /** The hash of the one source the answer may read, or absent for the whole vault. */
  source?: string;
  schedule: AutomationSchedule;
  /** The IANA zone the wall clock lives in. */
  zone: string;
  enabled: boolean;
  created?: string;
  updated?: string;
  next_run_at?: string;
  running?: boolean;
  last_due_at?: string;
  last_run_at?: string;
  last_run_id?: string;
  last_status?: 'running' | 'succeeded' | 'failed' | 'aborted' | string;
  last_error?: string;
  last_ok_at?: string;
}

export interface AutomationList {
  automations: Automation[];
  count: number;
}

/** AutomationRequest is the definition a save sends. The run block is never part of it. */
export interface AutomationRequest {
  name: string;
  question: string;
  source?: string;
  schedule: AutomationSchedule;
  zone: string;
  enabled?: boolean;
}

// ── Events ────────────────────────────────────────────────────────────────

export type EventType =
  | 'run'
  | 'source'
  | 'wiki'
  | 'clusters'
  | 'findings'
  | 'urls'
  | 'pipeline'
  | 'progress'
  | 'log'
  | 'vocabulary'
  | 'command'
  | 'automation'
  | 'reader';

export interface StreamFrame {
  type: EventType | string;
  data?: Record<string, unknown>;
  at?: string;
}

export interface ProgressFrame {
  hash: string;
  phase?: string;
  msg?: string;
  fields: Record<string, number>;
}

// ── Assistant ─────────────────────────────────────────────────────────────

/** CommandWindow is the reader's phrase family plus the instants this run resolved it to. */
export interface CommandWindow {
  spec: string;
  from?: string;
  to?: string;
  timezone?: string;
}

export interface CommandCriteria {
  text?: string;
  /** The words the vocabulary match ran with: the request's own words plus the model's expansion. */
  terms?: string[];
  tag?: string;
  kind?: string;
  topic?: string;
  /** A topic read as PROVENANCE: the sources that own claims with it. */
  from_topic?: string;
  /** The vault's own names the words were mapped onto. */
  tags?: string[];
  topics?: string[];
  /** The source the reader pointed at (or pasted). */
  source?: string;
  /** The claim the reader pointed at (or pasted). */
  atom?: string;
  /** The time window: arrival for sources, creation for claims, last edit for wiki pages. */
  window?: CommandWindow;
  /** Which source timestamp the window bounds: "" (arrival), "updated" or "any". */
  activity?: string;
  state?: string;
  order?: string;
  bookmarks_only?: boolean;
  attached_only?: boolean;
}

export interface CommandName {
  name: string;
  kind: 'tag' | 'topic' | 'text';
  /** How often the vault uses the name. */
  count: number;
  /** How many items of THIS set the name produced. */
  found: number;
}

export interface CommandItem {
  ref: string;
  title?: string;
  kind?: string;
  /** The model's reason for putting THIS item in a researched set. */
  why?: string;
}

/**
 * Command is one "request → GUI state" record. It is short-lived: the server prunes the history, so
 * an address that names one has an expiry date.
 */
export interface Command {
  id: string;
  text: string;
  lens: string;
  url: string;
  /** "filter" (deterministic), "research" (a model curated it) or "ask" (delegated question). */
  resolution?: string;
  /** Why THIS set: the assistant's one-sentence answer to the request. */
  rationale?: string;
  /** Honest footnotes: a criterion read differently, a reference that vanished, a cut set. */
  notes?: string[];
  /** The vocabulary names the request was mapped onto, with what each contributed. */
  mapped?: CommandName[];
  total: number;
  vault?: number;
  scanned?: number;
  generated?: string;
  /** End-to-end time of the request, in milliseconds. */
  took_ms?: number;
  created_at: string;
  criteria: CommandCriteria;
  items?: CommandItem[];
}

/** CommandContext is the surface a request was made from: "this claim" needs to know which one. */
export interface CommandContext {
  view?: string;
  id?: string;
  /** The reader's IANA timezone; it decides what "yesterday" and "this week" mean. */
  timezone?: string;
}

export interface CommandList {
  commands: Command[];
  count: number;
}

/** CommandRef is what a list says about the command it is showing. */
export interface CommandRef {
  id: string;
  expired?: boolean;
  total: number;
  missing?: number;
}

/**
 * ConfigView is the running configuration as the Config overlay shows it: the values in effect, where
 * each one came from, and whether the file on disk still matches. It is a read of the process, not of
 * the file.
 */
export interface ConfigView {
  /** The resolved machine file: the default location when the app was started without --config. */
  path: string;
  /** The vault's own config file, <vault>/vault.yaml. */
  vault_path?: string;
  /** True when this vault carries its own config file. */
  vault_exists?: boolean;
  /** False when the app runs on the code's defaults. */
  exists: boolean;
  /** The file says something else than the process runs. */
  changed: boolean;
  /** The file's read or parse error; the running values are still listed. */
  error?: string;
  sections: ConfigSectionView[];
}

export interface ConfigSectionView {
  name: string;
  fields: ConfigFieldView[];
}

export type ConfigKind = 'string' | 'bool' | 'int' | 'float' | 'duration' | 'list' | 'map' | 'path' | 'tool';

export interface ConfigFieldView {
  /** The dotted YAML path, e.g. "capture.refresh_interval". */
  key: string;
  kind: ConfigKind;
  /** The effective value; null for a secret. */
  value: unknown;
  /** The absolute path a path or tool field uses; empty when the tool is not found. */
  resolved?: string;
  /** The name a tool field searches on PATH (lightpanda when browser.path is empty). */
  lookup?: string;
  source: 'file' | 'vault' | 'environment' | 'default';
  /** The variable that decided an environment value. */
  env?: string;
  secret?: boolean;
  set?: boolean;
  /** A change would need a new process (only a read-only knob). */
  restart: boolean;
  /** The overlay may write this field (either tier). */
  writable: boolean;
  /** "basic" for the curated set, "advanced" for the expert set behind the reveal; empty when read-only. */
  tier?: 'basic' | 'advanced';
  /** Where the writer stores the value: the vault's own file or the machine's config. */
  scope: 'machine' | 'vault';
  options?: string[];
}

/** ConfigWriteResult is the answer to a config patch: the file is written, the apply is queued. */
export interface ConfigWriteResult {
  queued: boolean;
  /** The RUNNING view at the moment of the answer; changed stays true until the apply lands. */
  config: ConfigView;
}
