// ws/loading-words.js — what the workspace agent says while it starts (D319):
// the times it goes by, the words, and the status line a state makes. Pure:
// the web page's loading state (ws/loading.js, which re-exports these) and
// the app's native starting screen (native/ws-start.js, D324) say the same.

/** The times it goes by (ms): when "taking longer" is said, and how long a new try runs before a failure's words go. */
export const LOADING = Object.freeze({ slowAfterMs: 20000, backAfterMs: 2000 });

/** The words: the page's own where it shows the same thing (ws/words.js W.placeholder, W.title). */
export const WORDS = Object.freeze({
  title: 'Workspace agent',
  starting: 'Starting your workspace agent…',
  slow: 'Still starting your workspace agent…',
  offline: 'No connection to xbind. Trying again…',
  refused: (error) => `xbind could not start your workspace agent${error ? `: ${String(error).replace(/[.\s]+$/, '')}` : ''}. Trying again…`,
  broken: (error) => `The workspace agent’s page did not load${error ? `: ${String(error).replace(/[.\s]+$/, '')}` : ''}`,
  tryAgain: 'Try again',
  reload: 'Reload',
  hint: 'Your message stays here while the agent starts.', // (the app's; so is sendTitle)
  placeholder: 'Ask for an outcome…',
  label: 'Message to your workspace agent',
  sendTitle: 'Send waits until the agent has started',
});

/**
 * statusOf({state, error}): the status line — {text, tone, working, action}.
 * state: starting | slow | offline | refused | broken. working: the live
 * line (bx-working) is on; tone '' | 'warn' | 'bad'; action '' | 'retry' |
 * 'reload'.
 */
export function statusOf({ state = 'starting', error = '' } = {}) {
  switch (state) {
    case 'slow': return { text: WORDS.slow, tone: '', working: true, action: '' };
    case 'offline': return { text: WORDS.offline, tone: 'warn', working: false, action: 'retry' };
    case 'refused': return { text: WORDS.refused(error), tone: 'warn', working: false, action: 'retry' };
    case 'broken': return { text: WORDS.broken(error), tone: 'bad', working: false, action: 'reload' };
  }
  return { text: WORDS.starting, tone: '', working: true, action: '' };
}
