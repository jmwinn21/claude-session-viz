const $ = s => document.querySelector(s);
const api = (p, opt) => fetch(p, opt).then(r => r.ok ? r.json() : r.text().then(t => Promise.reject(new Error(t))));
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const usd = n => '$' + n.toFixed(2);
const dur = sec => sec < 60 ? Math.round(sec) + 's' : sec < 3600 ? Math.round(sec / 60) + 'm' : (sec / 3600).toFixed(1) + 'h';
const tok = n => n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 1e3 ? Math.round(n / 1e3) + 'k' : String(n);
const base = p => p.split('/').filter(Boolean).pop() || p;
const css = v => getComputedStyle(document.documentElement).getPropertyValue(v).trim();
const hms = t => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' });
const spans = parts => parts.filter(Boolean).map(p => `<span>${p}</span>`).join('');
// opens a note in the viewer chosen in Settings (Obsidian, the system app or a command)
const openFile = id => api('/api/open', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ID: id }) })
  .catch(e => ($('#status').textContent = 'Could not open note: ' + e.message));
// rng: the header's date range as a query string, e.g. "from=2026-01-01&to=2026-01-31", or ""
const rng = () => new URLSearchParams([['from', $('#from').value], ['to', $('#to').value]].filter(([, v]) => v)).toString();
const withRng = p => { const r = rng(); return r ? p + (p.includes('?') ? '&' : '?') + r : p; };
let bigNote = '', curNote = '', stats = {}, sessions = [], els = null, hl = null, lastClick = {};
const reduced = matchMedia('(prefers-reduced-motion: reduce)').matches;

// on: whether Settings shows a feature (config.toml hide = [...]); a hidden view drops its tab
const on = id => !(prefs?.hide || []).includes(id);
function applyNav() {
  document.querySelectorAll('nav [data-tab]').forEach(b => (b.hidden = !on('view.' + b.dataset.tab)));
  $('#presets').hidden = !on('range.presets');
  document.documentElement.classList.toggle('press', on('ui.press'));
}

const phone = () => matchMedia('(max-width: 860px)').matches;
function show(tab) {
  document.querySelectorAll('nav [data-tab]').forEach(b => b.classList.toggle('on', b.dataset.tab === tab));
  document.querySelectorAll('main > section').forEach(s => (s.hidden = s.id !== tab));
  if (tab === 'graph') drawGraph();
  if (tab === 'live') pollLive();
  if (tab === 'settings') drawLog();
  if (phone()) document.querySelector(`nav [data-tab="${tab}"]`)?.scrollIntoView({ block: 'nearest', inline: 'center' });
}
document.querySelectorAll('nav [data-tab]').forEach(b => (b.onclick = () => show(b.dataset.tab)));

// askBtn: copies `csviz ask AREA`, which starts Claude Code on that view's data to suggest improvements
const askCmd = (area, id) => esc(['csviz ask', area, id].filter(Boolean).join(' '));
const askBtn = (area, id) => `<p class="ask"><button class="btn" data-ask="${askCmd(area, id)}" data-label="Ask Claude for improvements" title="Copies a command that starts Claude Code on this view's data (written to a file it reads) and asks it for 3 to 5 concrete improvements: a CLAUDE.md line, a skill, a permission rule, a model choice. Paste it in a terminal.">Ask Claude for improvements</button></p>`;
// askMini: the same for one section, beside its heading; Claude gets only that section's data
const askMini = area => ` <button class="btn link" data-ask="${askCmd(area)}" data-label="Ask Claude" title="Copies a command that starts Claude Code on this section's data alone and asks how to improve it. Paste it in a terminal.">Ask Claude</button>`;

document.addEventListener('click', e => {
  const ask = e.target.closest('button[data-ask]');
  if (ask) {
    const done = t => { ask.textContent = t; setTimeout(() => (ask.textContent = ask.dataset.label), 2500); };
    return void (navigator.clipboard?.writeText(ask.dataset.ask).then(() => done('Copied: paste it in a terminal'), () => done(ask.dataset.ask)) ?? done(ask.dataset.ask));
  }
  const a = e.target.closest('[data-file]'), na = e.target.closest('a[data-note]'), sa = e.target.closest('a[data-sid]'), tr = e.target.closest('tr[data-id]');
  if (a) { e.preventDefault(); openFile(a.dataset.file); }
  else if (na) { e.preventDefault(); openNote(na.dataset.note); }
  else if (sa) { e.preventDefault(); openSession(sa.dataset.sid); }
  else if (tr) openSession(tr.dataset.id);
  else if (e.target.closest('tr[data-task]')) { $('#q').value = 'task:' + e.target.closest('tr[data-task]').dataset.task; rowLimit = 200; drawSessions(); show('overview'); }
  else if (e.target.closest('tr[data-skill]')) { $('#q').value = e.target.closest('tr[data-skill]').dataset.skill; rowLimit = 200; drawSessions(); show('overview'); }
});

// Clickable rows and SVG cells carry tabindex; Enter or Space clicks them
const KEYED = 'tr[data-id], tr[data-skill], tr[data-task], rect[data-day], rect[data-sid]';
document.addEventListener('keydown', e => {
  if ((e.key === 'Enter' || e.key === ' ') && e.target.matches?.(KEYED)) { e.preventDefault(); e.target.dispatchEvent(new MouseEvent('click', { bubbles: true })); }
});
new MutationObserver(() => document.querySelectorAll(KEYED + ':not([tabindex])').forEach(el => (el.tabIndex = 0)))
  .observe(document.querySelector('main'), { childList: true, subtree: true });

// Clear filters is greyed out while nothing is filtered
const filtered = () => !!(rng() || $('#q').value || $('#proj').value || $('#gq').value);
const clearState = () => ($('#clear').disabled = !filtered());

async function load() {
  $('main').setAttribute('aria-busy', 'true');
  try { await load1(); } finally { $('main').removeAttribute('aria-busy'); }
}
async function load1() {
  $('#range').classList.toggle('set', !!rng());
  clearState();
  if (on('range.url')) history.replaceState(null, '', rng() ? '#' + rng() : location.pathname + location.search);
  document.querySelectorAll('#presets button').forEach(b => b.classList.toggle('on', !$('#to').value && $('#from').value === presetFrom(b.dataset.days)));
  sessions = await api(withRng('/api/sessions'));
  const st = stats = await api(withRng('/api/stats'));
  $('#status').innerHTML = spans([
    `${sessions.length} sessions`,
    `${st.sync.Parsed} imported`,
    st.sync.Archived ? `${st.sync.Archived} archived` : '',
    `loaded in ${Math.round(st.took / 1e6)} ms`,
    ...(st.warnings || []).map(w => `<span class="err">${esc(w)}</span>`),
  ]);
  const projects = [...new Set(sessions.map(s => s.project))].sort();
  $('#proj').innerHTML = '<option value="">All projects</option>' + projects.map(p => `<option value="${esc(p)}">${esc(base(p))}</option>`).join('');
  const first = sessions.map(s => s.start).sort()[0], linked = sessions.filter(s => s.notes).length;
  $('#hero').innerHTML = sessions.length
    ? `<b>${sessions.length}</b> sessions since ${esc(new Date(first).toLocaleDateString([], { day: 'numeric', month: 'long' }))}. <b>${usd(sessions.reduce((a, s) => a + s.cost, 0))}</b> spent, <b>${linked}</b> linked to your notes.`
    : 'No sessions yet. Run a harness and import its sessions.';
  $('#heatmap').hidden = !on('sessions.heatmap');
  drawHeatmap(st.byDay || []);
  drawSessions();
  drawCost(st);
  drawTools(st);
  drawExplore(st);
  drawInsights(st);
  applyNav();
  if (sg) { sg.kill(); sg = null; }
  els = null;
  if (!$('#graph').hidden) drawGraph();
  if (curNote) openNote(curNote, true);
}

// On phones the date range lives in a "Dates" panel; close it once a choice applies.
const closeRange = () => { if (phone()) $('#rangedrop').open = false; };
if (phone()) $('#rangedrop').open = false;
// The header's dates apply to every view but Live and Session; Clear also empties the search boxes.
$('#from').onchange = $('#to').onchange = () => { hitsFor = ''; closeRange(); load(); };
// presetFrom: the From date of a quick range, "month" or a number of days ending today
const presetFrom = v => { const d = new Date(); if (v === 'month') d.setDate(1); else d.setDate(d.getDate() - +v + 1); return d.toLocaleDateString('sv'); };
$('#presets').onclick = e => { const b = e.target.closest('[data-days]'); if (!b) return; $('#from').value = presetFrom(b.dataset.days); $('#to').value = ''; hitsFor = ''; closeRange(); load(); };
// range.url: a link with #from=…&to=… opens on those dates
function fromHash() { const h = new URLSearchParams(location.hash.slice(1)); $('#from').value = h.get('from') || ''; $('#to').value = h.get('to') || ''; }
fromHash();
addEventListener('hashchange', () => { fromHash(); hitsFor = ''; load(); });
$('#clear').onclick = () => {
  for (const id of ['#from', '#to', '#q', '#proj', '#gq']) $(id).value = '';
  hitsFor = ''; rowLimit = 200; closeRange(); load();
};

function drawHeatmap(byDay) {
  const counts = Object.fromEntries(byDay.map(d => [d.Key, d.Sessions]));
  const max = Math.max(1, ...byDay.map(d => d.Sessions));
  const end = new Date(); end.setHours(0, 0, 0, 0);
  const start = new Date(end); start.setDate(start.getDate() - 7 * 25 - end.getDay());
  const x0 = 22;
  let cells = ['Mon', 'Wed', 'Fri'].map((d, i) => `<text x="0" y="${(2 * i + 1) * 14 + 9}">${d}</text>`).join('');
  for (let d = new Date(start), i = 0; d <= end; d.setDate(d.getDate() + 1), i++) {
    const key = d.toLocaleDateString('sv'), n = counts[key] || 0;
    const lvl = n ? Math.ceil((4 * n) / max) : 0;
    cells += `<rect x="${x0 + Math.floor(i / 7) * 14}" y="${d.getDay() * 14}" width="12" height="12" rx="2" class="l${lvl}"${n ? ` data-day="${key}"` : ''}><title>${key}: ${n} session${n === 1 ? '' : 's'}</title></rect>`;
  }
  $('#heatmap').innerHTML = `<svg viewBox="0 0 ${x0 + 26 * 14} ${7 * 14}" role="img" aria-label="Sessions per day over the last 26 weeks. Click a day to filter the list.">${cells}</svg>${scale('0', `${max} session${max === 1 ? '' : 's'} a day`)}`;
  $('#heatmap').onclick = e => { const day = e.target.dataset?.day; if (day) { $('#q').value = day; drawSessions(); clearState(); } };
}

