'use strict';

// The token arrives in the fragment, stays in this tab and is sent as a header.
if (location.hash.length > 1) {
  sessionStorage.setItem('token', location.hash.slice(1));
  history.replaceState(null, '', '/');
}
const token = sessionStorage.getItem('token') || '';
const main = document.getElementById('main');
const dialog = document.getElementById('dialog');

let catalog = null;
let state = null;
let shown = '';          // the state that is on screen
let selected = null;     // scenario ID in the catalogue
let choice = {};         // backend and minutes per scenario
let prices = {};         // estimates by scenario and lifetime
let tab = '';            // empty: the most useful one
let step = null;         // the tutorial step on screen; null: the first unfinished one
let checked = null;      // the step the user had checked last
const opened = new Set(); // steps whose commands are shown
let dismissed = null;    // a job error the user closed

/** Creates an element. Text always becomes a text node, never markup. */
function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  el.append(...children.flat().filter((c) => c !== null && c !== undefined && c !== false));
  return el;
}

/** Scenario text, rendered by the server from the content built into akslab. */
function prose(html) {
  const el = h('div', { class: 'prose' });
  el.innerHTML = html;
  for (const pre of el.querySelectorAll('pre')) {
    const box = h('div', { class: 'copy' });
    pre.replaceWith(box);
    box.append(pre, copyButton(() => pre.textContent));
  }
  return el;
}

function copyButton(text) {
  const b = h('button', { type: 'button', onclick: async () => {
    await navigator.clipboard.writeText(text());
    b.textContent = 'Copied';
    setTimeout(() => { b.textContent = 'Copy'; }, 1500);
  } }, 'Copy');
  return b;
}

const euro = (n, digits = 2) => 'EUR ' + n.toFixed(digits);
function duration(minutes) {
  const hours = Math.floor(minutes / 60), rest = Math.round(minutes % 60);
  return [hours && hours + ' h', (rest || !hours) && rest + ' min'].filter(Boolean).join(' ');
}
const kinds = { 'break-fix': 'Incident', build: 'Build', 'day-2': 'Day 2', request: 'Customer request', tutorial: 'Tutorial' };
const backends = { terraform: 'Terraform', bicep: 'Bicep', manual: 'you, step by step' };
const scenario = (id) => catalog.scenarios.find((s) => s.id === id);
const busy = () => Boolean(state.job && state.job.running);

async function call(method, path, body) {
  const r = await fetch('/api/' + path, {
    method, headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body),
  });
  const data = await r.json();
  if (!r.ok) throw new Error(data.error);
  return data;
}

function problem(text) {
  const el = document.getElementById('problem');
  el.hidden = !text;
  el.textContent = text || '';
}

/** Sends an action and shows its result at once. */
async function act(path, body) {
  problem('');
  try {
    await call('POST', path, body);
  } catch (e) {
    problem(e.message);
  }
  await refresh();
}

let timer;
async function refresh() {
  clearTimeout(timer);
  try {
    if (!catalog) {
      catalog = await call('GET', 'catalog');
      catalog.scenarios.sort((a, b) => (b.mode === 'tutorial') - (a.mode === 'tutorial')); // the place to begin
    }
    state = await call('GET', 'state');
    const next = JSON.stringify(state);
    if (next !== shown) {
      shown = next;
      draw();
    }
    if (offline) problem('');
    offline = false;
  } catch (e) {
    offline = true;
    problem(e instanceof TypeError ? 'No connection. Is `akslab web` still running in the terminal?' : e.message);
  }
  timer = setTimeout(refresh, state && busy() ? 1500 : 5000);
}
let offline = false;

