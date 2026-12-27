'use strict';

// The token arrives in the fragment, stays in this tab and is sent as a header.
if (location.hash.length > 1) {
  sessionStorage.setItem('token', location.hash.slice(1));
  history.replaceState(history.state, '', '/');
}
const token = sessionStorage.getItem('token') || '';
const main = document.getElementById('main');
const dialog = document.getElementById('dialog');

let catalog = null;
let state = null;
let shown = '';          // the state that is on screen
let place = history.state || { page: 'labs' }; // page 'labs', 'scenario' (with id) or 'service'
let form = { backend: 'bicep', budget: '', email: '' }; // for the expiry service
let health = { of: '' }; // of the expiry service: the installation it is about, and the finding
let choice = {};         // backend and minutes per scenario
let prices = {};         // estimates by scenario and lifetime
let tab = '';            // empty: the most useful one
let step = null;         // the tutorial step on screen; null: the first unfinished one
let checked = null;      // the step the user had checked last
const opened = new Set(); // steps whose commands are shown
let dismissed = null;    // a job error the user closed

const systemDark = matchMedia('(prefers-color-scheme: dark)');
const isDark = () => (document.documentElement.dataset.theme || (systemDark.matches ? 'dark' : 'light')) === 'dark';
function showTheme() {
  const label = isDark() ? 'Switch to light mode' : 'Switch to dark mode';
  const button = document.getElementById('theme');
  button.title = label;
  button.setAttribute('aria-label', label);
  document.getElementById('moon').toggleAttribute('hidden', isDark());
  document.getElementById('sun').toggleAttribute('hidden', !isDark());
}
document.getElementById('theme').addEventListener('click', () => {
  const next = isDark() ? 'light' : 'dark';
  if ((next === 'dark') === systemDark.matches) { // back to following the system
    localStorage.removeItem('theme');
    delete document.documentElement.dataset.theme;
  } else {
    localStorage.setItem('theme', next);
    document.documentElement.dataset.theme = next;
  }
  showTheme();
});
systemDark.addEventListener('change', showTheme);
showTheme();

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