// Only `rowLimit` rows are drawn; thousands of table rows make the window slow to open.
let rowLimit = 200, hits = {}, hitsFor = '', searchT = 0;
function drawSessions() {
  const q = $('#q').value.toLowerCase(), p = $('#proj').value;
  // 3+ letters also search prompts on the server; the list redraws when the answer comes back
  if (on('sessions.search') && q.length >= 3 && hitsFor !== q) {
    clearTimeout(searchT);
    searchT = setTimeout(() => api(withRng('/api/search?q=' + encodeURIComponent(q))).then(r => {
      if ($('#q').value.toLowerCase() !== q) return;
      hits = Object.fromEntries(r.map(h => [h.id, h.snippets || []])); hitsFor = q; drawSessions();
    }), 200);
  }
  const inPrompts = on('sessions.search') && q.length >= 3 && hitsFor === q ? hits : {};
  const rows = sessions.filter(s => (!p || s.project === p) && (!q || inPrompts[s.id] || `${s.title} ${s.project} ${s.start} ${s.model} ${s.harness} ${HARNESS[s.harness] || ''} ${s.machine || ''} ${(s.skills || []).join(' ')} ${s.task} ${(s.tasks || []).map(k => 'task:' + k).join(' ')}`.toLowerCase().includes(q)));
  if (!rows.length) { $('#sessions').innerHTML = '<tr><td class="dim">No sessions match. Clear the filter to see all.</td></tr>'; return; }
  const mcol = on('sessions.model'), tcol = on('sessions.task');
  // mline: the mobile card's meta line (CSS hides it on the desktop table)
  const mline = s => [s.machine ? `@${s.machine}` : '', base(s.project), tcol && s.task ? s.task : '', mcol ? shortModel(s.model) : '', dur(s.durationSec),
    `${s.tools} tool${s.tools === 1 ? '' : 's'}${s.errors ? `, ${s.errors} failed` : ''}`, s.notes ? `${s.notes} notes` : ''].filter(Boolean).join(' · ');
  $('#sessions').innerHTML = `<thead><tr><th>Start</th><th>Project</th><th>Title</th>${tcol ? `<th title="${esc(SHELP.task)}">Task</th>` : ''}${mcol ? '<th>Model</th>' : ''}<th class="num">Duration</th><th class="num">Cost</th><th class="num">Tools</th><th class="num">Notes</th></tr></thead><tbody>` +
    rows.slice(0, rowLimit).map(s => `<tr data-id="${esc(s.id)}"><td class="c-start">${esc(s.start)}</td><td class="mi">${esc(base(s.project))}</td><td class="c-title">${esc(s.title)}${s.archived ? ' <span class="tag">archived</span>' : ''}${harnessTag(s.harness)}${machineTag(s.machine)}${mcol ? skillTags(s.skills) : ''}<small class="mline">${esc(mline(s))}</small>${(inPrompts[s.id] || []).map(t => `<small class="snip">${esc(t)}</small>`).join('')}</td>${tcol ? `<td class="mi">${esc(s.task)}</td>` : ''}${mcol ? `<td class="mi">${esc(shortModel(s.model))}</td>` : ''}` +
      `<td class="num mi">${dur(s.durationSec)}</td><td class="num c-cost">${usd(s.cost)}</td><td class="num mi">${s.tools}${s.errors ? ` <span class="err">${s.errors} failed</span>` : ''}</td><td class="num mi">${s.notes || ''}</td></tr>`).join('') +
    (rows.length > rowLimit ? `<tr><td colspan="9"><button class="btn link" id="more">Show the next ${Math.min(500, rows.length - rowLimit)} of ${rows.length - rowLimit} more sessions</button></td></tr>` : '') + '</tbody>';
  if ($('#more')) $('#more').onclick = e => { e.stopPropagation(); rowLimit += 500; drawSessions(); };
}
$('#q').oninput = $('#proj').onchange = () => { rowLimit = 200; drawSessions(); clearState(); };

// model ids without the "claude-" prefix; skills as tags, capped so a busy session stays one line
const shortModel = m => (m || '').replace(/^claude-/, '');
const skillTags = (sk = []) => (sk || []).slice(0, 3).map(k => ` <span class="tag">/${esc(k)}</span>`).join('') + ((sk || []).length > 3 ? ` <span class="tag">+${sk.length - 3}</span>` : '');
// harnesses: Claude Code sessions carry no tag (they are the bulk); the others stand out
const HARNESS = { claude: 'Claude Code', opencode: 'OpenCode', pi: 'pi' };
const harnessTag = h => !h || h === 'claude' ? '' : ` <span class="tag harness" title="${esc(SHELP.harness)}">${esc(HARNESS[h] || h)}</span>`;
// machine tag: sessions from a peer csviz server; empty machine is this machine
const machineTag = m => !m ? '' : ` <span class="tag machine" title="${esc(SHELP.machine)}">${esc(m)}</span>`;

// SHELP: hover text for the Session view, what each figure means and how it is worked out.
// The Herdr mod has the same list (herdr/csviz/main.js); change both.
const SHELP = {
  harness: 'The coding harness the session ran in: Claude Code, OpenCode or pi. Filter the list with its name, e.g. opencode',
  machine: 'The machine the session ran on. This server\'s own sessions have no tag; peer servers (config.toml peers) show their short host name, e.g. homelab',
  project: 'The folder the harness ran in, or the project set by hand in this view (Project box), which every import keeps',
  start: 'When the first message of the session was written',
  duration: 'Time from the first message to the last, idle time included',
  cost: 'Estimated API price: tokens of every turn, subagents included, times the model\'s price per million tokens. Models with no known price count the cost the harness reported (OpenCode, pi), or $0',
  tokens: 'Every token billed: input + output + cache writes + cache reads, subagents included',
  cache: 'Cache reads ÷ all input (new input + cache reads + cache writes). Cache reads cost about a tenth of new input, so higher is cheaper',
  resume: 'Command that reopens this session in its harness, from its folder',
  context: 'Tokens sent to the model on each turn (input + cache reads + cache writes): how full the context window was. Main session only',
  costLine: 'Running total of the main session\'s turns. Subagent turns are left out, so it can end below the cost above',
  replay: 'Drag to rewind: the timeline and chart stop at that moment',
  turns: 'A turn is one model reply. Counts and cost here are the main session\'s turns up to that moment',
  tools: 'Show every tool call (Read, Bash, Edit…) between the prompts; failed ones are red',
  pcost: 'Cost of every turn from this prompt to the next one, subagents included',
  tdur: 'How long the tool call took, from the call to its result',
  sub: 'A subagent the session started: its own prompts and tool calls. Click to open',
  notes: 'Vault notes linked to this session, touched first',
  read: 'Touched: a Read tool call in this session opened this note',
  edited: 'Touched: this session edited this note',
  written: 'Touched: this session wrote this note',
  mentioned: 'Touched: a tool call (search, Bash…) named this note’s path without reading or changing it',
  related: 'Topic match: the note’s title, an alias or its tags appear in the session title or first 20 prompts. Title or alias scores 3, each tag 1; 3 or more links it. A guess, not proof',
  topics: 'Tags (#) and folders (/) of the linked notes',
  relatedSessions: 'Other sessions linked to the same notes, most shared notes first',
  task: 'Task type from tasks.toml: a skill it ran scores 3, its project 2, a type\'s word in the title 2, in the first 3 prompts 1. The highest score of 2 or more wins; a type set by hand wins over all of it. Filter with task:<id>',
};
const tip = (text, key) => `<span title="${esc(SHELP[key])}">${text}</span>`;

// timeline: prompts, tool calls and subagents in time order; pc is each prompt's cost (top level only).
// Every event carries data-t (ms) so the replay slider can hide what came later.
function timeline(s, pc) {
  const at = t => `data-t="${Date.parse(t) || 0}"`;
  const items = [
    ...(s.Prompts || []).map((p, i) => ({ t: p.Time, html: `<div class="ev prompt" ${at(p.Time)}><time>${hms(p.Time)}</time><p>${esc(p.Text)}${pc && on('session.cost') ? ` <small class="pcost" title="${SHELP.pcost}">${usd(pc[i] || 0)}</small>` : ''}</p></div>` })),
    ...(s.Tools || []).map(c => ({ t: c.Start, html: `<div class="ev tool${c.IsError ? ' error' : ''}" ${at(c.Start)}><time>${hms(c.Start)}</time><div><b>${esc(c.Name)}</b> <small class="dim" title="${SHELP.tdur}">${(c.Duration / 1e9).toFixed(1)}s${c.IsError ? ', failed' : ''}</small> <code>${esc(c.Summary)}</code>${c.Error ? `<br><small class="err">${esc(c.Error)}</small>` : ''}</div></div>` })),
    ...(s.Subagents || []).map(sub => ({ t: sub.Start, html: `<details class="sub" ${at(sub.Start)}><summary title="${esc(SHELP.sub)}">Subagent: ${esc(sub.Title || sub.ID)} (${(sub.Tools || []).length} tool calls)</summary>${timeline(sub)}</details>` })),
  ];
  return '<div class="tl">' + items.sort((a, b) => Date.parse(a.t) - Date.parse(b.t)).map(i => i.html).join('') + '</div>';
}