function draw() {
  document.getElementById('info').textContent = `Subscription ${catalog.info.subscriptionId}, ${catalog.info.location}, version ${catalog.info.version}`;
  const focus = document.activeElement && document.activeElement.id;
  main.removeAttribute('aria-busy');
  const job = state.job;
  const parts = [];
  if (job && job.error && dismissed !== job.error) {
    parts.push(h('div', { class: 'notice bad', role: 'alert' }, jobNames[job.kind] + ' failed: ' + job.error, h('div', { class: 'actions' },
      h('button', { type: 'button', onclick: () => { dismissed = job.error; draw(); } }, 'Dismiss'))));
  }
  if (job && job.running) dismissed = null;
  if (!state.session) checked = step = null;
  if (state.session) parts.push(...sessionPage(state.session));
  else if (job && job.running) parts.push(workingPage(job));
  else if (state.plan) parts.push(reviewPage(state.plan));
  else parts.push(browsePage());
  main.replaceChildren(...parts);
  tick();
  if (focus) document.getElementById(focus)?.focus();
}

const jobNames = { prepare: 'Preflight', start: 'Start', check: 'Check', destroy: 'Destroy', refresh: 'Refresh' };

function browsePage() {
  selected = selected || catalog.scenarios[0].id;
  return h('div', { class: 'browse' },
    h('nav', { 'aria-label': 'Scenarios' }, h('ul', { class: 'scenarios' }, catalog.scenarios.map((s) => {
      const p = state.progress[s.id];
      return h('li', {}, h('button', { type: 'button', id: s.id, 'aria-current': String(s.id === selected), onclick: () => { selected = s.id; draw(); } },
        h('strong', {}, s.title),
        h('small', {}, `${s.id.toUpperCase()}, ${s.mode === 'tutorial' ? 'tutorial' : s.difficulty}`),
        p && h('span', { class: 'score ' + (p.best === 100 ? 'good' : 'muted') }, p.best === 100 ? '✓ 100' : p.best ? String(p.best) : 'tried')));
    }))),
    detail(scenario(selected)));
}

function detail(s) {
  const c = choice[s.id] = choice[s.id] || { backend: s.backends[0], minutes: s.defaultTtl };
  const steps = [];
  for (let m = 60; m <= s.maximumTtl; m += 30) steps.push(m);
  const price = h('dd', { id: 'price' }, 'calculating…');
  const refused = h('p', { class: 'notice warn', hidden: true });
  const review = h('button', { type: 'button', class: 'primary', id: 'review',
    onclick: () => act('prepare', { scenario: s.id, backend: c.backend, minutes: c.minutes }) }, 'Review costs and start');
  loadPrice(s.id, c.minutes).then((r) => {
    price.textContent = r.error || `about ${euro(r.estimate.total)} for ${duration(c.minutes)}, tax and deletion time included`;
    refused.hidden = !r.refused;
    refused.textContent = r.refused || '';
    review.disabled = Boolean(r.refused);
  });
  const select = (label, id, options, value, set) => h('label', {}, label, h('select', { id, onchange: (e) => { set(e.target.value); draw(); } },
    options.map(([v, text]) => h('option', { value: v, selected: String(v) === String(value) }, text))));
  return h('section', { class: 'panel', 'aria-labelledby': 'title' },
    h('h2', { id: 'title' }, s.title),
    h('p', {}, s.summary),
    h('dl', { class: 'facts' },
      h('dt', {}, 'Exercise'), h('dd', {}, `${kinds[s.mode]}, ${s.category}, ${s.difficulty}`),
      h('dt', {}, 'Working time'), h('dd', {}, `about ${s.minutes} minutes`),
      h('dt', {}, s.mode === 'tutorial' ? 'You start with' : 'Deploys'), h('dd', {}, s.infrastructure),
      h('dt', {}, 'Estimate'), price,
      h('dt', {}, 'Status'), h('dd', {}, s.status === 'experimental' ? 'experimental: not yet accepted on live Azure' : s.status)),
    h('div', { class: 'choices' },
      s.backends.length > 1 && select('Deploy with', 'backend', s.backends.map((b) => [b, backends[b]]), c.backend, (v) => { c.backend = v; }),
      select('Lifetime (cannot be extended)', 'minutes', steps.map((m) => [m, duration(m) + (m === s.defaultTtl ? ' (advised)' : '')]), c.minutes, (v) => { c.minutes = Number(v); })),
    refused,
    h('div', { class: 'actions' }, review, h('span', { class: 'muted' }, 'Nothing is created before you approve the price.')));
}