// Official product icons. Their terms ask for the full product name next to each; see NOTICE.md.
const products = {
  aks: ['azure/aks', 'Azure Kubernetes Service'], registry: ['azure/registry', 'Azure Container Registry'], disk: ['azure/disk', 'Azure managed disks'],
  group: ['azure/group', 'Resource group'], identity: ['azure/identity', 'Managed identity'], automation: ['azure/automation', 'Automation account'],
  network: ['azure/network', 'Azure Virtual Network'], address: ['azure/address', 'Public IP address'],
  firewall: ['azure/firewall', 'Azure Firewall'], vault: ['azure/vault', 'Azure Key Vault'], storage: ['azure/storage', 'Storage account'],
  vm: ['azure/vm', 'Azure virtual machine'], nodes: ['azure/nodes', 'Virtual machine scale sets'],
  monitor: ['azure/monitor', 'Azure Monitor'], grafana: ['azure/grafana', 'Azure Managed Grafana'], openai: ['azure/openai', 'Azure OpenAI'],
  pod: ['kubernetes/pod', 'Kubernetes Pod'], deploy: ['kubernetes/deploy', 'Kubernetes Deployment'], svc: ['kubernetes/svc', 'Kubernetes Service'],
  pvc: ['kubernetes/pvc', 'Persistent volume claim'], ns: ['kubernetes/ns', 'Kubernetes namespace'], role: ['kubernetes/role', 'Kubernetes role'],
};
// What a lab is about, the most telling first. Only what its public description already
// says: an icon must not give the answer away.
const uses = {
  'aks-001': ['registry', 'aks'], 'aks-002': ['disk', 'aks'], 'aks-003': ['nodes', 'aks'], 'aks-004': ['vault', 'identity', 'aks'],
  'aks-005': ['network', 'aks'], 'aks-006': ['ns', 'identity', 'aks'], 'aks-007': ['aks', 'nodes'], 'aks-008': ['vm', 'network', 'aks'],
  'aks-009': ['firewall', 'aks'], 'aks-010': ['network', 'firewall', 'vm', 'aks'], 'aks-011': ['pvc', 'aks'], 'aks-012': ['aks'],
  'aks-013': ['svc', 'aks'], 'aks-014': ['aks', 'network', 'identity', 'deploy', 'address'],
  'aks-015': ['pod', 'aks'], 'aks-016': ['pod', 'aks'], 'aks-017': ['deploy', 'aks'], 'aks-018': ['disk', 'aks'],
  'aks-019': ['network', 'aks'], 'aks-020': ['deploy', 'aks'], 'aks-021': ['role', 'aks'], 'aks-022': ['pod', 'aks'],
  'aks-023': ['vm', 'network', 'aks'], 'aks-024': ['network', 'aks'], 'aks-025': ['pod', 'aks'], 'aks-026': ['svc', 'network', 'aks'],
  'aks-027': ['pod', 'aks'], 'aks-028': ['ns', 'aks'], 'aks-029': ['deploy', 'aks'], 'aks-030': ['disk', 'aks'],
  'aks-031': ['vault', 'identity', 'aks'], 'aks-032': ['nodes', 'aks'],
  'aks-033': ['deploy', 'aks'], 'aks-034': ['svc', 'aks'], 'aks-035': ['network', 'aks'], 'aks-036': ['grafana', 'monitor', 'aks'],
  'aks-037': ['pod', 'role', 'aks'], 'aks-038': ['openai', 'identity', 'aks'],
  'aks-039': ['pod', 'disk', 'aks'], 'aks-040': ['openai', 'identity', 'disk', 'aks'], 'aks-041': ['pod', 'aks'],
  'aks-042': ['pod', 'aks'], 'aks-043': ['disk', 'pod', 'aks'], 'aks-044': ['network', 'pod', 'aks'],
};
const stepProducts = {
  'aks-014': ['network', 'identity', 'aks', 'role', 'deploy', 'address'],
  'aks-033': ['aks', 'aks', 'deploy', 'deploy'],
  'aks-034': ['aks', 'ns', 'pod', 'svc', 'svc'],
  'aks-035': ['aks', 'ns', 'pod', 'pod', 'pod'],
  'aks-036': ['monitor', 'grafana', 'aks', 'pod', 'monitor'],
  'aks-037': ['deploy', 'role', 'pod', 'pod', 'role'],
  'aks-038': ['openai', 'identity', 'pod', 'deploy'],
  'aks-039': ['pod', 'deploy', 'pod', 'pod', 'deploy'],
  'aks-040': ['openai', 'identity', 'disk', 'deploy', 'pod'],
};
const usesOf = (id) => uses[id] || ['aks'];

function product(key, cls = '') {
  const [file, name] = products[key];
  return h('span', { class: 'product ' + cls }, h('img', { src: `icons/${file}.svg`, alt: '', width: 24, height: 24 }), name);
}