// contextChart: tokens sent per turn (the context size) as an area, cost so far as a line, both over time
function contextChart(turns, tc) {
  if (!turns.length) return '';
  const W = 720, H = 140, P = 4;
  const ts = turns.map(t => Date.parse(t.Time)), t0 = ts[0], t1 = Math.max(ts.at(-1), t0 + 1);
  const ctx = turns.map(t => t.Usage.Input + t.Usage.CacheRead + t.Usage.CacheWrite5m + t.Usage.CacheWrite1h);
  let run = 0; const cum = tc.map(c => (run += c));
  const mx = Math.max(1, ...ctx), mc = Math.max(1e-9, run);
  const x = t => P + ((t - t0) / (t1 - t0)) * (W - 2 * P), y = (v, m) => H - P - (v / m) * (H - 2 * P);
  const area = `M${x(ts[0])},${H - P} ` + ts.map((t, i) => `L${x(t)},${y(ctx[i], mx)}`).join(' ') + ` L${x(ts.at(-1))},${H - P}Z`;
  const line = ts.map((t, i) => `${i ? 'L' : 'M'}${x(t)},${y(cum[i], mc)}`).join(' ');
  return `<figure class="ctx"><svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img" aria-label="Context size per turn, up to ${tok(mx)} tokens, and cost so far, ${usd(run)}">
    <path d="${area}" class="area"><title>${esc(SHELP.context)}</title></path><path d="${line}" class="line"><title>${esc(SHELP.costLine)}</title></path><line id="rmark" class="mark" x1="-10" x2="-10" y1="0" y2="${H}"/></svg>
    <figcaption>${tip(`<i class="sw area"></i>Context sent per turn, peak ${tok(mx)} tokens`, 'context')} ${tip(`<i class="sw line"></i>Cost so far, ${usd(run)}`, 'costLine')} <span id="rinfo" class="dim"></span></figcaption></figure>`;
}

// replay hides events after the slider's time and moves the chart's marker there
function replay(d, v) {
  const s = d.session, turns = s.Turns || [];
  const t0 = Date.parse(s.Start), t1 = Math.max(Date.parse(s.End), t0 + 1), T = t0 + (v / 1000) * (t1 - t0);
  document.querySelectorAll('#session .tl > [data-t]').forEach(e => (e.hidden = v < 1000 && +e.dataset.t > T));
  let cost = 0, n = 0;
  turns.forEach((t, i) => { if (Date.parse(t.Time) <= T) { cost += d.turnCost[i] || 0; n++; } });
  const m = $('#rmark'), svgW = 720;
  if (m) { const xx = 4 + ((T - Date.parse(turns[0]?.Time || s.Start)) / Math.max(1, Date.parse(turns.at(-1)?.Time || s.End) - Date.parse(turns[0]?.Time || s.Start))) * (svgW - 8); m.setAttribute('x1', xx); m.setAttribute('x2', xx); }
  $('#rlabel').textContent = v < 1000 ? `${new Date(T).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}: ${n} turns, ${usd(cost)} so far` : 'Whole session';
}

// taskBox: the session's task type, why it got it, and a picker to set it by hand. The word chips
// are title words no type lists yet; added to the picked type, the rules find similar sessions.
const STOP = new Set('this that with from into have what when where which your about there their them then than they will would should could some also just like make made need want'.split(' '));
function taskBox(d, id) {
  const t = d.task, why = (t.why || []).length;
  const known = new Set((t.types || []).flatMap(x => x.alt || []));
  const chips = [...new Set((d.summary.title || '').toLowerCase().split(/[^\p{L}\p{N}-]+/u))].filter(w => w.length > 3 && !STOP.has(w) && !known.has(w)).slice(0, 6);
  return `<h3 title="${esc(SHELP.task)}">Task</h3><p>${why ? `${esc(t.label)} <small class="dim">${t.why.map(esc).join(', ')}</small>` : '<span class="dim">No task type matched</span>'}` +
    (t.byHand ? `<br><small class="dim">The rules said: ${t.auto ? `${esc(t.auto)} (${(t.autoWhy || []).map(esc).join(', ')})` : 'no type'}</small>` : '') +
    ((t.also || []).length ? `<br><small class="dim">Also: ${t.also.map(esc).join(', ')}</small>` : '') + `</p>
    <form id="tform" class="tform"><label>Type <select id="tpick" aria-label="Task type for this session"><option value="">By the rules</option>${(t.types || []).map(x =>
      `<option value="${esc(x.id)}" ${t.byHand && x.id === t.primary ? 'selected' : ''}>${esc(x.label || x.id)}</option>`).join('')}</select></label>
    <label>Words that should have matched <input id="twords" placeholder="e.g. traceback, flaky" aria-label="Words to add to the picked type"></label>
    ${chips.length ? `<p class="chips">${chips.map(w => `<button type="button" class="tag" data-word="${esc(w)}" title="Add to the words">+ ${esc(w)}</button>`).join(' ')}</p>` : ''}
    <button class="btn">Save type</button> <small id="tmsg" class="dim" role="status"></small></form>`;
}

// projBox: the session's project, with a field to correct it; config.toml keeps the correction
function projBox(d) {
  const cwd = d.session.Cwd || '', projects = [...new Set(sessions.map(s => s.project))].sort();
  return `<h3 title="${esc(SHELP.project)}">Project</h3>${cwd ? `<p><small class="dim">Set by hand; ran in ${esc(cwd)}</small></p>` : ''}
    <form id="pform" class="tform"><label>Project <input id="ppick" list="plist" value="${esc(d.summary.project)}" aria-label="Project for this session"></label>
    <datalist id="plist">${projects.map(p => `<option value="${esc(p)}">`).join('')}</datalist>
    <span><button class="btn">Save project</button>${cwd ? ' <button type="button" class="btn" id="preset">Back to the folder it ran in</button>' : ''}</span> <small id="pmsg" class="dim" role="status"></small></form>`;
}