function loadPrice(id, minutes) {
  const key = id + '/' + minutes;
  prices[key] = prices[key] || call('POST', 'estimate', { scenario: id, backend: '', minutes }).catch((e) => {
    delete prices[key];
    return { error: 'not available: ' + e.message };
  });
  return prices[key];
}

function workingPage(job) {
  return h('section', { class: 'panel', 'aria-live': 'polite' },
    h('h2', {}, job.kind === 'prepare' ? 'Checking your subscription and the price' : jobNames[job.kind]),
    h('p', { class: 'working' }, job.messages.at(-1) || 'Working'),
    h('div', { class: 'actions' }, h('button', { type: 'button', id: 'cancel', onclick: () => act('cancel') }, 'Cancel')));
}

function reviewPage(p) {
  const over = p.overSessionLimit || p.overMonthlyBudget;
  const manual = p.backend === 'manual';
  const start = h('button', { type: 'button', class: 'primary', id: 'start', disabled: over,
    onclick: () => { tab = 'ticket'; step = checked = null; opened.clear(); act('start', { plan: p.id, acceptCost: over }); } }, manual ? 'Start the tutorial' : 'Create these billable resources');
  const e = p.estimate;
  return h('section', { class: 'panel' },
    h('h2', {}, 'Review: ' + scenario(p.scenario).title),
    h('dl', { class: 'facts' },
      h('dt', {}, 'Subscription'), h('dd', {}, p.subscription),
      h('dt', {}, 'Region'), h('dd', {}, `${p.location}, Kubernetes ${p.kubernetesVersion}`),
      h('dt', {}, 'Built by'), h('dd', {}, backends[p.backend]),
      h('dt', {}, 'Lifetime'), h('dd', {}, `${duration(p.minutes)}, then automatic deletion within about an hour`),
      h('dt', {}, 'This month so far'), h('dd', {}, euro(p.monthSoFarEur) + ' (estimated)')),
    manual && h('p', {}, 'AKSLab creates only an empty resource group, which is free. The table shows the cost of what you build in it, as if it existed for the whole lifetime.'),
    p.warnings.map((w) => h('p', { class: 'notice warn' }, w)),
    h('div', { class: 'scroll' }, h('table', {},
      h('thead', {}, h('tr', {}, h('th', {}, 'Component'), h('th', { class: 'num' }, 'Quantity'), h('th', { class: 'num' }, 'Cost'))),
      h('tbody', {}, e.lines.map((l) => h('tr', {}, h('td', {}, l.title + (l.note ? ` (${l.note})` : '')), h('td', { class: 'num' }, `${l.quantity.toFixed(2)} × ${l.unit}`), h('td', { class: 'num' }, euro(l.cost, 4))))),
      h('tfoot', {},
        h('tr', {}, h('td', { colspan: 2 }, `Tax estimate (${Math.round(e.taxRate * 100)}%)`), h('td', { class: 'num' }, euro(e.tax))),
        h('tr', {}, h('td', { colspan: 2 }, 'Estimated total'), h('td', { class: 'num' }, euro(e.total)))))),
    h('p', { class: 'muted' }, 'Public retail prices. This is an estimate, not a limit or an invoice. Not included: ' + [...(e.unpriced || []), ...e.excluded].join('; ') + '.'),
    over && h('p', { class: 'notice warn' }, h('label', {}, h('input', { type: 'checkbox', id: 'accept', onchange: (ev) => { start.disabled = !ev.target.checked; } }),
      ` This exceeds ${p.overSessionLimit ? 'your session limit' : 'your planned monthly budget'}. I accept the cost.`)),
    h('div', { class: 'actions' }, start, h('button', { type: 'button', id: 'back', onclick: () => act('cancel') }, 'Back')));
}