/** The architecture that the first tutorial builds. */
function diagram() {
  const tile = (key, x, y, size, label) => {
    const pad = size * .22;
    return `<rect class="tile" x="${x}" y="${y}" width="${size}" height="${size}" rx="14"/><image href="icons/${products[key][0]}.svg" x="${x + pad}" y="${y + pad}" width="${size - 2 * pad}" height="${size - 2 * pad}"/>`
      + (label ? `<text x="${x + size / 2}" y="${y + size + 20}" text-anchor="middle">${label}</text>` : '');
  };
  const box = (x, y, w, h, label) => `<rect class="box" x="${x}" y="${y}" width="${w}" height="${h}" rx="18"/><text x="${x + 18}" y="${y + 29}">${label}</text>`;
  const el = h('div', { class: 'diagram', 'aria-hidden': 'true' });
  const path = 'M92 212H226M290 212H352M352 212C376 212 366 159 400 159M352 212H400M352 212C376 212 366 265 400 265';
  el.innerHTML = `<svg viewBox="0 0 600 420">${box(2, 2, 596, 416, 'Resource group')}${box(166, 48, 416, 260, 'Virtual network')}${box(196, 92, 366, 200, 'Azure Kubernetes Service')}
    <path class="wire" d="${path}M379 338V292"/><path class="flow" d="${path}"/>
    ${tile('address', 28, 180, 64, 'Public IP')}${tile('svc', 226, 180, 64, 'Service')}
    ${[138, 191, 244].map((y) => `<rect class="tile" x="400" y="${y}" width="138" height="42" rx="12"/><image href="icons/${products.pod[0]}.svg" x="410" y="${y + 7}" width="28" height="28"/><text class="ink" x="448" y="${y + 26}">Pod</text>`).join('')}
    ${tile('identity', 351, 338, 56)}<text x="420" y="371">Managed identity</text></svg>`;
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

/** Goes to another page. The browser's Back button returns. */
function go(next) {
  place = next;
  history.pushState(place, '');
  draw();
  window.scrollTo(0, 0);
}
addEventListener('popstate', (e) => { place = e.state || { page: 'labs' }; if (state) draw(); });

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
    const first = !state;
    state = await call('GET', 'state');
    if (first && (state.servicePlan || (busy() && serviceJob(state.job)))) place = { page: 'service' };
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
  const { subscriptionId, location: region, version } = catalog.info;
  document.getElementById('info').textContent = `Subscription ${subscriptionId}, ${region}. AKSLab ${version}, on this computer only.`;
  const focus = document.activeElement && document.activeElement.id;
  main.removeAttribute('aria-busy');
  const job = state.job;
  const service = place.page === 'service';
  document.getElementById('nav').replaceChildren(
    h('button', { type: 'button', id: 'nav-labs', 'aria-current': service ? null : 'page', onclick: () => go({ page: 'labs' }) }, state.session ? 'Current lab' : 'Labs'),
    h('button', { type: 'button', id: 'nav-service', 'aria-current': service ? 'page' : null, onclick: () => go({ page: 'service' }) }, 'Expiry service',
      !state.service.installed && h('span', { class: 'todo' }, 'to do')));
  const parts = [];
  if (job && job.error && dismissed !== job.error) {
    parts.push(h('div', { class: 'notice bad', role: 'alert' }, jobNames[job.kind] + ' failed: ' + job.error, h('div', { class: 'actions' },
      h('button', { type: 'button', onclick: () => { dismissed = job.error; draw(); } }, 'Dismiss'))));
  }
  if (job && job.running) dismissed = null;
  if (!state.session) checked = step = null;
  if (service) parts.push(...servicePage());
  else if (state.session) parts.push(...sessionPage(state.session));
  else if (busy() && !serviceJob(job)) parts.push(workingPage(job));
  else if (state.plan) parts.push(reviewPage(state.plan));
  else if (place.page === 'scenario' && scenario(place.id)) parts.push(detail(scenario(place.id)));
  else parts.push(...browsePage());
  main.replaceChildren(...parts);
  tick();
  if (focus) document.getElementById(focus)?.focus({ preventScroll: true });
}

const serviceJob = (job) => job.kind === 'prepare-bootstrap' || job.kind === 'bootstrap';
const jobNames = { 'prepare-bootstrap': 'Preflight of the expiry service', bootstrap: 'Installing the expiry service', prepare: 'Preflight', start: 'Start', check: 'Check', destroy: 'Destroy', refresh: 'Refresh' };

const groups = [
  ['Tutorials', 'Set up something advanced, one explained step at a time.', ['tutorial']],
  ['Incidents', 'Something is broken. Find the cause and repair it.', ['break-fix']],
  ['Customer requests', 'Everything works, and the customer wants something new.', ['request']],
  ['Build and operate', 'Design a platform, or keep one running.', ['build', 'day-2']],
];