async function openSession(id) {
  const d = await api('/api/session?id=' + encodeURIComponent(id));
  const sm = d.summary;
  const notes = d.notes.map(n => `<li><a href="#" data-note="${esc(n.id)}">${esc(n.title)}</a> <span class="tag ${esc(n.kind)}" title="${esc((SHELP[n.kind] || '') + (n.kind === 'related' ? `. Score: ${n.score}` : ''))}">${n.kind === 'related' ? 'topic match' : esc(n.kind)}</span> <button class="btn link" data-file="${esc(n.id)}">Open</button><br><small class="dim">${esc(n.vault)}/${esc(n.rel)}</small></li>`).join('') || '<li class="dim">No vault notes linked</li>';
  const related = d.related.map(r => `<li><a href="#" data-sid="${esc(r.id)}">${esc(r.title)}</a> <small class="dim">${esc(r.start)}</small></li>`).join('') || '<li class="dim">None share a note</li>';
  const topics = (d.topics || []).map(t => `<span class="tag">${esc(t)}</span>`).join(' ') || '<span class="dim">None</span>';
  $('#session').innerHTML = `<h2>${esc(sm.title)}${sm.archived ? ' <span class="tag">archived</span>' : ''}</h2>
    <p class="meta">${[tip(esc(HARNESS[sm.harness] || sm.harness || 'Claude Code'), 'harness'), sm.machine ? tip('@' + esc(sm.machine), 'machine') : '', tip(esc(sm.project), 'project'), tip(esc(sm.start), 'start'), tip(dur(sm.durationSec), 'duration'), tip(usd(sm.cost), 'cost'), tip(`${tok(sm.tokens)} tokens`, 'tokens'), tip(`${(sm.cacheHit * 100).toFixed(0)}% cache hits`, 'cache')].filter(Boolean).join('')}</p>
    <p class="resume"><code id="rcmd" title="${esc(SHELP.resume)}">${esc(d.resume)}</code><button class="btn" id="rcopy" title="Copy it to the clipboard, then paste it in a terminal">Copy resume command</button> <button class="btn" id="savenote" title="Write this session (prompts with their cost, task type, linked notes) as a Markdown note in your first vault's csviz/sessions folder">Save as a vault note</button> <small class="dim" id="notemsg"></small></p>
    ${askBtn('session', id)}
    ${on('session.context') ? contextChart(d.session.Turns || [], d.turnCost || []) : ''}
    ${on('session.replay') ? `<p class="replay"><label title="${esc(SHELP.replay)}">Replay <input type="range" id="rslider" min="0" max="1000" value="1000" aria-label="Replay the session up to a point in time"></label> <span id="rlabel" class="dim" title="${esc(SHELP.turns)}">Whole session</span></p>` : ''}
    <div class="cols"><div><label title="${esc(SHELP.tools)}"><input type="checkbox" id="showtools"> Show tool calls (${(d.session.Tools || []).length})</label>${timeline(d.session, d.promptCost)}</div>
    <aside>${projBox(d)}${on('sessions.task') ? taskBox(d, id) : ''}<h3 title="${esc(SHELP.notes)}">Vault notes</h3><ul>${notes}</ul>${on('session.related') ? `<h3 title="${esc(SHELP.topics)}">Topics</h3><p>${topics}</p><h3 title="${esc(SHELP.relatedSessions)}">Related sessions</h3><ul>${related}</ul>` : ''}</aside></div>`;
  const setProj = async project => {
    $('#pmsg').textContent = 'Saving…';
    try { await api('/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project_override: { session: id, project } }) }); await load(); openSession(id); }
    catch (err) { $('#pmsg').textContent = 'Not saved: ' + err.message; }
  };
  $('#pform').onsubmit = e => { e.preventDefault(); setProj($('#ppick').value); };
  if ($('#preset')) $('#preset').onclick = () => setProj('');
  if ($('#rslider')) $('#rslider').oninput = e => replay(d, +e.target.value);
  if ($('#tform')) {
    $('#tform').onclick = e => { const w = e.target.closest('[data-word]'); if (w) { const i = $('#twords'); i.value = [i.value, w.dataset.word].filter(Boolean).join(', '); w.remove(); } };
    $('#tform').onsubmit = async e => {
      e.preventDefault();
      const type = $('#tpick').value, add_words = type ? $('#twords').value.split(',') : [];
      $('#tmsg').textContent = 'Saving…';
      try { await api('/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ task_override: { session: id, type, add_words } }) }); await load(); openSession(id); api('/api/settings').then(drawSettings); }
      catch (err) { $('#tmsg').textContent = 'Not saved: ' + err.message; }
    };
  }
  $('#rcopy').onclick = () => copy(d.resume, $('#rcopy'));
  $('#savenote').onclick = () => { $('#notemsg').textContent = 'Saving…'; api('/api/session-note', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ID: id }) }).then(r => ($('#notemsg').textContent = 'Saved: ' + r.path), e => ($('#notemsg').textContent = 'Not saved: ' + e.message)); };
  $('#showtools').onchange = e => $('#session').classList.toggle('tools', e.target.checked);
  $('#session').classList.remove('tools');
  show('session');
  window.scrollTo(0, 0);
}

// copy puts text on the clipboard; where the page may not (plain http), it selects it to copy by hand
function copy(text, btn) {
  const done = () => { btn.textContent = 'Copied'; setTimeout(() => (btn.textContent = 'Copy resume command'), 1500); };
  navigator.clipboard?.writeText(text).then(done, select) ?? select();
  function select() { getSelection().selectAllChildren($('#rcmd')); btn.textContent = 'Press Ctrl+C'; }
}

const touchedOnly = ss => ss.filter(s => s.kind !== 'related');

// Note: every session linked to one note, newest first
async function openNote(id, stay) {
  let d;
  curNote = id;
  try { d = await api(withRng('/api/note?id=' + encodeURIComponent(id))); }
  catch (e) { $('#status').textContent = 'Could not load note: ' + e.message; return; }
  const kinds = d.sessions.reduce((a, s) => (a[s.kind === 'related' ? 'related' : 'touched']++, a), { touched: 0, related: 0 });
  $('#note').innerHTML = `<h2>${esc(d.title)}</h2>
    <p class="meta">${spans([esc(d.vault + '/' + d.rel), `${d.sessions.length} session${d.sessions.length === 1 ? '' : 's'}`, `${kinds.touched} touched it`, `${kinds.related} topic match${kinds.related === 1 ? '' : 'es'}`])}</p>
    ${on('note.totals') && d.sessions.length ? `<div class="tiles"><div><small>Time in sessions that touched it</small><b>${dur(touchedOnly(d.sessions).reduce((a, s) => a + s.durationSec, 0))}</b></div><div><small>Their cost</small><b>${usd(touchedOnly(d.sessions).reduce((a, s) => a + s.cost, 0))}</b></div><div><small>With topic matches</small><b>${dur(d.sessions.reduce((a, s) => a + s.durationSec, 0))}, ${usd(d.sessions.reduce((a, s) => a + s.cost, 0))}</b></div></div>` : ''}
    <p><button class="btn" data-file="${esc(d.id)}">Open note</button> ${(d.topics || []).map(t => `<span class="tag">${esc(t)}</span>`).join(' ')}</p>
    ${d.sessions.length ? `<table><thead><tr><th>Start</th><th>Project</th><th>Title</th><th>Link</th><th class="num">Cost</th></tr></thead><tbody>${d.sessions.map(s =>
      `<tr data-id="${esc(s.id)}"><td>${esc(s.start)}</td><td>${esc(base(s.project))}</td><td>${esc(s.title)}</td><td><span class="tag ${esc(s.kind)}">${esc(s.kind === 'related' ? 'topic match' : s.kind)}</span></td><td class="num">${usd(s.cost)}</td></tr>`).join('')}</tbody></table>`
      : `<p class="dim">No session links to this note${rng() ? ' in these dates' : ''}.</p>`}`;
  if (stay) return;
  show('note');
  window.scrollTo(0, 0);
}

// Live: sessions written to in the last 30 minutes, read every 3 s while the tab is open
let liveT = 0;
async function pollLive() {
  clearTimeout(liveT);
  if ($('#live').hidden) return;
  try { drawLive(await api('/api/live')); } catch (e) { $('#live').innerHTML = `<p class="err">Could not read live sessions: ${esc(e.message)}</p>`; }
  liveT = setTimeout(pollLive, 3000);
}
// burn: the session's average spend per hour so far, the rate it would keep if it carried on
function burn(r) {
  const h = (Date.now() - Date.parse(r.start.replace(' ', 'T'))) / 3.6e6;
  return h > 0.05 && r.cost > 0 ? `<b title="Average since it started">${usd(r.cost / h)}/hour</b>` : '';
}
function drawLive(rows) {
  const ago = s => s < 60 ? 'just now' : dur(s) + ' ago';
  const fresh = rows.filter(r => !r.imported).length;
  $('#live').innerHTML = `<h2>Live</h2><p class="dim">Sessions written to in the last 30 minutes, updated every 3 seconds.</p>
    <p><button class="btn" id="rebuild">Import and rebuild graph</button> <span class="dim">${fresh ? `${fresh} not in the Sessions list or graph yet.` : 'All of these are imported.'}</span></p>
    ${rows.map(r => `<div class="live${r.idleSec < 90 ? ' on' : ''}">
      <p><b>${r.idleSec < 90 ? '<i class="pulse"></i>Working' : 'Idle ' + ago(r.idleSec)}</b> ${r.imported ? `<a href="#" data-sid="${esc(r.id)}">${esc(r.title)}</a>` : esc(r.title)}${harnessTag(r.harness)} <small class="dim">${esc(base(r.project))}</small></p>
      <p class="meta">${spans([usd(r.cost), `${tok(r.tokens)} tokens`, `${r.turns} turns`, `${r.tools} tool calls`, r.errors ? `<span class="err">${r.errors} failed</span>` : '', `started ${esc(r.start.slice(11))}`, `last write ${esc(r.active)}`, on('live.burn') ? burn(r) : ''])}</p>
      ${r.lastPrompt ? `<p class="lp">${esc(r.lastPrompt.slice(0, 300))}</p>` : ''}
      ${r.lastTool ? `<p><code>${esc(r.lastTool.slice(0, 160))}</code></p>` : ''}</div>`).join('') || '<p class="dim">No session is running. Start a harness and it shows up here within a few seconds.</p>'}`;
  $('#rebuild').onclick = async () => {
    $('#rebuild').disabled = true; $('#rebuild').textContent = 'Importing…';
    try { await api('/api/refresh', { method: 'POST' }); await load(); show('graph'); }
    catch (e) { $('#status').textContent = 'Import failed: ' + e.message; $('#rebuild').disabled = false; }
  };
}

function bars(data, label, value, fmt) {
  const max = Math.max(1e-9, ...data.map(value));
  return '<div class="bars">' + data.map(d => `<div class="row" title="${esc(label(d))}: ${fmt(value(d))}"><span>${esc(label(d))}</span><i style="width:${(100 * value(d)) / max}%"></i><b>${fmt(value(d))}</b></div>`).join('') + '</div>';
}

const pct = v => (v * 100).toFixed(0) + '%';
const cacheHit = u => (u.CacheRead || 0) / ((u.Input || 0) + (u.CacheRead || 0) + (u.CacheWrite5m || 0) + (u.CacheWrite1h || 0) || 1);

// hoursMap: weekday rows (Monday first) by hour columns, shaded by cost
function hoursMap(h) {
  if (!h) return '';
  const days = [1, 2, 3, 4, 5, 6, 0], names = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
  const mx = Math.max(1e-9, ...h.Cost.flat()), x0 = 30;
  let out = [0, 6, 12, 18].map(hr => `<text x="${x0 + hr * 14}" y="9">${hr}:00</text>`).join('');
  days.forEach((d, r) => {
    out += `<text x="0" y="${22 + r * 14}">${names[d]}</text>`;
    for (let hr = 0; hr < 24; hr++) {
      const c = h.Cost[d][hr], lvl = c ? Math.ceil((4 * c) / mx) : 0;
      out += `<rect x="${x0 + hr * 14}" y="${13 + r * 14}" width="12" height="12" rx="2" class="l${lvl}"><title>${names[d]} ${hr}:00: ${usd(c)}, ${h.Turns[d][hr]} turns</title></rect>`;
    }
  });
  return `<div class="hours"><svg viewBox="0 0 ${x0 + 24 * 14} ${13 + 7 * 14}" role="img" aria-label="Cost by weekday and hour">${out}</svg>${scale('$0', usd(mx) + ' an hour')}</div>`;
}

function drawCost(st) {
  const byDay = st.byDay || [], byProject = [...(st.byProject || [])].sort((a, b) => b.Cost - a.Cost);
  const total = byDay.reduce((a, d) => a + d.Cost, 0);
  const u = byDay.reduce((a, d) => { for (const k in d.Usage) a[k] = (a[k] || 0) + d.Usage[k]; return a; }, {});
  const hit = (u.CacheRead || 0) / ((u.Input || 0) + (u.CacheRead || 0) + (u.CacheWrite5m || 0) + (u.CacheWrite1h || 0) || 1);
  $('#cost').innerHTML = askBtn('cost') + `<div class="tiles"><div><small>Total cost</small><b>${usd(total)}</b></div><div><small>Output tokens</small><b>${tok(u.Output || 0)}</b></div><div><small>Input served from cache</small><b>${(hit * 100).toFixed(0)}%</b></div></div>
    ${on('cost.day') ? `<h3>Cost per day, last 30 days with sessions${askMini('cost.day')}</h3>${bars(byDay.slice(-30), d => d.Key, d => d.Cost, usd)}` : ''}
    ${on('cost.cache') ? `<h3>Input served from cache, per day${askMini('cost.cache')}</h3><p class="dim">A drop often follows a change to CLAUDE.md, plugins or hooks.</p>${bars(byDay.slice(-30), d => d.Key, d => cacheHit(d.Usage), pct)}` : ''}
    ${on('cost.hours') ? `<h3>Cost by hour of the week${askMini('cost.hours')}</h3>${hoursMap(st.hours)}` : ''}
    ${on('cost.project') ? `<h3>Cost per project${askMini('cost.project')}</h3>${bars(byProject, d => base(d.Key), d => d.Cost, usd)}` : ''}
    ${on('cost.model') ? `<h3>Cost per model${askMini('cost.model')}</h3>${bars(st.byModel || [], d => `${shortModel(d.Key)} · ${d.Sessions} session${d.Sessions === 1 ? '' : 's'}`, d => d.Cost, usd)}` : ''}
    ${on('cost.prompts') ? `<h3>Most expensive prompts${askMini('cost.prompts')}</h3><p class="dim">Each prompt's cost covers every turn until your next prompt, subagents included.</p><table><thead><tr><th class="num">Cost</th><th>Prompt</th><th>Session</th><th>When</th></tr></thead><tbody>${(st.topPrompts || []).map(p =>
      `<tr data-id="${esc(p.Session)}"><td class="num">${usd(p.Cost)}</td><td>${esc(p.Text.slice(0, 160))}</td><td>${esc(p.Title)}</td><td>${esc(p.Time)}</td></tr>`).join('')}</tbody></table>` : ''}
    ${on('cost.top') ? `<h3>Most expensive sessions${askMini('cost.top')}</h3><table><thead><tr><th class="num">Cost</th><th>Title</th><th>Project</th><th>Start</th></tr></thead><tbody>${(st.top || []).map(s => `<tr data-id="${esc(s.id)}"><td class="num">${usd(s.cost)}</td><td>${esc(s.title)}</td><td>${esc(base(s.project))}</td><td>${esc(s.start)}</td></tr>`).join('')}</tbody></table>` : ''}
    ${st.unpriced?.length ? `<p class="dim">No price for: ${esc(st.unpriced.join(', '))}. Counted as $0; add them under [pricing] in config.toml.</p>` : ''}`;
}

