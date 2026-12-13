// tabs/vault-model.js — the vault page's search, lit-free (D323). The page
// lists each vault's component and its secrets' key names; values never
// reach it (GET /vaults sends names only). A query matches a component's
// path, its org (the owner ref the overview sends: "org:sales", or the bare
// id) or a key name, case-insensitive; tested in hack/admin-runtime.test.mjs.

// filterVaults(vaults, q, owners): [{component, keys, all}] — a vault whose
// component or org matches keeps every key (all: true); otherwise the keys
// that match, and a vault none of whose keys match is left out. count is the
// keys shown.
export function filterVaults(vaults, q, owners) {
  const needle = (q || '').trim().toLowerCase();
  const out = [];
  let count = 0;
  for (const v of vaults || []) {
    const keys = v.keys || [];
    const owner = owners?.get?.(v.component) || '';
    const whole = !needle || (v.component || '').toLowerCase().includes(needle) ||
      (owner && (owner.toLowerCase().includes(needle)));
    const shown = whole ? keys : keys.filter((k) => String(k).toLowerCase().includes(needle));
    if (!shown.length && !whole) continue;
    out.push({ component: v.component, keys: shown, all: whole, owner });
    count += shown.length;
  }
  return { vaults: out, count, total: (vaults || []).reduce((n, v) => n + (v.keys || []).length, 0) };
}