function browsePage() {
  const all = catalog.scenarios;
  const first = all.find((s) => s.mode === 'tutorial');
  const done = all.filter((s) => state.progress[s.id]?.best === 100).length;
  return [
    first && h('section', { class: 'band hero' },
      h('div', {},
        h('p', {}, 'New to AKS? Begin here.'),
        h('h1', {}, first.title),
        h('p', { class: 'lead' }, first.summary),
        h('div', { class: 'actions' }, h('button', { type: 'button', class: 'light', id: first.id, onclick: () => go({ page: 'scenario', id: first.id }) }, 'Open the tutorial'),
          h('span', {}, state.progress[first.id]?.best === 100 ? '✓ Completed' : `About ${first.minutes} minutes`))),
      diagram()),
    !state.service.installed && h('section', { class: 'setup' }, h('img', { src: 'icons/azure/automation.svg', alt: '', width: 44, height: 44 }),
      h('div', {}, h('h2', {}, 'Set up the expiry service first'), h('p', {}, 'It removes a lab when its time is up, even when this computer is off. No lab starts without it.')),
      h('button', { type: 'button', class: 'primary', id: 'to-service', onclick: () => go({ page: 'service' }) }, busy() ? 'Show progress' : 'Set it up')),
    h('p', { class: 'tally' }, h('progress', { value: done, max: all.length, 'aria-label': 'Completed labs' }), `${done} of ${all.length} labs completed`),
    ...groups.map(([title, text, modes]) => h('section', { class: 'group' },
      h('div', { class: 'group-head' }, h('h2', {}, title), h('p', { class: 'muted' }, text)),
      h('ul', { class: 'cards' }, all.filter((s) => s !== first && modes.includes(s.mode)).map(card)))),
  ].filter(Boolean);
}

function card(s) {
  const p = state.progress[s.id];
  return h('li', {}, h('button', { type: 'button', class: 'card', id: s.id, onclick: () => go({ page: 'scenario', id: s.id }) },
    h('span', { class: 'card-top' }, product(usesOf(s.id)[0], 'main'),
      p && h('span', { class: p.best === 100 ? 'good' : 'muted' }, p.best === 100 ? '✓ Completed' : p.best ? `Best score ${p.best}` : 'Tried')),
    h('strong', {}, s.title),
    h('span', { class: 'about' }, s.summary),
    h('span', { class: 'meta' }, level(s.difficulty), h('span', {}, `${s.minutes} min`), h('span', {}, s.id.toUpperCase()))));
}

function level(name) {
  const n = ['beginner', 'intermediate', 'advanced'].indexOf(name) + 1;
  return h('span', { class: 'level' }, h('span', { class: 'dots', 'aria-hidden': 'true' }, [1, 2, 3].map((i) => h('i', { class: i <= n ? 'on' : '' }))), name[0].toUpperCase() + name.slice(1));
}

function detail(s) {
  const c = choice[s.id] = choice[s.id] || { backend: s.backends[0], minutes: s.defaultTtl };
  const times = [];
  for (let m = 60; m <= s.maximumTtl; m += 30) times.push(m);
  const price = h('p', { class: 'price', id: 'price' }, '…');
  const about = h('p', { class: 'muted' }, 'Calculating the price');
  const refused = h('p', { class: 'notice warn', hidden: true });
  const ready = state.service.installed;
  const review = h('button', { type: 'button', class: 'primary', id: 'review', disabled: busy(),
    onclick: () => act('prepare', { scenario: s.id, backend: c.backend, minutes: c.minutes }) }, 'Review costs and start');
  loadPrice(s.id, c.minutes).then((r) => {
    price.textContent = r.error ? 'No price' : euro(r.estimate.total);
    about.textContent = r.error || `Estimate for ${duration(c.minutes)}, with tax and deletion time`;
    refused.hidden = !r.refused;
    refused.textContent = r.refused || '';
    review.disabled = Boolean(r.refused) || busy();
  });
  return h('div', {},
    h('button', { type: 'button', class: 'back', id: 'all', onclick: () => go({ page: 'labs' }) }, '← All labs'),
    h('div', { class: 'split' },
      h('section', { 'aria-labelledby': 'title' },
        h('span', { class: 'kind ' + s.mode }, kinds[s.mode]),
        h('h1', { id: 'title' }, s.title),
        h('p', { class: 'lead' }, s.summary),
        h('div', { class: 'products' }, usesOf(s.id).map((k) => product(k, 'chip'))),
        h('dl', { class: 'facts' },
          h('dt', {}, 'Topic'), h('dd', {}, s.category[0].toUpperCase() + s.category.slice(1)),
          h('dt', {}, 'Level'), h('dd', {}, level(s.difficulty)),
          h('dt', {}, 'Working time'), h('dd', {}, `about ${s.minutes} minutes`),
          h('dt', {}, s.mode === 'tutorial' ? 'You start with' : 'Deploys'), h('dd', {}, s.infrastructure),
          h('dt', {}, 'Status'), h('dd', {}, s.status === 'experimental' ? 'experimental: not yet accepted on live Azure' : s.status))),
      h('aside', { class: 'panel order', 'aria-label': 'Start' },
        price, about,
        s.backends.length > 1 && select('Deploy with', 'backend', s.backends.map((b) => [b, backends[b]]), c.backend, (v) => { c.backend = v; }),
        select('Lifetime (cannot be extended)', 'minutes', times.map((m) => [m, duration(m) + (m === s.defaultTtl ? ' (advised)' : '')]), c.minutes, (v) => { c.minutes = Number(v); }),
        refused,
        ready ? review : h('button', { type: 'button', class: 'primary', id: 'to-service', onclick: () => go({ page: 'service' }) }, 'Set up the expiry service first'),
        h('p', { class: 'muted small' }, 'Nothing is created before you approve the price.'))));
}