// scale: the legend under a heatmap, its five shades from lo to hi
const scale = (lo, hi) => `<p class="scale" aria-hidden="true">${esc(lo)} ${[0, 1, 2, 3, 4].map(i => `<i style="background:var(--l${i})"></i>`).join('')} ${esc(hi)}</p>`;

// flowMatrix: the most-used tools as rows (from) and columns (to), shaded by how often
function flowMatrix(flow) {
  if (!flow.length) return '<p class="dim">No tool calls yet.</p>';
  const tot = {};
  for (const f of flow) { tot[f.From] = (tot[f.From] || 0) + f.N; tot[f.To] = (tot[f.To] || 0) + f.N; }
  const names = Object.keys(tot).sort((a, b) => tot[b] - tot[a]).slice(0, 10);
  const n = {}; for (const f of flow) n[f.From + '>' + f.To] = f.N;
  const mx = Math.max(...flow.map(f => f.N));
  return `<table class="flow"><thead><tr><th>from \\ to</th>${names.map(t => `<th>${esc(t)}</th>`).join('')}</tr></thead><tbody>${names.map(a => `<tr><th>${esc(a)}</th>${names.map(b => {
    const v = n[a + '>' + b] || 0;
    return `<td class="l${v ? Math.ceil((4 * Math.sqrt(v)) / Math.sqrt(mx)) : 0}" title="${esc(a)} then ${esc(b)}: ${v}">${v || ''}</td>`;
  }).join('')}</tr>`).join('')}</tbody></table>`;
}

function drawTools(st) {
  $('#tools').innerHTML = askBtn('tools') + `<h3>Tool calls${askMini('tools.calls')}</h3><table><thead><tr><th>Tool</th><th class="num">Calls</th><th class="num">Failed</th><th class="num">Median time</th></tr></thead><tbody>${(st.tools || []).map(t =>
    `<tr><td>${esc(t.Name)}</td><td class="num">${t.Calls}</td><td class="num">${t.Errors ? `<span class="err">${t.Errors} (${((100 * t.Errors) / t.Calls).toFixed(0)}%)</span>` : 0}</td><td class="num">${(t.Median / 1e9).toFixed(1)}s</td></tr>`).join('')}</tbody></table>
    ${on('tools.flow') ? `<h3>Tool flow${askMini('tools.flow')}</h3><p class="dim">How often one tool follows another. The diagonal is the same tool again, often a retry.</p>${flowMatrix(st.flow || [])}` : ''}
    ${on('tools.skills') ? `<h3>Skills and slash commands${askMini('tools.skills')}</h3>${(st.skills || []).length ? `<table><thead><tr><th>Skill</th><th class="num">Sessions</th><th class="num">Cost of those sessions</th><th>Last run</th></tr></thead><tbody>${st.skills.map(k =>
      `<tr data-skill="${esc(k.Name)}"><td>/${esc(k.Name)}</td><td class="num">${k.Sessions}</td><td class="num">${usd(k.Cost)}</td><td>${esc(k.Last)}</td></tr>`).join('')}</tbody></table>` : '<p class="dim">No session ran a skill or slash command.</p>'}` : ''}
    ${on('tools.bash') ? `<div class="cols2"><div><h3>Most-run shell commands${askMini('tools.bash')}</h3>${bars(st.bash || [], c => c.Key, c => c.N, String)}</div>
    <div><h3>Most-touched files</h3>${bars(st.files || [], c => c.Key.split('/').slice(-2).join('/'), c => c.N, String)}</div></div>` : ''}`;
}

const HELP = 'Untick a type in the legend to hide it. Scroll to zoom, drag to pan. Click to highlight neighbours, double-click to open. Find: Enter jumps to the first match. Thick line: note touched. Thin line: topic match.';

async function drawGraph() {
  if (!els) { els = await api(withRng('/api/graph')); buildFilters(); }
  $('#ghelp').textContent = bigNote + HELP;
  draw2d();
}


// visible returns the elements left after the filters: sessions by project, notes by
// vault, edges by kind, then drops notes, topics and projects left with no visible edge.
function visible() {
  const v = $('#gv').value, p = $('#gp').value, from = gcut;
  const kinds = new Set([...document.querySelectorAll('#gfilters [data-kind]:checked')].map(c => c.dataset.kind));
  const types = new Set([...document.querySelectorAll('.legend [data-type]:checked')].map(c => c.dataset.type));
  const ok = new Set(els.filter(e => !e.data.source).map(e => e.data).filter(d => !types.has(d.type) ? false :
    d.type === 'session' ? !(p && d.project !== p) && !(from && d.date < from)
      : !(v && d.type === 'note' && d.vault !== v)).map(d => d.id));
  // topic and project edges follow their node type's toggle in the legend
  let edges = els.filter(e => e.data.source && (kinds.has(e.data.kind) || e.data.kind === 'topic' || e.data.kind === 'project') && ok.has(e.data.source) && ok.has(e.data.target));
  // Topics without notes: topics only link to notes, so with notes hidden each session links
  // straight to the topics of its notes (the note's link kind and vault filters still apply)
  if (!types.has('note') && types.has('topic')) {
    const tops = {}, vault = {};
    for (const { data: d } of els) { if (d.kind === 'topic') (tops[d.source] ||= []).push(d.target); else if (d.type === 'note') vault[d.id] = d.vault; }
    const seen = new Set();
    for (const { data: d } of els) {
      if (!kinds.has(d.kind) || !ok.has(d.source) || !tops[d.target] || (v && vault[d.target] !== v)) continue;
      for (const t of tops[d.target]) if (ok.has(t) && !seen.has(d.source + '\n' + t)) { seen.add(d.source + '\n' + t); edges.push({ data: { source: d.source, target: t, kind: 'topic' } }); }
    }
  }
  // Min links: notes and topics need that many visible edges. ponytail: one pass, a note can drop below it once its topics go
  const deg = {}, min = +$('#gmin').value;
  for (const { data: e } of edges) { deg[e.source] = (deg[e.source] || 0) + 1; deg[e.target] = (deg[e.target] || 0) + 1; }
  const keepN = d => d.type === 'session' || (deg[d.id] || 0) >= (d.type === 'project' ? 1 : min);
  let nodes = els.filter(e => !e.data.source && ok.has(e.data.id) && keepN(e.data));
  const shown = new Set(nodes.map(e => e.data.id));
  edges = edges.filter(e => shown.has(e.data.source) && shown.has(e.data.target));
  const q = $('#gq').value.trim().toLowerCase();
  if (!q || !$('#ghide').checked) return { nodes, edges };
  // Hide the rest: matches and their direct neighbours
  const keep = near(new Set(nodes.filter(e => matches(e.data, q)).map(e => e.data.id)), edges);
  nodes = nodes.filter(e => keep.has(e.data.id));
  return { nodes, edges: edges.filter(e => keep.has(e.data.source) && keep.has(e.data.target)) };
}

const matches = (d, q) => `${d.label} ${d.project || ''} ${d.vault || ''}`.toLowerCase().includes(q);
// near adds every node one edge away from ids
function near(ids, edges) {
  const out = new Set(ids);
  for (const { data: e } of edges) { if (ids.has(e.source)) out.add(e.target); if (ids.has(e.target)) out.add(e.source); }
  return out;
}

// find highlights nodes matching the graph search and their neighbours; jump also moves the view to the first
function find(jump) {
  const q = $('#gq').value.trim().toLowerCase();
  if (!q) { hl = null; } else {
    const { nodes, edges } = visible();
    const hit = nodes.filter(e => matches(e.data, q)).map(e => e.data.id);
    hl = near(new Set(hit), edges);
    $('#ghelp').textContent = hit.length ? `${hit.length} match${hit.length === 1 ? '' : 'es'} for “${$('#gq').value.trim()}”. Enter jumps to the first.` : 'Nothing matches. Check the filters above, or clear the search.';
    if (jump && hit.length) {
      if (sg) { const p = sg.getNodeDisplayData(hit[0]); if (p) sg.getCamera().animate({ x: p.x, y: p.y, ratio: 0.25 }, { duration: reduced ? 0 : 600 }); }
    }
  }
  if (!q) $('#ghelp').textContent = bigNote + HELP;
  if (sg) sg.refresh();
}
let findT = 0;
$('#gq').oninput = () => { clearState(); clearTimeout(findT); findT = setTimeout(() => ($('#ghide').checked ? redraw() : find(false)), 200); };
$('#gq').onkeydown = e => { if (e.key === 'Enter') find(true); };
$('#ghide').onchange = () => redraw();
function redraw() { if (!els) return; draw2d(); find(false); }

// Flat graph: Sigma (WebGL) on a graphology graph laid out by ForceAtlas2. Positions are kept by node
// id, so changing a filter moves only the nodes that are new to the view.
let sg = null, fa2 = null, pos = {}, gcut = '';
const FA2 = () => graphologyLibrary.layoutForceAtlas2;
// Labels setting: how many node names Sigma draws at once (hover always shows one)
const LABELS = {
  none: { renderLabels: false },
  few: { labelRenderedSizeThreshold: 10, labelDensity: 0.15 },
  some: { labelRenderedSizeThreshold: 7, labelDensity: 0.5 },
  all: { labelRenderedSizeThreshold: 0, labelDensity: 10 },
};
$('#gmin').onchange = () => redraw();
$('#gspread').onchange = () => { pos = {}; redraw(); }; // a new spread lays every node out again
// graph view settings are kept per browser (or desktop window), like the theme
const GPREFS = '#gview select, #gview input, .legend [data-type], #gfilters [data-kind]';
const gkey = el => el.id || el.dataset.type || el.dataset.kind;
document.addEventListener('change', e => {
  if (!e.target.matches(GPREFS)) return;
  const o = {};
  document.querySelectorAll(GPREFS).forEach(el => (o[gkey(el)] = el.type === 'checkbox' ? el.checked : el.value));
  try { localStorage.setItem('graph', JSON.stringify(o)); } catch { }
});
function loadGraphPrefs() {
  let o = {};
  try { o = JSON.parse(localStorage.getItem('graph')) || {}; } catch { }
  document.querySelectorAll(GPREFS).forEach(el => { const v = o[gkey(el)]; if (v === undefined) return; if (el.type === 'checkbox') el.checked = v; else el.value = v; });
}
$('#glabels').onchange = () => { if (sg) { sg.setSettings({ renderLabels: true, ...LABELS[$('#glabels').value] }); } };
$('#gquiet').onchange = () => sg && sg.refresh();

