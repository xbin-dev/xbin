// model/when.js — a moment as every page says it: the date and the time in the
// person's own short form, without seconds. How long ago one was is said by
// who draws it (model/auto.js ago, model/project-overview.js ago). Pure.

/** when(ms): "12/3/26, 2:05 PM" ('' for none). */
export const when = (ms) => (ms ? new Date(ms).toLocaleString([], { dateStyle: 'short', timeStyle: 'short' }) : '');
/** clock(ms): "2:05 PM" ('' for none). */
export const clock = (ms) => (ms ? new Date(ms).toLocaleTimeString([], { timeStyle: 'short' }) : '');