function select(label, id, options, value, set) {
  return h('label', { class: 'field' }, label, h('select', { id, onchange: (e) => { set(e.target.value); draw(); } },
    options.map(([v, text]) => h('option', { value: v, selected: String(v) === String(value) }, text))));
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
  return h('section', { class: 'panel narrow' },
    h('h1', {}, job.kind === 'prepare' ? 'Checking your subscription and the price' : jobNames[job.kind]),
    progressLog(job),
    h('div', { class: 'actions' }, h('button', { type: 'button', id: 'cancel', onclick: () => act('cancel') }, 'Cancel')));
}

/** What an operation did so far; the last line is what it is doing now. */
function progressLog(job) {
  const lines = job.messages.length ? job.messages : ['Working'];
  return h('ol', { class: 'progress', 'aria-live': 'polite' }, lines.map((m, i) => h('li', { class: i === lines.length - 1 ? 'working' : 'past' }, m)));
}

function servicePage() {
  const { service, servicePlan, job } = state;
  const running = busy() && serviceJob(job);
  let side;
  if (running) {
    side = h('section', { class: 'panel' }, h('h2', {}, job.kind === 'bootstrap' ? 'Installing' : 'Checking your subscription and the price'), progressLog(job),
      job.kind === 'bootstrap' ? h('p', { class: 'muted' }, 'This can take up to 20 minutes, because new permissions need time to work. Keep ', h('code', {}, 'akslab web'), ' running in the terminal; you may close this page.')
        : h('div', { class: 'actions' }, h('button', { type: 'button', id: 'cancel', onclick: () => act('cancel') }, 'Cancel')));
  } else if (servicePlan) side = serviceReview(servicePlan);
  else side = h('div', { class: 'stack' }, service.installed && serviceStatus(service), serviceForm(service));
  return [h('div', { class: 'split even' },
    h('section', {},
      h('h1', {}, 'Expiry service'),
      h('p', { class: 'lead' }, 'A small job in your own subscription that removes a lab when its time is up, even when this computer is off.'),
      h('h2', {}, 'What it creates'),
      h('ul', { class: 'creates' }, h('li', {}, product('group'), h('span', {}, h('code', {}, service.resourceGroup), ' stays until you uninstall it')),
        h('li', {}, product('automation'), h('span', {}, 'looks for expired labs every hour')), h('li', {}, product('storage'), h('span', {}, 'holds the list of labs'))),
      h('h2', {}, 'What it may do'),
      h('ul', {}, h('li', {}, 'Read the names and tags of resource groups in this subscription'), h('li', {}, 'Read and write its own list of labs'), h('li', {}, 'Delete a lab: it gets Contributor on the resource groups of that lab only, when the lab starts')),
      h('p', { class: 'muted' }, 'You need the Owner role on the subscription. To remove the service, run ', h('code', {}, 'akslab bootstrap --uninstall'), ' in your terminal.')),
    side)];
}