function draw2d() {
  if (fa2) { fa2.kill(); fa2 = null; }
  if (sg) { sg.getGraph().forEachNode((id, a) => (pos[id] = { x: a.x, y: a.y })); sg.kill(); sg = null; }
  const { nodes, edges } = visible(), G = new graphology.MultiGraph();
  const color = t => css('--' + t), size = d => d.type === 'session' ? 3 + Math.sqrt(Math.min(d.cost || 0, 50)) * 1.6 : d.type === 'project' ? 7 : d.type === 'topic' ? 3 : 4;
  let fresh = 0;
  for (const { data: d } of nodes) {
    const p = pos[d.id] || (fresh++, { x: Math.random() * 100, y: Math.random() * 100 });
    G.addNode(d.id, { ...p, label: d.label, size: size(d), color: color(d.type), d });
  }
  for (const { data: e } of edges) {
    G.addEdge(e.source, e.target, { kind: e.kind, size: e.kind === 'touched' ? 1.8 : 0.5, color: css('--edge') });
  }
  const settings = FA2().inferSettings(G);
  settings.scalingRatio = (settings.scalingRatio || 1) * +$('#gspread').value;
  // small graphs settle at once; big ones lay out in a background worker so the window stays responsive
  if (G.order < 1500) FA2().assign(G, { iterations: fresh ? 300 : 50, settings });
  sg = new Sigma(G, $('#cy'), {
    labelFont: css('--font'), labelSize: 12, labelWeight: '500', labelColor: { color: css('--ink') },
    ...LABELS[$('#glabels').value], stagePadding: 90, zIndex: true, allowInvalidContainer: true, defaultDrawNodeHover: drawHover,
    nodeReducer: (id, a) => !hl || hl.has(id) ? { ...a, zIndex: hl ? 1 : 0 } : { ...a, color: css('--faded'), label: '', zIndex: 0 },
    edgeReducer: (id, a) => hl ? (hl.has(G.source(id)) && hl.has(G.target(id)) ? a : { ...a, hidden: true }) : $('#gquiet').checked ? { ...a, hidden: true } : a,
  });
  if (G.order >= 1500) {
    fa2 = new graphologyLibrary.FA2Layout(G, { settings });
    fa2.start(); setTimeout(() => fa2?.stop(), 4000);
  }
  sg.on('clickNode', ({ node }) => { hl = new Set([node, ...G.neighbors(node)]); sg.refresh(); });
  sg.on('clickStage', () => { hl = null; sg.refresh(); });
  sg.on('doubleClickNode', e => { e.preventSigmaDefault(); openNode(G.getNodeAttribute(e.node, 'd')); });
  sg.on('enterNode', () => ($('#cy').style.cursor = 'pointer'));
  sg.on('leaveNode', () => ($('#cy').style.cursor = ''));
}

// hover label drawn in the page's colours (Sigma's default is a white box, unreadable in dark mode)
function drawHover(ctx, d, s) {
  const size = s.labelSize, pad = 6;
  ctx.font = `600 ${size}px ${s.labelFont}`;
  const w = ctx.measureText(d.label || '').width + 2 * pad, h = size + 2 * pad, x = d.x + d.size + 3, y = d.y - h / 2;
  ctx.fillStyle = css('--sheet'); ctx.strokeStyle = css('--rule'); ctx.lineWidth = 1;
  ctx.beginPath(); ctx.roundRect(x, y, w, h, 5); ctx.fill(); ctx.stroke();
  ctx.fillStyle = css('--ink'); ctx.fillText(d.label || '', x + pad, d.y + size / 3);
}

function openNode(d) {
  if (d.type === 'session') openSession(d.id.slice(2));
  if (d.type === 'note') openNote(d.id);
}

function buildFilters() {
  const vals = (type, key) => [...new Set(els.filter(e => e.data.type === type).map(e => e.data[key]))].sort();
  const sel = (id, label, opts, fmt = x => x) => `<select id="${id}" aria-label="${label}"><option value="">${label}</option>${opts.map(o => `<option value="${esc(o)}">${esc(fmt(o))}</option>`).join('')}</select>`;
  $('#gfilters').innerHTML = sel('gv', 'All vaults', vals('note', 'vault')) + sel('gp', 'All projects', vals('session', 'project'), base) +
    [['touched', 'Touched'], ['related', 'Topic match'], ['wikilink', 'Wikilinks']]
      .map(([k, l]) => `<label><input type="checkbox" data-kind="${k}" checked> ${l}</label>`).join(' ');
  loadGraphPrefs();
  // edge kinds above, node types in the legend: either one refilters
  $('#gfilters').onchange = $('.legend').onchange = redraw;
  // Large graphs lay out slowly: with no From date in the header, the graph starts on the last 90 days
  gcut = '';
  if (els.filter(e => !e.data.source).length > 1500 && !$('#from').value) {
    const d = new Date(); d.setDate(d.getDate() - 90);
    gcut = d.toLocaleDateString('sv');
  }
  bigNote = gcut ? `Large graph: showing sessions since ${gcut}. Set a From date in the header to choose another range. ` : '';
}


$('#refresh').onclick = async () => {
  $('#status').textContent = 'Importing new sessions…';
  const short = $('#refresh .short'); // mobile shows only this; the status line is hidden there
  if (short) short.textContent = 'Importing…';
  try { await api('/api/refresh', { method: 'POST' }); await load(); if (short) { short.textContent = 'Imported ✓'; setTimeout(() => (short.textContent = 'Import'), 2000); } }
  catch (e) { $('#status').textContent = 'Refresh failed: ' + e.message; if (short) short.textContent = 'Failed'; }
};

// Settings live in config.toml, so every front end and machine shares them. The last theme is
// also kept in localStorage so the page starts in it before the API answers.
let prefs = {};
try { prefs = JSON.parse(localStorage.getItem('prefs')) || {}; } catch { }
function applyTheme() {
  const r = document.documentElement;
  if (prefs.theme === 'light' || prefs.theme === 'dark') r.dataset.theme = prefs.theme; else delete r.dataset.theme;
  if (prefs.palette === 'omatic') r.dataset.palette = 'omatic'; else delete r.dataset.palette;
  const f = prefs.font;
  if (!f || f === 'csviz') r.style.removeProperty('--font');
  else r.style.setProperty('--font', f === 'system' ? 'system-ui, sans-serif' : f === 'mono' ? 'ui-monospace, Menlo, Consolas, monospace' : `"${f}", system-ui, sans-serif`);
  try { localStorage.setItem('prefs', JSON.stringify({ theme: prefs.theme, palette: prefs.palette, font: prefs.font, hide: prefs.hide })); } catch { }
  // graph colours are read from CSS when drawn, so redraw them
  if (sg) { sg.kill(); sg = null; }
  if (!$('#graph').hidden) drawGraph();
}
applyTheme();
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);

function drawSettings(s) {
  prefs = s; applyTheme(); applyNav();
  const seg = (key, label, opts) => `<div class="seg" role="group" aria-label="${label}">${opts.map(([v, l]) =>
    `<button data-set="${key}" data-val="${v}" aria-pressed="${(s[key] || opts[0][0]) === v}" class="${(s[key] || opts[0][0]) === v ? 'on' : ''}">${l}</button>`).join('')}</div>`;
  const dis = s.pinned ? 'disabled' : '';
  const lock = s.pinned ? '<p class="dim">csviz was started with --vault or --projects, so these stay as given until it restarts without them.</p>' : '';
  $('#settings').innerHTML = `<h2>Settings</h2><p class="dim">Saved to ${esc(s.configPath)} and shared by the terminal UI, the desktop app, the browser view and the Herdr mod.</p>
    <h3>Appearance</h3>${seg('theme', 'Appearance', [['system', 'Follow system'], ['light', 'Light'], ['dark', 'Dark']])}
    <h3>Colours</h3>${seg('palette', 'Colours', [['csviz', 'csviz'], ['omatic', 'Omatic']])}
    <h3>Font</h3>${seg('font', 'Font', FONTS)}
    <form id="fset" class="bar"><input name="p" value="${esc(FONTS.some(([v]) => v === s.font) ? '' : s.font)}" placeholder="Or a font on this machine, e.g. Inter" aria-label="Font name"><button class="btn">Use font</button></form>
    <h3>Obsidian vaults</h3>${lock}
    <ul>${s.vaults.map(v => `<li><span>${esc(v.path)}${v.found ? '' : ' <span class="tag">not found on this machine</span>'}</span><button class="btn link" data-rm="${esc(v.path)}" ${dis}>Remove</button></li>`).join('') || '<li class="dim">No vaults linked. Link one to connect sessions to your notes.</li>'}</ul>
    <form id="vadd"><input name="p" placeholder="Vault folder, e.g. ~/notes" aria-label="Vault folder" ${dis}><button class="btn" ${dis}>Link vault</button></form>
    <h3>Show</h3><p class="dim">Views and sections every csviz front end shows. Untick what you don't use.</p>
    <div class="feats">${[...new Set(s.features.map(f => f.view))].map(v => `<fieldset><legend>${esc(v)}</legend>${s.features.filter(f => f.view === v).map(f =>
      `<label><input type="checkbox" data-feat="${esc(f.id)}" ${s.hide.includes(f.id) ? '' : 'checked'}> ${esc(f.label)}</label>`).join('')}</fieldset>`).join('')}</div>
    <h3>Hidden skills</h3><p class="dim">Sessions that ran any of these skills or slash commands are left out everywhere: lists, cost, tools, links and the graph.</p>
    <form id="sskip"><input name="p" value="${esc(s.ignore_skills.join(', '))}" placeholder="e.g. daily-brief, morning" aria-label="Hidden skills, separated by commas"><button class="btn">Save skills</button></form>
    <h3>Claude Code projects folder</h3>
    <form id="pset"><input name="p" value="${esc(s.projects)}" aria-label="Projects folder" ${dis}><button class="btn" ${dis}>Save folder</button></form>
    <h3>Session stores</h3><p class="dim">Where each harness's sessions were found. Point one elsewhere or turn it off in config.toml or with <code>csviz set '{"pi":"off"}'</code>.</p>
    <ul>${(s.harnesses || []).map(h => `<li><span>${esc(h.label)} <small class="dim">${esc(h.found ? h.path : h.set === 'off' ? '' : 'not found on this machine')}</small></span>${h.set === 'off' ? '<span class="tag">off</span>' : h.found ? '' : '<span class="tag">not found</span>'}</li>`).join('')}</ul>
    <h3>Task types</h3><p class="dim">From <code>${esc(s.taskFile)}</code>${s.taskOverrides ? `; ${s.taskOverrides} session${s.taskOverrides === 1 ? '' : 's'} set by hand` : ''}. A skill scores 3, a project 2, a word in the title 2, in the first 3 prompts 1; 2 wins. Separate words with commas. Saving keeps the old file as tasks.toml.bak.</p>
    ${s.taskError ? `<p class="err">${esc(s.taskError)}</p>` : ''}
    <datalist id="tids">${(s.taskTypes || []).map(t => `<option value="${esc(t.id)}">`).join('')}</datalist>
    <div id="ttypes">${(s.taskTypes || []).map(ttypeRow).join('')}</div>
    <p><button class="btn" type="button" id="tadd">Add a type</button> <button class="btn" type="button" id="tsave">Save task types</button> <small id="tsmsg" class="dim" role="status"></small></p>
    <h3>Other machines</h3><p class="dim">Peers are other csviz servers whose sessions merge into every view, tagged with their machine. Set with <code>csviz set '{"peers":["https://host.tailnet.ts.net"]}'</code>; every peer shares the one token.</p>
    ${(s.peers || []).length ? `<ul>${s.peers.map(p => `<li><span>${esc(p)}</span></li>`).join('')}</ul>` : '<p class="dim">No peers; this server shows only its own sessions.</p>'}
    <p><label><input type="checkbox" id="share" ${s.share ? 'checked' : ''}> Share this machine's sessions with peers</label> <small class="dim">Off by default; leave it off on a work machine. Needs a token.</small></p>
    <h3>Open notes with</h3>${seg('viewer', 'Open notes with', [['obsidian', 'Obsidian'], ['system', 'System default app'], ['command', 'A command']])}
    <div ${s.viewer === 'command' ? '' : 'hidden'}><p class="dim">{path} is replaced by the note's full path. $VARIABLES are expanded; no shell runs.</p>
    <form id="vcmd"><input name="p" value="${esc(s.viewer_cmd)}" placeholder="code {path}" aria-label="Viewer command"><button class="btn">Save command</button></form>
    <p>${VIEWERS.map(([l, c]) => `<button class="btn link" data-vcmd="${esc(c)}">${esc(l)}</button>`).join(' ')}</p></div>
    <h3>Diagnostic logs</h3><p class="dim">For troubleshooting. Written to ${esc(s.logPath || 'the log file')}; leave them off otherwise.</p>
    <p>${s.debugCategories.map(c => `<label><input type="checkbox" data-debug="${esc(c)}" ${s.debug.includes(c) ? 'checked' : ''}> ${esc(DEBUG[c] || c)}</label>`).join(' ')}</p>
    <p><button class="btn" id="logshow">Show the log</button></p><pre id="log" hidden></pre>
    <p id="smsg" role="status"></p>`;
  $('#logshow').onclick = () => { $('#log').hidden = !$('#log').hidden; drawLog(); };
}