const states = { PLANNED: 'Planned', PROVISIONING: 'Creating resources', SETTING_UP: 'Setting up the exercise', READY: 'Ready', CHECKING: 'Checking', COMPLETED: 'Completed',
  FAILED: 'Failed', DESTROYING: 'Removing', CLEANUP_PENDING: 'Removal not finished' };

function sessionPage(s) {
  const sc = scenario(s.scenario);
  const job = state.job;
  const running = busy() ? job : null;
  const starting = running && running.kind === 'start';
  const tutorial = Boolean(s.steps);
  const tabs = tutorial
    ? [['ticket', 'Assignment'], ['steps', `Steps ${s.stepsDone}/${s.steps.length}`], ['access', 'Access'], ['hints', `Hints ${s.hints.length}/${s.hintsTotal}`], ['solution', 'Overview'], ['activity', 'Activity']]
    : s.usable
    ? [['ticket', 'Ticket'], ['access', 'Access'], ['hints', `Hints ${s.hints.length}/${s.hintsTotal}`], ['result', 'Result'], ['solution', 'Solution'], ['activity', 'Activity']]
    : [['activity', 'Activity']];
  const usual = tutorial && s.report ? 'steps' : tabs[0][0];
  const current = tabs.some(([id]) => id === tab) ? tab : usual;
  const panels = { ticket: () => ticketPanel(s), steps: () => stepsPanel(s), access: () => accessPanel(s), hints: () => hintsPanel(s), result: () => resultPanel(s), solution: () => solutionPanel(s), activity: () => activityPanel(s) };
  const id = s.id;
  return [
    h('div', { class: 'session-head' },
      h('div', {},
        h('h2', {}, sc ? sc.title : s.scenario),
        h('p', { 'aria-live': 'polite' }, h('span', { class: s.state === 'COMPLETED' ? 'good' : /FAILED|PENDING/.test(s.state) ? 'bad' : '' }, states[s.state] || s.state), ', ',
          h('span', { class: 'left', id: 'left' }), h('span', { class: 'muted' }, `, estimate ${euro(s.estimateEur)}`))),
      h('div', { class: 'actions' },
        s.usable && !tutorial && h('button', { type: 'button', class: 'primary', id: 'check', disabled: busy(), onclick: () => { tab = 'result'; act('check', { session: id }); } }, 'Check my solution'),
        starting
          ? h('button', { type: 'button', class: 'danger', id: 'cancel', onclick: () => confirm('Cancel the start?', 'AKSLab stops the deployment and removes what was already created. That takes a few minutes.', 'Cancel and remove', () => act('cancel')) }, 'Cancel start')
          : h('button', { type: 'button', class: 'danger', id: 'destroy', disabled: busy(), onclick: () => confirm('Destroy this session?', `This deletes ${s.resourceGroups.join(' and ')}, with everything in them.`, 'Destroy', () => { tab = 'activity'; act('destroy', { session: id }); }) }, 'Destroy'))),
    running && h('p', { class: 'working', 'aria-live': 'polite' }, running.messages.at(-1) || jobNames[running.kind] + ' is running'),
    s.expired && !running && h('p', { class: 'notice warn' }, 'The lifetime has passed. The expiry service removes this lab; Destroy does it now and confirms the result.'),
    s.state === 'CLEANUP_PENDING' && !running && h('p', { class: 'notice bad' }, 'Azure has not finished the removal, so costs may continue. Destroy again; the expiry service also keeps trying.'),
    s.state === 'COMPLETED' && !running && h('p', { class: 'notice good' }, (tutorial ? 'All steps are done: you built a working cluster. ' : 'All checks passed. ') + 'Destroy the session to stop the costs.'),
    h('div', { class: 'tabs', role: 'tablist', onkeydown: arrows }, tabs.map(([tid, label]) => h('button', { type: 'button', role: 'tab', id: 'tab-' + tid, 'aria-controls': 'panel', 'aria-selected': String(tid === current),
      tabindex: tid === current ? '0' : '-1', onclick: () => { tab = tid; draw(); } }, label))),
    h('section', { class: 'panel', role: 'tabpanel', id: 'panel', 'aria-labelledby': 'tab-' + current }, panels[current]()),
  ].filter(Boolean);
}