function serviceStatus(service) {
  const text = h('p', { role: 'status' });
  const show = (f) => {
    text.className = 'notice ' + (!f ? 'muted' : f.severity === 'OK' ? 'good' : 'warn');
    text.textContent = !f ? 'Asking Azure how the service is doing…' : f.severity === 'OK' ? `Working: ${f.detail.replace(/m0s\b/, ' min')}.` : `Needs attention: ${f.detail}.` + (f.remedy === 'akslab bootstrap' ? ' Update it below.' : f.remedy ? ` Try: ${f.remedy}` : '');
  };
  if (health.of !== service.installedAt) {
    const mine = health = { of: service.installedAt };
    mine.answer = call('POST', 'service').catch((e) => ({ severity: 'WARNING', detail: e.message }));
  }
  show(health.finding);
  const mine = health;
  mine.answer.then((f) => { mine.finding = f; if (mine === health) show(f); });
  return h('section', { class: 'panel' }, h('h2', {}, 'Installed'), text,
    h('dl', { class: 'facts' }, h('dt', {}, 'Built by'), h('dd', {}, backends[service.backend]), h('dt', {}, 'Region'), h('dd', {}, service.location),
      h('dt', {}, 'Last updated'), h('dd', {}, new Date(service.installedAt).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }))),
    h('div', { class: 'actions' }, h('button', { type: 'button', id: 'again', onclick: () => { health = { of: '' }; draw(); } }, 'Check again')));
}

function serviceForm(service) {
  const input = (label, key, props) => h('label', { class: 'field' }, label, h('input', { id: 'service-' + key, value: form[key], oninput: (e) => { form[key] = e.target.value; }, ...props }));
  const backend = service.installed ? service.backend : form.backend;
  const submit = () => {
    const budget = Number(form.budget || 0), email = form.email.trim();
    if (!Number.isInteger(budget) || budget < 0) return problem('The budget must be a whole number.');
    return act('prepare-bootstrap', { backend, budget, emails: email ? email.split(/[\s,;]+/) : [] });
  };
  return h('section', { class: 'panel order' },
    h('h2', {}, service.installed ? 'Update or repair' : 'Install'),
    service.installed && h('p', {}, 'Installing again updates the service and repeats its health check. If you set a budget alert before, enter it again.'),
    !service.installed && select('Build with', 'service-backend', ['bicep', 'terraform'].map((b) => [b, backends[b]]), form.backend, (v) => { form.backend = v; }),
    h('fieldset', {}, h('legend', {}, 'Budget alert (optional)'),
      input('EUR per month', 'budget', { type: 'number', min: 1, step: 1, inputmode: 'numeric', placeholder: 'none' }),
      input('Send it to', 'email', { type: 'text', inputmode: 'email', autocomplete: 'email', placeholder: 'you@example.com' })),
    h('p', { class: 'muted small' }, 'Azure sends an email at 50, 80 and 100%. It does not stop the spending.'),
    h('button', { type: 'button', class: 'primary', id: 'service-review', disabled: busy(), onclick: submit }, service.installed ? 'Review the update' : 'Review costs and install'),
    h('p', { class: 'muted small' }, 'Nothing is created before you approve the price.'));
}

function serviceReview(p) {
  return h('section', { class: 'panel' },
    h('h2', {}, p.update ? 'Review the update' : 'Review the installation'),
    h('p', { class: 'price' }, euro(p.estimate.total)), h('p', { class: 'muted' }, 'Estimate per month, with tax, plus cents for storage. This continues until you uninstall the service.'),
    h('dl', { class: 'facts' }, h('dt', {}, 'Subscription'), h('dd', {}, p.subscription), h('dt', {}, 'Region'), h('dd', {}, p.location), h('dt', {}, 'Built by'), h('dd', {}, backends[p.backend]),
      h('dt', {}, 'Budget alert'), h('dd', {}, p.budget ? `EUR ${p.budget} per month, to ${p.emails.join(', ')}` : p.update ? 'not set in this update' : 'none')),
    h('div', { class: 'actions' }, h('button', { type: 'button', class: 'primary', id: 'service-install', onclick: () => act('bootstrap', { plan: p.id }) }, p.update ? 'Update these resources' : 'Create these resources'),
      h('button', { type: 'button', id: 'back', onclick: () => act('cancel') }, 'Back')));
}