// Explore: project swimlanes over time, and two sessions side by side
let laneDays = 0; // everything: the range runs from the first session
function drawExplore() {
  $('#explore').innerHTML = (on('explore.lanes') ? `<h2>Projects over time</h2><p class="dim">One row per project; each bar is a session, as long as it ran and darker the more it cost. Click one to open it.</p>
    <p><label>Show the last <select id="ldays">${[[30, '30 days'], [90, '90 days'], [365, 'year'], [0, 'everything']].map(([v, l]) => `<option value="${v}" ${v === laneDays ? 'selected' : ''}>${l}</option>`).join('')}</select></label></p><div id="lanes">${lanes()}</div>` : '') +
    (on('explore.compare') ? `<h2>Compare two sessions</h2><p class="bar">${['ca', 'cb'].map(id => `<select id="${id}" aria-label="Session to compare"><option value="">Pick a session</option>${sessions.slice(0, 500).map(s => `<option value="${esc(s.id)}">${esc(s.start.slice(0, 10))} · ${esc(s.title.slice(0, 60))}</option>`).join('')}</select>`).join(' ')}</p><div id="cmp"></div>` : '') ||
    '<p class="dim">Every Explore section is hidden. Turn them on in Settings.</p>';
  if ($('#ldays')) $('#ldays').onchange = e => { laneDays = +e.target.value; $('#lanes').innerHTML = lanes(); };
  ['ca', 'cb'].forEach(id => $('#' + id) && ($('#' + id).onchange = compare));
}

function lanes() {
  const now = $('#to').value ? Date.parse($('#to').value + 'T23:59:59') : Date.now(), from = laneDays ? now - laneDays * 864e5 : Math.min(now - 864e5, ...sessions.map(s => Date.parse(s.start.replace(' ', 'T'))));
  const ss = sessions.filter(s => Date.parse(s.start.replace(' ', 'T')) >= from);
  if (!ss.length) return '<p class="dim">No sessions in this range.</p>';
  const projs = [...new Set(ss.map(s => s.project))].sort((a, b) => ss.filter(s => s.project === b).length - ss.filter(s => s.project === a).length);
  const W = 900, L = 140, RH = 22, mc = Math.max(...ss.map(s => s.cost), 1e-9);
  const x = t => L + ((t - from) / (now - from)) * (W - L - 4);
  let out = '';
  projs.forEach((p, r) => {
    out += `<text x="0" y="${r * RH + 15}">${esc(base(p).slice(0, 18))}</text><line x1="${L}" x2="${W}" y1="${r * RH + 20}" y2="${r * RH + 20}" class="grid"/>`;
    for (const s of ss.filter(s => s.project === p)) {
      const t = Date.parse(s.start.replace(' ', 'T')), w = Math.max(3, x(t + s.durationSec * 1000) - x(t));
      out += `<rect x="${x(t)}" y="${r * RH + 4}" width="${w}" height="${RH - 8}" rx="2" class="l${Math.max(1, Math.ceil((4 * s.cost) / mc))}" data-sid="${esc(s.id)}"><title>${esc(s.title)}: ${esc(s.start)}, ${dur(s.durationSec)}, ${usd(s.cost)}</title></rect>`;
    }
  });
  return `<svg class="lanes" viewBox="0 0 ${W} ${projs.length * RH + 4}" role="img" aria-label="Sessions per project over time">${out}</svg>`;
}
$('#explore').addEventListener('click', e => { const r = e.target.closest('rect[data-sid]'); if (r) openSession(r.dataset.sid); });

async function compare() {
  const ids = [$('#ca').value, $('#cb').value];
  if (!ids[0] || !ids[1]) { $('#cmp').innerHTML = '<p class="dim">Pick two sessions.</p>'; return; }
  const [a, b] = await Promise.all(ids.map(id => api('/api/session?id=' + encodeURIComponent(id))));
  const tools = d => { const m = {}; for (const t of d.session.Tools || []) m[t.Name] = (m[t.Name] || 0) + 1; return m; };
  const ta = tools(a), tb = tools(b), names = [...new Set([...Object.keys(ta), ...Object.keys(tb)])].sort((x, y) => (tb[y] || 0) + (ta[y] || 0) - (ta[x] || 0) - (tb[x] || 0)).slice(0, 12);
  const row = (l, f) => `<tr><th>${l}</th><td>${f(a)}</td><td>${f(b)}</td></tr>`;
  const peak = d => tok(Math.max(0, ...(d.session.Turns || []).map(t => t.Usage.Input + t.Usage.CacheRead + t.Usage.CacheWrite5m + t.Usage.CacheWrite1h)));
  $('#cmp').innerHTML = `<table class="cmp"><thead><tr><th></th>${[a, b].map(d => `<th><a href="#" data-sid="${esc(d.summary.id)}">${esc(d.summary.title)}</a></th>`).join('')}</tr></thead><tbody>
    ${row('Started', d => esc(d.summary.start))}${row('Model', d => esc(shortModel(d.summary.model)))}${row('Duration', d => dur(d.summary.durationSec))}
    ${row('Cost', d => usd(d.summary.cost))}${row('Prompts', d => (d.session.Prompts || []).length)}${row('Cost per prompt', d => usd(d.summary.cost / Math.max(1, (d.session.Prompts || []).length)))}
    ${row('Turns', d => (d.session.Turns || []).length)}${row('Peak context', peak)}${row('Cache hits', d => pct(d.summary.cacheHit))}
    ${row('Tool calls', d => d.summary.tools)}${row('Failed', d => d.summary.errors)}${row('Subagents', d => (d.session.Subagents || []).length)}
    ${row('Skills', d => (d.summary.skills || []).map(k => '/' + esc(k)).join(' ') || '–')}${row('Notes', d => d.notes.length)}
    ${names.map(n => row(esc(n), d => (d === a ? ta : tb)[n] || 0)).join('')}</tbody></table>`;
}

// weeksHTML: the 7 days up to the newest session against the 7 before, in total and per group
function weeksHTML(w) {
  if (!w || !(w.total.sessions + w.total.prevSessions)) return '';
  const delta = (a, b) => { const d = a - b; return `<span class="${d > 0 ? 'err' : d < 0 ? '' : 'dim'}">${d > 0 ? '+' : d < 0 ? '−' : ''}${usd(Math.abs(d))}</span>`; };
  const table = (title, xs) => xs.length ? `<h3>${title}</h3><table><thead><tr><th></th><th class="num">Sessions</th><th class="num">Cost</th><th class="num">Week before</th><th class="num">Change</th></tr></thead><tbody>${xs.map(x =>
    `<tr><td>${esc(x.key)}</td><td class="num">${x.sessions} <small class="dim">(${x.prevSessions})</small></td><td class="num">${usd(x.cost)}</td><td class="num">${usd(x.prevCost)}</td><td class="num">${delta(x.cost, x.prevCost)}</td></tr>`).join('')}</tbody></table>` : '';
  const t = w.total;
  return `<h2>This week against last week${askMini('insights.trends')}</h2><p class="dim">The 7 days to ${esc(w.end)} (the newest session) against the 7 before: ${t.sessions} sessions (${t.prevSessions}), ${usd(t.cost)} (${usd(t.prevCost)}, ${delta(t.cost, t.prevCost)}), cache hits ${pct(t.cacheHit)} (${pct(t.prevCacheHit)}). Biggest cost changes first.</p>
    ${table('By task type', w.tasks || [])}${table('By project', w.projects || [])}`;
}