function arrows(e) {
  const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
  if (!step) return;
  const all = [...e.currentTarget.children];
  const next = all[(all.indexOf(document.activeElement) + step + all.length) % all.length];
  next.focus();
  next.click();
}

function ticketPanel(s) {
  const el = prose(s.ticket);
  if (s.steps) el.append(h('div', { class: 'actions' }, h('button', { type: 'button', class: 'primary', id: 'to-steps', onclick: () => { tab = 'steps'; draw(); } }, s.stepsDone ? 'Continue with the steps' : 'Go to step 1')));
  return el;
}

/** One tutorial step at a time, next to the list of all steps. */
function stepsPanel(s) {
  const last = s.steps.length - 1;
  const n = Math.min(step ?? s.stepsDone, last);
  const at = s.steps[n];
  const go = (to) => { step = to; draw(); window.scrollTo(0, 0); };
  const commands = h('details', { open: opened.has(n), ontoggle: (e) => { if (e.target.open) opened.add(n); else opened.delete(n); } },
    h('summary', { id: 'commands' }, 'Show the commands'), prose(at.commands));
  return h('div', { class: 'steps' },
    h('nav', { 'aria-label': 'Steps' }, h('ol', {}, s.steps.map((x, i) => {
      const done = i < s.stepsDone;
      return h('li', {}, h('button', { type: 'button', id: 'step-' + i, 'aria-current': i === n ? 'step' : null, onclick: () => go(i) },
        h('span', { class: 'mark' + (done ? ' good' : ''), 'aria-hidden': 'true' }, done ? '✓' : String(i + 1)), h('span', {}, x.title, done && h('span', { class: 'hidden' }, ' (done)'))));
    }))),
    h('div', { class: 'step' },
      h('p', { class: 'muted' }, `Step ${n + 1} of ${s.steps.length}`),
      h('h2', {}, at.title),
      prose(at.text),
      commands,
      stepResult(s, n),
      h('div', { class: 'actions' },
        h('button', { type: 'button', class: n < s.stepsDone ? '' : 'primary', id: 'check', disabled: busy(), onclick: () => { step = checked = n; act('check', { session: s.id }); } }, n < s.stepsDone ? 'Check again' : 'Check this step'),
        n < s.stepsDone && n < last && h('button', { type: 'button', class: 'primary', id: 'next', onclick: () => go(n + 1) }, `Next: ${s.steps[n + 1].title}`))));
}

/** What the last check said, only about a step that is done or that was asked for. */
function stepResult(s, n) {
  if (!s.report || busy()) return null;
  const about = checked === n ? Math.min(n, s.stepsDone) : n; // an earlier step may be undone
  const c = s.report.checks[about];
  if (c.state !== 'PASS' && checked !== n) return null;
  const tone = { PASS: 'good', FAIL: 'bad' }[c.state] || 'warn';
  return h('div', { class: 'notice ' + tone, role: 'status' },
    h('strong', {}, c.state === 'PASS' ? 'Done. ' : about < n ? `Step ${about + 1} is not finished. ` : 'Not yet. '), c.feedback,
    c.evidence && h('ul', {}, c.evidence.map((x) => h('li', {}, x))));
}

