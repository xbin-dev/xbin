// workflow_prelude.js — what a workflow's script finds in its VM (D411):
// agent, parallel, pipeline, phase, log, args, budget, console, and a Date
// and a Math without the clock and without chance. It runs before the script,
// keeps what it uses of the language in names of its own, so a script that
// redefines a global breaks only itself, and speaks to the host in texts
// alone. The host's functions are its argument and nobody else's.
//
// Its value starts the script: (fn) => void; the script's end is told by
// host.done or host.failed.
((host, args) => {
  'use strict'
  const { stringify, parse } = JSON
  const { isArray } = Array
  const { defineProperty, freeze } = Object
  const { construct, apply } = Reflect
  const Str = String, Obj = Object, TE = TypeError, RE = RangeError, Err = Error, D = Date
  const trim = Function.prototype.call.bind(String.prototype.trim)

  const say = (v) => {
    if (typeof v === 'string') return v
    try {
      if (v instanceof Err) return Str(v)
      const s = stringify(v)
      return s === undefined ? Str(v) : s
    } catch { return 'something that can not be shown' }
  }
  // what an error is, and where: its stack has the script's line
  const what = (e) => { try { return e instanceof Err ? Str(e) : say(e) } catch { return 'an error' } }
  const where = (e) => { try { return e instanceof Err ? Str(e.stack) : '' } catch { return '' } }

  let phaseNow = ''
  const answerOf = async (p) => {
    const a = await p
    return a === null ? null : parse(a)
  }
  const agent = (prompt, options) => {
    if (typeof prompt !== 'string' || trim(prompt) === '') throw new TE('agent(prompt, options): prompt must be a text that says what to do')
    if (options !== undefined && options !== null && (typeof options !== 'object' || isArray(options))) throw new TE('agent(prompt, options): options must be an object')
    return answerOf(host.agent(prompt, options ? stringify(options) : '{}', phaseNow))
  }

  const list = (name, v) => {
    if (!isArray(v)) throw new TE(name + ' must be an array' + (v === undefined || v === null ? ', not ' + v : ''))
    if (v.length > host.items) throw new RE(name + ' has ' + v.length + ' entries, at most ' + host.items)
    return v.length
  }
  const dropped = (which, e) => { if (!e || e.name !== 'BudgetError') host.dropped(which, what(e), where(e)) }
  const one = async (f, i) => {
    try { return typeof f === 'function' ? await f() : await f } catch (e) { dropped('parallel() entry ' + (i + 1), e); return null }
  }
  const parallel = async (functions) => {
    const n = list('parallel(functions)', functions), at = [], out = []
    for (let i = 0; i < n; i++) at[i] = one(functions[i], i)
    for (let i = 0; i < n; i++) out[i] = await at[i]
    return out
  }
  const through = async (item, i, stages) => {
    let v = item
    try {
      for (let s = 0; s < stages.length; s++) v = await stages[s](v, item, i)
      return v
    } catch (e) { dropped('pipeline() item ' + (i + 1), e); return null }
  }
  const pipeline = async (items, ...stages) => {
    const n = list('pipeline(items, …)', items), at = [], out = []
    for (let s = 0; s < stages.length; s++) if (typeof stages[s] !== 'function') throw new TE('pipeline(items, …): stage ' + (s + 1) + ' is not a function')
    for (let i = 0; i < n; i++) at[i] = through(items[i], i, stages)
    for (let i = 0; i < n; i++) out[i] = await at[i]
    return out
  }
  const phase = (title) => { phaseNow = trim(Str(title)); host.phase(phaseNow) }
  const log = (...v) => {
    let s = ''
    for (let i = 0; i < v.length; i++) s += (i ? ' ' : '') + say(v[i])
    host.log(s)
  }

  // the same questions at every run of the script: no clock, no chance
  const noClock = () => { throw new Err('there is no clock in a workflow: its script runs again from the top after a restart and must ask for the same things. Pass a time in through args') }
  const WDate = function Date(...a) {
    if (!new.target || a.length === 0) noClock()
    return construct(D, a, new.target === WDate ? D : new.target)
  }
  WDate.prototype = D.prototype
  WDate.parse = D.parse
  WDate.UTC = D.UTC
  WDate.now = noClock
  defineProperty(D.prototype, 'constructor', { value: WDate, writable: true, configurable: true })
  D.now = noClock
  Math.random = () => { throw new Err('Math.random() is not available in a workflow: its script runs again from the top after a restart and must ask for the same things. Vary by an index instead') }

  // the built-ins that make something huge in one step, which nothing can
  // interrupt: refused by its size
  const cap = (o, name, size) => {
    const f = o[name]
    defineProperty(o, name, { writable: true, configurable: true, value: { [name](...a) {
      const n = size(this, a)
      if (n > host.size) throw new RE(name + '() would make something of ' + n + ' entries, more than a workflow may hold')
      return apply(f, this, a)
    } }[name] })
  }
  const len = (v) => (v === null || v === undefined ? 0 : +Obj(v).length || 0)
  cap(String.prototype, 'repeat', (s, a) => len(s) * (+a[0] || 0))
  cap(String.prototype, 'padStart', (s, a) => +a[0] || 0)
  cap(String.prototype, 'padEnd', (s, a) => +a[0] || 0)
  for (const name of ['fill', 'join', 'reverse', 'sort', 'concat', 'toString']) cap(Array.prototype, name, len)
  cap(Array, 'from', (_, a) => len(a[0]))

  const total = host.budget || null // null: no limit, and remaining() is Infinity
  const given = {
    agent, parallel, pipeline, phase, log,
    args: args === undefined ? undefined : parse(args),
    // (with the last agent it may start the tokens are of no more use: a loop
    // on remaining() ends then too, and doesn't turn without an agent for ever)
    budget: freeze({ total, spent: () => host.spent(), remaining: () => { const n = total === null ? Infinity : total - host.spent(); return n > 0 && host.more() ? n : 0 } }),
    console: { log, info: log, warn: log, error: log, debug: log },
    Date: WDate,
  }
  for (const name in given) defineProperty(globalThis, name, { value: given[name], writable: true, configurable: true })

  const run = async (main) => {
    let v, text
    try { v = await main() } catch (e) { host.failed(what(e), where(e)); return }
    if (typeof v === 'string') { host.done(v); return }
    if (v === undefined || v === null) { host.done(''); return }
    try { text = stringify(v, null, 2) } catch (e) { host.failed('the script returned something that is not JSON: ' + what(e), ''); return }
    if (text === undefined) host.failed('the script returned a ' + typeof v + ', which is not JSON', '')
    else host.done(text)
  }
  return (main) => { run(main) }
})
