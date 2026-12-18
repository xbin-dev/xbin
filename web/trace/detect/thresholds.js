/**
 * trace/detect/thresholds.js — every number the deterministic detectors
 * judge by, in one place, each with the reason for it
 * (/vendor/trace/detect/thresholds.js, D354, the study's §2.3(e)).
 *
 * A detector reads its numbers from here and nowhere else, so a reader who
 * asks "why did this fire" finds the rule and its reason on one page, and a
 * builder who wants other numbers wraps the detector with a copy of T
 * (`detect(model, emit, {...T, loopRepeat: 4})`) instead of forking it.
 * Pure data, no imports.
 */

/** Milliseconds in a minute. */
const MIN = 60 * 1000;

export const T = Object.freeze({
  // ---- tool-loop -------------------------------------------------------------------------
  /** The third identical try is the first that could not have told the agent anything new: two tries are a check, three a loop. */
  loopRepeat: 3,
  /** Within how many model calls the repeats must fall (the study's window): a loop is tight; the same command an hour apart is not one. */
  loopWindow: 6,
  /** From this many repeats a loop is a warning: four identical answers is past any reasonable check (synth's planted loop). */
  loopWarn: 4,
  /** From this many it is bad: the agent is stuck and burning its window. */
  loopBad: 8,
  /** The same result with other arguments counts only from this many bytes: short answers ("ok", an empty output, "no matches") repeat naturally. */
  loopMinResultBytes: 200,

  // ---- result-cut ------------------------------------------------------------------------
  /** An agent that reads the rest of a cut result does so right after it sees the cut: within its next three model calls. */
  readOnCalls: 3,

  // ---- compaction-lost and contradicted ----------------------------------------------------
  /** An instruction counts as kept when this share of its words (content words, plural folded) is in the summary or the pinned task. */
  keptShare: 0.6,
  /** An instruction's key phrase needs this many content words before a later sentence can be said to negate it (fewer is noise). */
  keyWords: 2,
  /** A note set to this many different values is an agent changing its mind about one fact. */
  memoryValues: 3,

  // ---- retry-storm -----------------------------------------------------------------------
  /** Retries or holds within one window that make a storm (the study's): one or two are a provider's hiccup. */
  stormCount: 3,
  /** The window: five minutes, a provider's rate-limit horizon. */
  stormWindowMs: 5 * MIN,
  /** More attempts of one body than a healthy transport makes (it retries up to three times). */
  maxAttempts: 3,
  /** Held longer than a minute: past what a person waits without wondering. */
  maxHeldMs: 60 * 1000,
  /** Held this long in all is bad: the run stood still for ten minutes. */
  badHeldMs: 10 * MIN,

  // ---- growth-no-progress ----------------------------------------------------------------
  /** The prompt grew by this share over the window... */
  growth: 0.3,
  /** ...over at least this many calls with nothing new: no new result, no word to the person. */
  growthCalls: 6,
  /** ...and by at least this many tokens: 30% of a small prompt is not worth a finding. */
  growthTokens: 4000,

  // ---- waited and sub-run ----------------------------------------------------------------
  /** An approval or a question that waited past ten minutes held the run up long enough to matter (the study's). */
  waitMs: 10 * MIN,

  // ---- tight-compaction ------------------------------------------------------------------
  /** Two compactions this many calls apart or closer: the budget does not hold what the run needs. */
  rapidCalls: 2,

  // ---- cache-collapse --------------------------------------------------------------------
  /** Calls before the collapse whose prompts were mostly cached: the prefix was stable. */
  stableCalls: 2,
  /** "Mostly cached": at least half of the prompt. */
  stableShare: 0.5,
  /** "Fell to about 0": a tenth of what the call before read from the cache, at most. */
  collapseShare: 0.1,
  /** The prompt kept at least this share of its size (a smaller one is a compaction or another prompt, not a collapse). */
  keptPrompt: 0.8,
  /** Providers keep a prefix about five minutes: a collapse after a longer pause is the cache expiring, not a change; a miss after it is said with the gap as its likely cause (the gap, never a provider's rule as fact). */
  cacheTtlMs: 5 * MIN,

  // ---- the prompt cache, call by call: breaks and misses (model/cache.js, cache-miss) ------
  /** A shortfall under this many tokens is the provider's block size, not a break or a miss: providers cache from about 1,024 tokens on in blocks (OpenAI's 128-token steps, Anthropic's breakpoints); two blocks of slack keep the last message's reminder and a block still being written out of it. */
  cacheSlack: 2048,
  /** A miss: the provider read less than the prefix the call before sent unchanged by at least this share of it — a quarter of the cacheable prompt paid in full again is a cost a person sees, block rounding is not. */
  missShare: 0.25,
  /** A break: the prefix changed where at least this share of the smaller of the two prompts came after the change — an edit near the end of a long prompt (the last message's reminder) is how a conversation grows, not a break. */
  breakShare: 0.05,
  /** Caching off: a conversation whose provider read nothing on at least this share of its calls... */
  cacheOffShare: 0.9,
  /** ...and on at least this many (fewer is a short conversation, not a pattern). */
  cacheOffCalls: 4,
  /** The estimate's tolerance against the provider's count: a change the provider read past by more than this many tokens... */
  cacheTol: 512,
  /** ...plus this share of what the estimate says could have been cached, was not where the estimate put it (an order or a part's tokens wrong), so no break is claimed there: part tokens are estimates scaled to the provider's total, off by a few percent part by part; 512 is four of a provider's largest cache blocks. */
  cacheTolShare: 0.05,
  // ---- cache-break-repeat -----------------------------------------------------------------
  /** The same part breaking the cache this many times in one conversation is how the prompt is built, not an edit: a note written once breaks it once; a section rewritten before every call breaks it on every call. */
  breakRepeat: 2,
  /** A warning from this share of the conversation's input sent again only because that part changed: a tenth of everything it sent is a cost worth moving the part for. */
  breakRepeatWarn: 0.1,
  /** Bad from this share: about a third — the conversation pays for most of its prompt again on those calls (s37: 37%). */
  breakRepeatBad: 0.3,
  /** The calls whose two requests a debugger reads in the background to tell a break from a miss, at most: a provider that never caches makes every call one; past this the index's guess stands, said as one. */
  cacheReads: 200,

  // ---- big-part --------------------------------------------------------------------------
  /** One part this share of a prompt dominates it (the study's). */
  bigShare: 0.3,
  /** From this share a big part is a warning: it is most of what the model reads. */
  bigWarn: 0.5,
  /** Only prompts this large: 30% of a small prompt costs little and crowds nothing. */
  bigMinPrompt: 8000,

  // ---- stub-reread -----------------------------------------------------------------------
  /** Reading a masked message back is what its stub is for; a third read means masking keeps hiding what the agent needs. */
  stubReads: 3,

  // ---- tool-error-repeat -----------------------------------------------------------------
  /** The same error a third time: the agent is not learning from it. */
  errorRepeat: 3,
  /** Characters of an error's text compared, digits and ids folded (the head says what failed; the tail differs in details). */
  errorChars: 400,

  // ---- switch ----------------------------------------------------------------------------
  /** A model seen on this many calls in a row is a switch; one call on another model is a side call (a titler, a summariser). */
  switchLasting: 2,

  // ---- reading parts ---------------------------------------------------------------------
  /** The most text of one part a detector reads (UTF-16 units): what a detector judges is in a text's head. */
  maxText: 262144,
});