// Insights: things csviz suggests changing
function drawInsights(st) {
  const allow = (st.allow || []).map(a => a.Rule);
  const tk = st.tasks || { types: [], total: 0, unclassified: 0, unclassifiedRows: [] };
  $('#insights').innerHTML = askBtn('insights') + ((on('insights.trends') ? weeksHTML(st.weeks) : '') + (on('insights.tasks') ? `<h2>Task types${askMini('insights.tasks')}</h2><p class="dim">${tk.total - tk.unclassified} of ${tk.total} sessions (${pct(tk.total ? (tk.total - tk.unclassified) / tk.total : 0)}) have a task type. Types and their words come from ${tk.file ? `<code>${esc(tk.file)}</code>` : 'the defaults'}; edit it to add or certify types. Click a type to list its sessions.</p>
    <table><thead><tr><th>Type</th><th>Broader</th><th class="num">Sessions</th><th class="num">Cost</th><th>Status</th></tr></thead><tbody>${tk.types.map(x =>
      `<tr data-task="${esc(x.id)}"><td>${esc(x.label)}</td><td>${esc(x.broader)}</td><td class="num">${x.sessions}</td><td class="num">${usd(x.cost)}</td><td>${x.certified ? 'certified' : '<span class="dim">draft</span>'}</td></tr>`).join('')}</tbody></table>
    <h3>Unclassified sessions</h3>${tk.unclassifiedRows.length ? `<p class="dim">The newest ${tk.unclassifiedRows.length} of ${tk.unclassified}. Words they share are candidates for a type's <code>alt</code> list.</p><table><thead><tr><th>Start</th><th>Project</th><th>Title</th><th class="num">Cost</th></tr></thead><tbody>${tk.unclassifiedRows.map(s =>
      `<tr data-id="${esc(s.id)}"><td>${esc(s.start)}</td><td>${esc(base(s.project))}</td><td>${esc(s.title)}${skillTags(s.skills)}</td><td class="num">${usd(s.cost)}</td></tr>`).join('')}</tbody></table>` : '<p class="dim">Every session has a task type.</p>'}` : '') + (on('insights.repeats') ? `<h2>Prompts worth a skill${askMini('insights.repeats')}</h2><p class="dim">Prompts that start the same way, typed 3 or more times in 2 or more sessions. A skill or slash command could save typing them.</p>
    ${(st.repeats || []).length ? `<table><thead><tr><th>Starts with</th><th class="num">Times</th><th class="num">Sessions</th><th>Examples</th></tr></thead><tbody>${st.repeats.map(r =>
      `<tr><td>${esc(r.Key)}…</td><td class="num">${r.N}</td><td class="num">${r.Sessions}</td><td>${r.Examples.map(x => `<small class="snip">${esc(x)}</small>`).join('')}</td></tr>`).join('')}</tbody></table>` : '<p class="dim">Nothing repeats often enough yet.</p>'}` : '') +
    (on('insights.allow') ? `<h2>Permission allowlist${askMini('insights.allow')}</h2><p class="dim">Read-only shell commands you run often that ~/.claude/settings.json does not allow yet. Paste into "permissions" → "allow" to stop being asked.</p>
    ${allow.length ? `<table><thead><tr><th>Rule</th><th class="num">Runs</th></tr></thead><tbody>${st.allow.map(a => `<tr><td><code>${esc(a.Rule)}</code></td><td class="num">${a.N}</td></tr>`).join('')}</tbody></table>
    <pre id="allowjson">${esc(JSON.stringify(allow, null, 2))}</pre><p><button class="btn" id="allowcopy">Copy the list</button></p>` : '<p class="dim">Every read-only command you run often is allowed already.</p>'}` : '') +
    (on('insights.failures') ? `<h2>Failing tool calls${askMini('insights.failures')}</h2><p class="dim">Failed calls grouped by tool and command, with the latest error.</p>
    ${(st.failures || []).length ? `<table><thead><tr><th>Tool</th><th>Command</th><th class="num">Failed</th><th class="num">Sessions</th><th>Latest</th><th>Error</th></tr></thead><tbody>${st.failures.map(f =>
      `<tr><td>${esc(f.Tool)}</td><td><code>${esc(f.Key)}</code></td><td class="num">${f.N}</td><td class="num">${f.Sessions}</td><td>${esc(f.Last)}</td><td><small>${esc(f.Error)}</small></td></tr>`).join('')}</tbody></table>` : '<p class="dim">No tool call failed.</p>'}` : '') ||
    '<p class="dim">Every Insights section is hidden. Turn them on in Settings.</p>');
  if ($('#allowcopy')) $('#allowcopy').onclick = () => navigator.clipboard?.writeText(JSON.stringify(allow, null, 2)).then(() => ($('#allowcopy').textContent = 'Copied'));
}

// csviz is the embedded Bricolage; any other value is a font name the system must have
const FONTS = [['csviz', 'csviz'], ['system', 'System'], ['mono', 'Monospace']];
const VIEWERS = [['VS Code', 'code {path}'], ['Neovim in a terminal', '$TERMINAL -e nvim {path}'], ['Emacs', 'emacsclient -n {path}'], ['Zed', 'zed {path}'], ['Sublime Text', 'subl {path}']];
const DEBUG = { import: 'Session import', vault: 'Vault indexing', links: 'Note links per session', api: 'API requests' };

async function drawLog() {
  const box = $('#log');
  if (!box || box.hidden) return;
  try { const l = await api('/api/log'); box.textContent = l.lines.length ? l.lines.join('\n') : 'The log is empty. Switch a category on, then import sessions.'; box.scrollTop = box.scrollHeight; }
  catch (e) { box.textContent = 'Could not read the log: ' + e.message; }
}

// ttypeRow is one task type in Settings; data-orig remembers its id so a rename can carry the
// sessions set to it by hand.
function ttypeRow(t = {}) {
  const f = (k, l, v, cls = '') => `<label class="${cls}">${l} <input data-k="${k}" value="${esc(v || '')}" ${k === 'broader' ? 'list="tids"' : ''}></label>`;
  const sum = [...(t.skills || []).map(k => '/' + k), ...(t.projects || []), ...(t.alt || [])].join(', ');
  return `<details class="ttype" data-orig="${esc(t.id || '')}" ${t.id ? '' : 'open'}><summary><b>${esc(t.label || t.id || 'New type')}</b>${t.broader ? ` <small class="dim">in ${esc(t.broader)}</small>` : ''}${t.certified ? '' : ' <span class="tag">draft</span>'} <small class="dim">${esc(sum)}</small></summary><div class="tbody">
    ${f('id', 'Id', t.id)}${f('label', 'Label', t.label)}${f('broader', 'Broader', t.broader)}
    ${f('alt', 'Words', (t.alt || []).join(', '), 'wide')}${f('skills', 'Skills', (t.skills || []).join(', '), 'wide')}${f('projects', 'Projects', (t.projects || []).join(', '), 'wide')}
    <p class="wide trow"><label><input type="checkbox" data-k="certified" ${t.certified ? 'checked' : ''}> Certified</label><button class="btn link" type="button" data-tdel>Delete this type</button></p></div></details>`;
}
function readTypes() {
  const list = s => s.split(',').map(x => x.trim()).filter(Boolean), renames = {};
  const types = [...document.querySelectorAll('#ttypes .ttype')].map(f => {
    const v = k => f.querySelector(`[data-k="${k}"]`);
    const t = { id: v('id').value.trim(), label: v('label').value.trim(), broader: v('broader').value.trim(), alt: list(v('alt').value), skills: list(v('skills').value), projects: list(v('projects').value), certified: v('certified').checked };
    if (f.dataset.orig && f.dataset.orig !== t.id) renames[f.dataset.orig] = t.id;
    return t;
  });
  return { types, renames };
}

// saveSetting posts settings; msg is where the outcome shows (the task editor has its own, by its button)
function saveSetting(body, msg = '#smsg') {
  const heavy = body.vaults || body.projects || body.ignore_skills || body.task_types;
  $(msg).textContent = heavy ? 'Saving and re-reading your notes…' : '';
  return api('/api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
    .then(async s => { drawSettings(s); if (heavy) { await load(); $(msg).textContent = 'Saved. Sessions and links are up to date.'; } })
    .catch(e => ($(msg).textContent = 'Not saved: ' + e.message));
}
$('#settings').onclick = e => {
  const b = e.target.closest('[data-set]'), rm = e.target.closest('[data-rm]'), vc = e.target.closest('[data-vcmd]');
  if (b) saveSetting({ [b.dataset.set]: b.dataset.val });
  if (vc) saveSetting({ viewer_cmd: vc.dataset.vcmd });
  if (rm) saveSetting({ vaults: prefs.vaults.map(v => v.path).filter(p => p !== rm.dataset.rm) });
  if (e.target.id === 'tadd') { $('#ttypes').insertAdjacentHTML('beforeend', ttypeRow()); $('#ttypes .ttype:last-child [data-k="id"]').focus(); }
  if (e.target.closest('[data-tdel]')) e.target.closest('.ttype').remove(); // gone on Save
  if (e.target.id === 'tsave') saveSetting({ task_types: readTypes() }, '#tsmsg');
};
$('#settings').onchange = e => {
  if (e.target.dataset.feat) saveSetting({ hide: [...document.querySelectorAll('[data-feat]:not(:checked)')].map(c => c.dataset.feat) }).then(() => load());
  if (e.target.id === 'share') saveSetting({ share: e.target.checked });
  if (e.target.dataset.debug) saveSetting({ debug: [...document.querySelectorAll('[data-debug]:checked')].map(c => c.dataset.debug) }).then(drawLog);
};
$('#settings').onsubmit = e => {
  e.preventDefault();
  const p = e.target.p.value.trim();
  if (e.target.id === 'sskip') saveSetting({ ignore_skills: p.split(',') });
  else if (e.target.id === 'fset') { if (p) saveSetting({ font: p }); }
  else if (e.target.id === 'vcmd') saveSetting({ viewer_cmd: p });
  else if (p) saveSetting(e.target.id === 'vadd' ? { vaults: [...prefs.vaults.map(v => v.path), p] } : { projects: p });
};

api('/api/settings').then(drawSettings).catch(e => ($('#settings').innerHTML = `<p class="err">Could not read settings: ${esc(e.message)}</p>`));
load().catch(e => ($('#status').textContent = 'Could not load sessions: ' + e.message));