function reviewPage(p) {
  const over = p.overSessionLimit || p.overMonthlyBudget;
  const manual = p.backend === 'manual';
  const start = h('button', { type: 'button', class: 'primary', id: 'start', disabled: over,
    onclick: () => { tab = 'ticket'; step = checked = null; opened.clear(); act('start', { plan: p.id, acceptCost: over }); } }, manual ? 'Start the tutorial' : 'Create these billable resources');
  const e = p.estimate;
  return h('section', { class: 'panel narrow' },
    h('h1', {}, 'Review: ' + scenario(p.scenario).title),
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
    h('div', { class: 'band session-head' },
      h('div', {},
        h('h1', {}, sc ? sc.title : s.scenario),
        h('p', { 'aria-live': 'polite' }, h('span', { class: 'pill' + (/FAILED|PENDING/.test(s.state) ? ' alarm' : '') }, states[s.state] || s.state),
          h('span', { class: 'left', id: 'left' }), h('span', {}, `Estimate ${euro(s.estimateEur)}`))),
      h('div', { class: 'actions' },
        s.usable && !tutorial && h('button', { type: 'button', class: 'light', id: 'check', disabled: busy(), onclick: () => { tab = 'result'; act('check', { session: id }); } }, 'Check my solution'),
        starting
          ? h('button', { type: 'button', id: 'cancel', onclick: () => confirm('Cancel the start?', 'AKSLab stops the deployment and removes what was already created. That takes a few minutes.', 'Cancel and remove', () => act('cancel')) }, 'Cancel start')
          : h('button', { type: 'button', id: 'destroy', disabled: busy(), onclick: () => confirm('Destroy this session?', `This deletes ${s.resourceGroups.join(' and ')}, with everything in them.`, 'Destroy', () => { tab = 'activity'; act('destroy', { session: id }); }) }, 'Destroy'))),
    running && h('p', { class: 'working', 'aria-live': 'polite' }, running.messages.at(-1) || jobNames[running.kind] + ' is running'),
    s.expired && !running && h('p', { class: 'notice warn' }, 'The lifetime has passed. The expiry service removes this lab; Destroy does it now and confirms the result.'),
    s.state === 'CLEANUP_PENDING' && !running && h('p', { class: 'notice bad' }, 'Azure has not finished the removal, so costs may continue. Destroy again; the expiry service also keeps trying.'),
    s.state === 'COMPLETED' && !running && h('p', { class: 'notice good' }, (tutorial ? 'All steps are done, and everything works. ' : 'All checks passed. ') + 'Destroy the session to stop the costs.'),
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
  const show = (to) => { step = to; draw(); window.scrollTo(0, 0); };
  const commands = h('details', { open: opened.has(n), ontoggle: (e) => { if (e.target.open) opened.add(n); else opened.delete(n); } },
    h('summary', { id: 'commands' }, 'Show the commands'), prose(at.commands));
  return h('div', { class: 'steps' },
    h('nav', { 'aria-label': 'Steps' }, h('ol', {}, s.steps.map((x, i) => {
      const done = i < s.stepsDone;
      return h('li', {}, h('button', { type: 'button', id: 'step-' + i, 'aria-current': i === n ? 'step' : null, onclick: () => show(i) },
        h('span', { class: 'mark' + (done ? ' good' : ''), 'aria-hidden': 'true' }, done ? '✓' : String(i + 1)), h('span', {}, x.title, done && h('span', { class: 'hidden' }, ' (done)'))));
    }))),
    h('div', { class: 'step' },
      h('div', { class: 'step-top' }, h('p', { class: 'muted' }, `Step ${n + 1} of ${s.steps.length}`), stepProducts[s.scenario]?.[n] && product(stepProducts[s.scenario][n], 'chip')),
      h('h2', {}, at.title),
      prose(at.text),
      commands,
      stepResult(s, n),
      h('div', { class: 'actions' },
        h('button', { type: 'button', class: n < s.stepsDone ? '' : 'primary', id: 'check', disabled: busy(), onclick: () => { step = checked = n; act('check', { session: s.id }); } }, n < s.stepsDone ? 'Check again' : 'Check this step'),
        n < s.stepsDone && n < last && h('button', { type: 'button', class: 'primary', id: 'next', onclick: () => show(n + 1) }, `Next: ${s.steps[n + 1].title}`))));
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
    rest === 0 && h('p', { class: 'notice' }, s.steps ? 'Still stuck? Every step has the complete commands.' : 'Still stuck? The solution explains the answer, with the commands for every step.'),
    h('div', { class: 'actions' }, rest > 0 && h('button', { type: 'button', class: 'primary', id: 'hint', disabled: busy(), onclick: () => act('hint', { session: s.id }) }, `Show hint ${s.hints.length + 1} of ${s.hintsTotal}`), answerButton(s, rest === 0)));
}