function accessPanel(s) {
  const cmd = 'eval "$(akslab context --shell)"';
  return h('div', {},
    h('p', {}, 'Work in your own terminal. This sets the variables below, without changing your global kubeconfig:'),
    h('div', { class: 'copy' }, h('pre', {}, cmd), copyButton(() => cmd)),
    s.private && h('p', { class: 'notice warn' }, 'The Kubernetes API of this session is private; kubectl on this computer cannot reach it.'),
    h('dl', { class: 'facts' }, s.variables.flatMap(([k, v]) => [h('dt', {}, h('code', {}, k)), h('dd', {}, v)])));
}

function hintsPanel(s) {
  const rest = s.hintsTotal - s.hints.length;
  return h('div', {},
    s.hints.map((text, i) => { const el = prose(text); el.prepend(h('h2', {}, `Hint ${i + 1}`)); return el; }),
    !s.hints.length && h('p', { class: 'muted' }, 'Hints go from a direction to look in to almost the answer.'),
    rest > 0 && h('div', { class: 'actions' }, h('button', { type: 'button', id: 'hint', disabled: busy(), onclick: () => act('hint', { session: s.id }) }, `Show hint ${s.hints.length + 1} of ${s.hintsTotal}`)));
}

function resultPanel(s) {
  const r = s.report;
  if (!r) return h('p', { class: 'muted' }, 'Not checked yet. A check looks at the actual state in Azure and Kubernetes and repairs nothing.');
  const tone = { PASS: 'good', FAIL: 'bad', ERROR: 'warn', SKIPPED: 'muted' };
  return h('div', {},
    h('p', { class: 'score-total' }, `${r.score} of ${r.maxScore}`),
    h('p', { class: 'muted' }, 'Checked at ' + clock(r.finishedAt)),
    h('ul', { class: 'checks' }, r.checks.map((c) => h('li', {},
      h('span', { class: 'state ' + tone[c.state] }, c.state),
      h('div', {}, h('strong', {}, c.title), c.state !== 'PASS' && h('p', {}, c.feedback),
        c.state !== 'PASS' && c.evidence && h('ul', {}, c.evidence.map((x) => h('li', {}, x)))),
      h('span', { class: 'muted' }, `${c.points}/${c.maxPoints}`)))));
}

function solutionPanel(s) {
  if (s.solution) return prose(s.solution);
  return h('div', {}, h('p', {}, 'The solution explains the cause, the repair and why the shortcuts are wrong.'),
    h('div', { class: 'actions' }, h('button', { type: 'button', id: 'solution', disabled: busy(),
      onclick: () => confirm('Show the solution?', 'This reveals the complete solution and is recorded in the session.', 'Show solution', () => act('solution', { session: s.id })) }, 'Show solution')));
}

function activityPanel(s) {
  return h('div', {},
    h('p', { class: 'muted' }, `Session ${s.id}, built by ${backends[s.backend]}`, s.reason && '. ' + s.reason),
    h('ol', { class: 'log' }, s.events.map((e) => h('li', {}, h('time', { datetime: e.time }, clock(e.time)), e.message))),
    h('div', { class: 'actions' }, h('button', { type: 'button', id: 'refresh', disabled: busy(), onclick: () => act('refresh', { session: s.id }) }, 'Compare with the cloud')));
}

const clock = (t) => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

function confirm(title, text, action, then) {
  const close = () => dialog.close();
  dialog.replaceChildren(h('h2', { id: 'dialog-title' }, title), h('p', {}, text), h('div', { class: 'actions' },
    h('button', { type: 'button', class: 'danger', onclick: () => { close(); then(); } }, action),
    h('button', { type: 'button', autofocus: true, onclick: close }, 'Keep as is')));
  dialog.setAttribute('aria-labelledby', 'dialog-title');
  dialog.showModal();
}

function tick() {
  const el = document.getElementById('left');
  if (!el || !state.session) return;
  const minutes = Math.ceil((new Date(state.session.expiresAt) - Date.now()) / 60000);
  el.textContent = minutes > 0 ? duration(minutes) + ' left' : 'expired';
  el.classList.toggle('bad', minutes <= 15);
}
setInterval(() => { if (state) tick(); }, 10000);
refresh();