/**
 * The lines tools write when a cap cut their output (the engine's capTo and
 * task block, the toolenv cut, the docs reader, synth's), as patterns over a
 * result's text: a ToolCall's `cut` says so when the source knows; over ACP
 * the text is all there is.
 */
export const CUT_MARKERS = Object.freeze([
  /\[output cut\b/i,
  /bytes elided\b[^\n]*truncated/i,
  /…\s*\[cut —/,
  /\(cut here:/,
  /…\[cut at /,
  /\boutput (?:was )?truncated\b/i,
  /\b(?:truncated|omitted) \d+ (?:lines|bytes|characters)\b/i,
]);

/**
 * Arguments that read a part of something — "read the rest": an argument
 * named for a range (offset, start_line, lines, page, …), or a command that
 * pages its input (| tail, | head, | grep, sed -n, less). A search whose
 * words happen to say "offset" is not one: the names are JSON keys.
 */
export const READ_ON = /"(?:offset|start_?line|end_?line|line_?start|range|lines?|head|tail|page|from|skip)"\s*:|\|\s*(?:head|tail|grep|sed|less|awk|cut)\b|\bsed -n\b|\b(?:tail|head) -[nc]?\s*\d|\bmessage_get\b/i;

/** The engine's tool that reads a masked message back (its stub names it). */
export const STUB_READ_TOOLS = Object.freeze(['message_get']);