/** The way out for who is stuck: the commands of the tutorial step, or the solution. */
function answerButton(s, primary) {
  const cls = primary ? 'primary' : '';
  const n = Math.min(step ?? s.stepsDone, s.steps ? s.steps.length - 1 : 0);
  if (s.steps) return h('button', { type: 'button', class: cls, id: 'answer', onclick: () => { opened.add(n); tab = 'steps'; draw(); } }, `Show the commands of step ${n + 1}`);
  const show = () => { tab = 'solution'; draw(); };
  if (s.solution) return h('button', { type: 'button', class: cls, id: 'answer', onclick: show }, 'Go to the solution');
  return h('button', { type: 'button', class: cls, id: 'answer', disabled: busy(),
    onclick: () => confirm('Show the solution?', 'You see the complete answer, with the commands for every step. The session records this, but you can still carry out the steps and check your work.', 'Show solution',
      () => { tab = 'solution'; act('solution', { session: s.id }); }) }, 'Show the solution');
}

function resultPanel(s) {
  const r = s.report;
  if (!r) return h('p', { class: 'muted' }, 'Not checked yet. A check looks at the actual state in Azure and Kubernetes and repairs nothing.');
  const tone = { PASS: 'good', FAIL: 'bad', ERROR: 'warn', SKIPPED: 'muted' };
  return h('div', {},
    h('p', { class: 'price' }, `${r.score} of ${r.maxScore}`),
    h('progress', { value: r.score, max: r.maxScore, 'aria-label': 'Score' }),
    h('p', { class: 'muted' }, 'Checked at ' + clock(r.finishedAt)),
    h('ul', { class: 'checks' }, r.checks.map((c) => h('li', {},
      h('span', { class: 'state ' + tone[c.state] }, c.state),
      h('div', {}, h('strong', {}, c.title), c.state !== 'PASS' && h('p', {}, c.feedback),
        c.state !== 'PASS' && c.evidence && h('ul', {}, c.evidence.map((x) => h('li', {}, x)))),
      h('span', { class: 'muted' }, `${c.points}/${c.maxPoints}`)))),
    r.score < r.maxScore && h('div', { class: 'actions' }, s.hints.length < s.hintsTotal && h('button', { type: 'button', id: 'to-hints', onclick: () => { tab = 'hints'; draw(); } }, 'Go to the hints'), answerButton(s, false)));
}

function solutionPanel(s) {
  if (s.solution) return prose(s.solution);
  return h('div', {}, h('p', {}, 'The solution explains the answer, with the commands for every step, and why the shortcuts are wrong.'),
    h('div', { class: 'actions' }, answerButton(s, false)));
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
  el.classList.toggle('alarm', minutes <= 15);
}
setInterval(() => { if (state) tick(); }, 10000);
refresh();
