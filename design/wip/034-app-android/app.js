// Interactive mock of the Android app. Each phone has its own state; render() redraws one phone.
const esc = s => String(s).replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);
const icon = (n, c = '') => `<svg class="i ${c}" viewBox="0 0 24 24" aria-hidden="true">${ICONS[n]}</svg>`;

/* ---------- Data read from git.ervisio.app on 22 December ---------- */
const run = (n, name, state, by, when, dur, jobs) => ({ n, name, state, by, when, dur, jobs });
const file = (d, n, t = '') => [d, n, t];
const PROJECTS = [
  {
    id: 'repo', owner: 'ErvisioDev', name: 'ErvisioRepo', ini: 'ER', color: '#1b2233', logo: true, vis: 'Privato', last: '15 dic', tree: TREE.root,
    commits: [['chore(release): prepare ErvisioRepo v1.36.0', '9691e17', 'Riccardo Reccia', '15 dic'], ['docs(changelog): list the AI connector pages', '4100cd1', 'Riccardo Reccia', '15 dic'], ['feat(mcp): add the MCP server on /mcp with the connector tool catalog', '2bd80c4', 'Riccardo Reccia', '15 dic'], ['feat(web): add AI connector consent page, connections settings and admin connectors', 'fd0ec6e', 'Riccardo Reccia', '15 dic'], ['feat(oauth): add MCP connector authorization server and connector grants', 'db65c25', 'Riccardo Reccia', '15 dic']],
    pulls: [],
    todo: [['Impostare nome tab browser con il formato: Ervisio - NomeRepo', '16 dic']],
    runs: [run(17, 'CI', 'err', 'Fonlogen', '9 dic', '6m 15s', [['go', 'err', '6m 15s'], ['web', 'ok', '1m 56s'], ['generate-drift', 'ok', '2m 09s']]), run(12, 'Release image', 'err', 'Fonlogen', '9 dic', '21s'), run(16, 'CI', 'err', 'Fonlogen', '9 dic', '9m 07s'), run(11, 'Release image', 'err', 'Fonlogen', '9 dic', '22s'), run(15, 'CI', 'err', 'Fonlogen', '8 dic', '7m 12s')],
    releases: [['v1.19.0', 'ErvisioRepo v1.19.0', '20 nov', 3, 'Kekko'], ['v1.18.0', 'ErvisioRepo v1.18.0', '19 nov', 3, 'Kekko'], ['v1.16.3', 'ErvisioRepo v1.16.3', '18 nov', 3, 'Kekko']],
  },
  {
    id: 'code', owner: 'ErvisioDev', name: 'ErvisioCode', ini: 'EC', color: '#8250df', vis: 'Pubblico', last: '13 dic',
    tree: [file(1, '.ai_context', '1 mese'), file(1, '.context', '2 sett'), file(1, '.ervisio', '1 sett'), file(1, '.husky', '1 mese'), file(1, 'docs', '1 sett'), file(1, 'packages', '1 sett'), file(1, 'patches', '1 mese'), file(1, 'script', '1 mese'), file(1, 'sdks', '1 mese'), file(1, 'specs', '3 sett')],
    commits: [['chore(release): ErvisioCode v1.13.2', 'eb1a040', 'Riccardo Reccia', '13 dic'], ['fix(release): allow redirects while verifying single-byte downloads', '49e7ae4', 'Riccardo Reccia', '12 dic'], ['chore(release): ErvisioCode v1.13.1', '27f3f46', 'Riccardo Reccia', '12 dic'], ['feat(tui): show elapsed time beside background tasks', '8ef35ea', 'Riccardo Reccia', '12 dic']],
    pulls: [],
    todo: [['Bun RAM usage da limitare in idle (quando non ha task, subagents, shell) o da ottimizzare', '14 dic']],
    runs: [run(50, 'Release', 'ok', 'Fonlogen', '13 dic', '12m 38s'), run(49, 'Release', 'off', 'Fonlogen', '13 dic', '1m 52s'), run(48, 'Release', 'ok', 'Fonlogen', '12 dic', '9m 54s'), run(47, 'Release', 'ok', 'Fonlogen', '12 dic', '10m 02s'), run(46, 'Release', 'err', 'Fonlogen', '12 dic', '12m 38s')],
    releases: [['v1.13.2', 'ErvisioCode v1.13.2', '13 dic', 19, 'ervisio-actions[bot]'], ['v1.13.1', 'ErvisioCode v1.13.1', '12 dic', 19, 'ervisio-actions[bot]'], ['v1.13.0', 'ErvisioCode v1.13.0', '12 dic', 19, 'ervisio-actions[bot]']],
  },
  {
    id: 'nuc', owner: 'NucleonEngine', name: 'NucleonEngine', ini: 'NE', color: '#bc4c00', vis: 'Privato', last: '22 dic',
    tree: ['.github', 'cmake', 'docs', 'editor', 'engine', 'live', 'player', 'plugins', 'reports', 'resources', 'samples', 'tests', 'tools'].map(n => file(1, n)).concat(['AGENTS.md', 'CMakeLists.txt', 'LICENSE', 'README.md'].map(n => file(0, n))),
    commits: [['Split glmodern.cpp into one file per feature, compiled in pieces by development builds', 'f663676', 'Kekko16004', '22 dic'], ['Add renderer live coding, full shader reload, renderer restart, live toggles and the fast benchmark', 'fc8ff1d', 'Kekko16004', '22 dic'], ['Update renderer shaders and D3D12 RHI; add build flights header and test', 'a4d323f', 'Riccardo Reccia', '21 dic'], ['Enable the nine Lua scheduling and cache optimizations by default', '0a8e070', 'Kekko16004', '20 dic']],
    pulls: [['Build full Nucleon release drafts on Ervisio', 1, 'ci/full-release', '9 dic']],
    todo: [['Fixare luce che attraversa mura/porte', '19 dic'], ['Character Creator', '17 dic'], ['VFX: caricare pack e convertire per Nucleon', '17 dic'], ['Neve buggata negli interni', '16 dic']],
    runs: [run(11, 'Release', 'err', 'Fonlogen', '9 dic', '24h 1m'), run(10, 'Release', 'off', 'Fonlogen', '9 dic', '47s'), run(9, 'Release', 'err', 'Fonlogen', '9 dic', '14m 30s'), run(8, 'Release', 'err', 'Fonlogen', '9 dic', '3m 07s'), run(6, 'Release', 'ok', 'Kekko', '3 dic', '2m 12s')],
    releases: [],
  },
];
const SEC = { feed: ['clock', 'Attività'], code: ['code', 'Codice'], issues: ['issue', 'Issue'], pulls: ['pr', 'Pull request'], todo: ['todo', 'ToDo'], actions: ['play', 'Actions'], releases: ['pkg', 'Release'], commits: ['commit', 'Commit'], home: ['home', 'Home'], inbox: ['bell', 'Notifiche'], me: ['user', 'Profilo'] };
const STATE = { ok: ['check', 'Riuscito'], err: ['x', 'Fallito'], off: ['skip', 'Annullato'], run: ['clock', 'In coda'] };
const VARIANTS = [
  { id: 'a', name: 'Barra classica', text: 'Cinque tab fisse sotto per il progetto aperto. Il nome in alto apre l\'elenco dei progetti.', start: 'code', why: [['Punto forte', 'chiunque la capisce subito, ha icona e nome sempre visibili.'], ['Limite', 'ToDo e Release stanno dentro Altro, un tocco in più.']] },
  { id: 'b', name: 'Progetti aperti', text: 'I progetti sono schede in basso, come in un browser. Sotto, le sei sezioni di quello attivo.', start: 'actions', why: [['Punto forte', 'passi da un progetto all\'altro con un tocco e ognuno ricorda dove eri. La linea colorata dice se l\'ultimo run è passato.'], ['Limite', 'la barra è doppia e toglie una riga al contenuto.']] },
  { id: 'c', name: 'Menu laterale', text: 'Scorri da sinistra per organizzazioni e progetti. Sotto restano tre tab in parole, con i conteggi.', start: 'todo', why: [['Punto forte', 'regge bene tanti progetti e organizzazioni, e lascia lo schermo più pulito.'], ['Limite', 'per cambiare progetto servono due gesti.']] },
  { id: 'd', name: 'Dock e attività', text: 'Ogni progetto si apre su ciò che è successo. Dock flottante sotto, con un tasto + per creare.', start: 'feed', why: [['Punto forte', 'vedi subito un run fallito e lo rilanci da lì. È la più diversa dal sito.'], ['Limite', 'il dock copre un po\' il fondo delle liste.']] },
];
const S = {};
VARIANTS.forEach(v => { S[v.id] = { p: 0, sec: v.start, mem: {}, sheet: null, dir: null, open: null, run: null, msg: '' }; });

/* ---------- Pieces ---------- */
const act = (a, x = '') => `data-a="${a}" data-x="${esc(x)}"`;
const avatar = (p, c = '') => `<span class="av ${c}" style="--c:${p.color}">${p.logo ? '<img src="logo.png" alt="">' : p.ini}</span>`;
const stateIcon = s => icon(STATE[s][0], s + (s === 'run' ? ' spin' : ''));
const openTodo = p => p.todo.filter(t => !t[2]).length;
const count = (p, s) => s === 'todo' ? openTodo(p) : s === 'pulls' ? p.pulls.length : 0;
const cur = on => on ? 'aria-current="true"' : '';
const none = (ic, t, d, b) => `<div class="none"><div>${icon(ic)}</div><strong>${t}</strong><p>${d}</p>${b ? `<button class="bt pri" ${act('msg', b + ': si apre il modulo')}>${b}</button>` : ''}</div>`;

const runRow = r => `<li><button class="row" ${act('run', r.n + '|' + r.name)}>${stateIcon(r.state)}<span><strong>${r.name} #${r.n}</strong><small>${STATE[r.state][1]}, avviato da ${r.by}</small></span><time>${r.when}<br>${r.dur}</time></button></li>`;
const todoRow = (t, i, k) => `<li class="${t[2] ? 'done' : ''}"><button class="row two" ${act('tick', k + '|' + i)} aria-pressed="${!!t[2]}"><b class="ck">${icon('check')}</b><span><strong>${esc(t[0])}</strong><small>Creata il ${t[1]}</small></span></button></li>`;

const VIEW = {
  code(p, s) {
    if (s.open) {
      const lines = TREE.text[s.open];
      return `<div class="hh"><h2 class="h cut">${esc(s.open)}</h2></div><div class="box"><div class="strip"><span>${lines.length} righe mostrate</span><button class="bt" ${act('msg', 'Contenuto copiato')}>${icon('copy')}Copia</button></div><pre tabindex="0">${lines.map((l, i) => `<span><i>${i + 1}</i>${esc(l) || ' '}</span>`).join('')}</pre></div>`;
    }
    const list = s.dir ? TREE.kids[s.dir] : p.tree, c = p.commits[0];
    return `<div class="ctl"><button class="bt w" ${act('msg', 'Elenco dei branch')}>${icon('branch')}<span class="mono cut">main</span>${icon('down')}</button><button class="bt" aria-label="Cerca un file" ${act('msg', 'Ricerca nei file')}>${icon('search')}</button><button class="bt" ${act('msg', 'Indirizzo di clone copiato')}>${icon('copy')}Clona</button></div>
    <div class="box">${s.dir ? `<div class="strip"><b>${esc(s.dir)}</b><span>${list.length} elementi</span></div>` : `<button class="strip" ${act('sec', 'commits')}><b>${c[2].split(' ')[0]}</b><span class="cut">${esc(c[0])}</span>${icon('clock')}</button>`}
    <ul>${list.map(([d, n, t]) => `<li><button class="row" ${act(d ? 'dir' : 'file', n)}>${icon(d ? 'folder' : 'file', d ? 'fd' : '')}<span class="cut">${esc(n)}</span><time>${t}</time></button></li>`).join('')}</ul></div>`;
  },
  commits: p => `<div class="box"><ul>${p.commits.map(c => `<li><button class="row two" ${act('msg', 'Dettaglio del commit ' + c[1])}>${icon('commit')}<span><strong>${esc(c[0])}</strong><small>${c[2]}, ${c[3]} <span class="mono">${c[1]}</span></small></span></button></li>`).join('')}</ul></div>`,
  issues: () => none('issue', 'Nessuna issue aperta', 'Quando qualcuno segnala un problema lo trovi qui.', 'Nuova issue'),
  pulls: p => p.pulls.length ? `<div class="box"><ul>${p.pulls.map(r => `<li><button class="row two" ${act('msg', 'Dettaglio della pull request #' + r[1])}>${icon('pr')}<span><strong>${r[0]}</strong><small>#${r[1]}, ${r[3]} <span class="mono">${r[2]}</span></small></span><em class="chip">Bozza</em></button></li>`).join('')}</ul></div>` : none('pr', 'Nessuna pull request aperta', 'Aprine una da un branch per rivedere le modifiche insieme.', 'Nuova pull request'),
  todo: p => `<form class="add"><input id="new-${p.id}" aria-label="Nuova ToDo" placeholder="Aggiungi una ToDo"><button class="bt pri" aria-label="Aggiungi">${icon('plus')}</button></form><div class="box"><ul>${p.todo.map((t, i) => todoRow(t, i, p.id)).join('')}</ul></div>`,
  actions(p, s) {
    if (s.run) {
      const r = s.run, jobs = r.jobs || [['release', r.state, r.dur]];
      return `<div><h2 class="h">${r.name} #${r.n}</h2><p style="color:var(--ink2);margin-top:4px">${r.by}, ${r.when}</p></div><div class="ctl"><span class="bt ${r.state}">${stateIcon(r.state)}${STATE[r.state][1]}</span><button class="bt pri w" ${act('rerun')}>${icon('play')}Riesegui</button></div><p class="lab">Job <span>${r.dur}</span></p><div class="box"><ul>${jobs.map(j => `<li><button class="row" ${act('msg', 'Log del job ' + j[0])}>${stateIcon(r.state === 'run' ? 'run' : j[1])}<span><strong>${j[0]}</strong></span><time>${r.state === 'run' ? '' : j[2]}</time>${icon('right')}</button></li>`).join('')}</ul></div>`;
    }
    return `<div class="ctl"><button class="bt w" ${act('msg', 'Filtro per workflow')}>Tutti i workflow${icon('down')}</button><button class="bt" ${act('msg', 'Scegli il workflow da avviare')}>${icon('play')}Avvia</button></div><div class="box"><ul>${p.runs.map(runRow).join('')}</ul></div>`;
  },
  releases(p) {
    const [r, ...old] = p.releases;
    if (!r) return none('pkg', 'Nessuna release', 'La prima versione pubblicata comparirà qui.', 'Nuova release');
    return `<div class="box"><div class="rel"><div><span class="chip ok">Ultima</span> <span class="mono">${r[0]}</span></div><h3>${r[1]}</h3><p>${r[4]}, ${r[2]}</p><button class="bt pri" ${act('msg', r[3] + ' file da scaricare')}>${icon('download')}Scarica (${r[3]} file)</button></div></div><p class="lab">Precedenti</p><div class="box"><ul>${old.map(o => `<li><button class="row" ${act('msg', 'Release ' + o[0])}>${icon('tag')}<span class="mono">${o[0]}</span><time>${o[2]}</time></button></li>`).join('')}</ul></div>`;
  },
  feed(p) {
    const r = p.runs[0], rel = p.releases[0], t = p.todo.find(x => !x[2]);
    const day = d => { const [n, m] = d.split(' '); return (m === 'dic' ? 31 : 0) + +n; };
    const ev = (when, mk, ic, title, sub, more = '') => [day(when), `<li class="ev"><span class="mk ${mk}">${icon(ic, mk === 'run' ? 'spin' : '')}</span><div><strong>${esc(title)}</strong><small>${sub}, ${when}</small>${more}</div></li>`];
    const list = p.commits.slice(0, 3).map(c => ev(c[3], '', 'commit', c[0], c[2]));
    if (t) list.push(ev(t[1], 'q', 'todo', t[0], 'ToDo aperta'));
    list.push(ev(r.when, r.state, STATE[r.state][0], `${r.name} #${r.n} ${STATE[r.state][1].toLowerCase()}`, r.by, `<div class="ctl"><button class="bt${r.state === 'err' ? ' pri' : ''}" ${act('rerun', '0')}>Riesegui</button><button class="bt" ${act('run', r.n + '|' + r.name)}>Vedi i job</button></div>`));
    if (rel) list.push(ev(rel[2], 'd', 'pkg', `Pubblicata ${rel[0]}`, `${rel[4]}, ${rel[3]} file`));
    return `<ul style="padding-top:6px">${list.sort((x, y) => y[0] - x[0]).map(x => x[1]).join('')}</ul>`;
  },
  home: () => `<h2 class="h">Da fare</h2><div class="box"><ul>${PROJECTS.flatMap(p => p.todo.map((t, i) => todoRow(t, i, p.id))).slice(0, 4).join('')}</ul></div><p class="lab">Progetti <span>${PROJECTS.length}</span></p>${projectList()}`,
  inbox: () => none('bell', 'Nessuna notifica', 'Run falliti, revisioni e menzioni arrivano qui e sul telefono.'),
  me: () => `<div class="big"><span class="av l" style="--c:#1f6feb">KE</span><span><strong>Kekko</strong><small>Amministratore dell'istanza</small></span></div><div class="box"><ul>${[['bell', 'Notifiche push'], ['eye', 'Tema'], ['lock', 'Sicurezza e sblocco'], ['globe', 'Server collegato'], ['logout', 'Esci']].map(x => `<li><button class="row" ${act('msg', x[1])}>${icon(x[0])}<span>${x[1]}</span>${icon('right')}</button></li>`).join('')}</ul></div>`,
};
function projectList(sel = -1) {
  return `<div class="box"><ul>${PROJECTS.map((p, i) => `<li><button class="row" ${act('proj', i)} ${cur(i === sel)}>${avatar(p)}<span><strong>${p.name}</strong><small>${p.owner}, ${p.last}</small></span>${stateIcon(p.runs[0].state)}</button></li>`).join('')}</ul></div>`;
}

/* ---------- The four shells ---------- */
const tabs = (list, s, p, label) => list.map(k => `<button ${act('sec', k)} ${cur(s.sec === k)} aria-label="${SEC[k][1]}">${label(k, s.sec === k, count(p, k))}</button>`).join('');
const backBtn = `<button class="ib go" ${act('back')} aria-label="Indietro">${icon('back')}</button>`;
const isDeep = s => s.open || s.dir || s.run || s.sec === 'commits';
const isGlobal = s => ['home', 'inbox', 'me'].includes(s.sec);
const GROUPS = [['Codice', ['code', 'commits']], ['Lavoro', ['todo', 'issues', 'pulls']], ['Rilasci', ['actions', 'releases']]];
const SHORT = { code: 'File', pulls: 'Pull' };
const nm = k => SHORT[k] || SEC[k][1];

const SHELL = {
  a(s, p) {
    const g = isGlobal(s);
    const head = g ? `<div class="sw" style="padding-inline-start:6px"><img src="logo.png" alt="" width="36"><span><strong>ErvisioRepo</strong></span></div>`
      : `${isDeep(s) ? backBtn : `<button class="ib" ${act('sec', 'home')} aria-label="Home">${icon('home')}</button>`}<button class="sw" ${act('sheet', 'projects')}>${avatar(p)}<span><strong class="cut">${p.name}</strong><small>${p.owner}</small></span>${icon('down')}</button>`;
    const main = ['code', 'issues', 'pulls', 'actions'], other = ['todo', 'releases', 'commits'].includes(s.sec);
    const lab = (k, on, n) => `<i>${icon(SEC[k][0])}${n ? `<b class="nb">${n}</b>` : ''}</i>${k === 'pulls' ? 'Pull' : SEC[k][1]}`;
    const bar = g ? tabs(['home', 'inbox', 'me'], s, p, lab) : tabs(main, s, p, lab) + `<button ${act('sheet', 'more')} ${cur(other)}><i>${icon('dots')}${openTodo(p) ? `<b class="nb">${openTodo(p)}</b>` : ''}</i>Altro</button>`;
    return [`<header class="hd">${head}<button class="ib" ${act('msg', 'Ricerca')} aria-label="Cerca">${icon('search')}</button></header>`, (!g && other && !isDeep(s) ? `<h2 class="h">${SEC[s.sec][1]}</h2>` : ''), `<nav class="ba" aria-label="Sezioni">${bar}</nav>`];
  },
  b(s, p) {
    const g = isGlobal(s), col = { ok: 'var(--ok)', err: 'var(--err)', off: 'var(--ink3)', run: 'var(--accent)' };
    const head = `<header class="hd">${isDeep(s) ? backBtn : ''}<div class="sw" style="padding-inline-start:4px"><span><strong style="font-size:24px">${SEC[s.sec][1]}</strong></span></div><button class="ib" ${act('msg', 'Ricerca')} aria-label="Cerca">${icon('search')}</button><button class="ib" ${act('sec', 'inbox')} aria-label="Notifiche">${icon('bell')}</button></header>`;
    const pt = `<button class="n" ${act('sec', 'home')} ${cur(g)} aria-label="Home">${icon('home')}</button>` + PROJECTS.map((q, i) => `<button ${act('proj', i)} ${cur(!g && i === s.p)} aria-label="${q.name}, ultimo run ${STATE[q.runs[0].state][1].toLowerCase()}"><u style="--b:${col[q.runs[0].state]}"></u>${avatar(q, 's')}${q.name.replace(/^Ervisio|Engine$/, '')}</button>`).join('') + `<button class="n" ${act('sheet', 'projects')} aria-label="Apri un altro progetto">${icon('plus')}</button>`;
    const sb = g ? tabs(['home', 'inbox', 'me'], s, p, (k, on) => icon(SEC[k][0]) + (on ? SEC[k][1] : '')) : tabs(['code', 'issues', 'pulls', 'todo', 'actions', 'releases'], s.sec === 'commits' ? { ...s, sec: 'code' } : s, p, (k, on) => icon(SEC[k][0]) + (on ? (k === 'pulls' ? 'Pull' : SEC[k][1]) : ''));
    return [head, '', `<div class="bb"><nav class="pt" aria-label="Progetti aperti">${pt}</nav><nav class="sb" aria-label="Sezioni">${sb}</nav></div>`];
  },
  c(s, p) {
    const g = isGlobal(s), grp = GROUPS.find(x => x[1].includes(s.sec));
    const head = `<header class="hd" style="padding-inline-start:4px">${s.open || s.dir || s.run ? backBtn : `<button class="ib go" ${act('sheet', 'drawer')} aria-label="Apri il menu">${icon('menu')}</button>`}<div class="sw"><span><strong class="cut">${g ? SEC[s.sec][1] : p.name}</strong>${g ? '' : `<small>${p.owner}</small>`}</span></div><button class="ib" ${act('msg', 'Ricerca')} aria-label="Cerca">${icon('search')}</button><button class="ib" ${act('sec', 'inbox')} aria-label="Notifiche">${icon('bell')}</button></header>`;
    const seg = grp && !s.open && !s.dir && !s.run ? `<div class="seg">${grp[1].map(k => `<button ${act('sec', k)} aria-pressed="${s.sec === k}">${nm(k)}${count(p, k) ? ` ${count(p, k)}` : ''}</button>`).join('')}</div>` : '';
    const work = openTodo(p) + p.pulls.length;
    return [head, seg, `<nav class="bc" aria-label="Sezioni">${GROUPS.map(x => `<button ${act('sec', x[1][0])} ${cur(x === grp)}>${x[0]}${x[0] === 'Lavoro' && work ? `<small>${work}</small>` : ''}</button>`).join('')}</nav>`];
  },
  d(s, p) {
    const g = isGlobal(s), deep = isDeep(s);
    const head = `<header class="hd" style="height:52px;padding-inline-start:4px">${deep ? backBtn : `<button class="ib" ${act('sec', 'home')} aria-label="Home">${icon('grid')}</button>`}<span style="flex:1"></span><button class="ib" ${act('msg', 'Ricerca')} aria-label="Cerca">${icon('search')}</button><button class="ib" ${act('sec', 'inbox')} aria-label="Notifiche">${icon('bell')}</button></header>`;
    const big = g || deep ? '' : `<button class="big" ${act('sheet', 'projects')}>${avatar(p, 'l')}<span><strong class="cut">${p.name}</strong><small>${p.owner}, ${p.vis.toLowerCase()}</small></span>${icon('down')}</button>`;
    const bar = `<div class="dk">${g || deep ? '' : `<button class="pl" ${act('sheet', 'create')} aria-label="Crea">${icon('plus')}</button>`}<nav aria-label="Sezioni">${tabs(g ? ['home', 'inbox', 'me'] : ['feed', 'code', 'todo', 'actions', 'releases'], s.sec === 'commits' ? { ...s, sec: 'code' } : s, p, (k, on) => icon(SEC[k][0]) + (on ? SEC[k][1] : ''))}</nav></div>`;
    return [head, big, bar];
  },
};

function sheet(v, s, p) {
  if (!s.sheet) return '';
  if (s.sheet === 'drawer') {
    const orgs = [...new Set(PROJECTS.map(q => q.owner))], org = s.org || p.owner;
    return `<div class="dw" ${act('close')}><div class="dr" role="dialog" aria-label="Menu"><div class="ra"><button ${act('sec', 'home')} aria-label="Home"><span class="av" style="--c:#1f6feb">${icon('home')}</span></button>${orgs.map((o, i) => `<button ${act('org', o)} ${cur(o === org)} aria-label="${o}"><span class="av" style="--c:${['#8250df', '#bc4c00'][i]}">${o.slice(0, 2)}</span></button>`).join('')}<button class="ib" ${act('sec', 'me')} aria-label="Profilo">${icon('user')}</button></div><div class="dl"><h3>${org}</h3>${PROJECTS.map((q, i) => q.owner !== org ? '' : `<button class="row" ${act('peek', i)} ${cur(i === s.p)}>${avatar(q)}<span><strong>${q.name}</strong></span>${stateIcon(q.runs[0].state)}</button>${i === s.p ? `<div class="sub">${['code', 'todo', 'issues', 'pulls', 'actions', 'releases'].map(k => `<button class="row" ${act('sec', k)} ${cur(s.sec === k)}>${icon(SEC[k][0])}<span>${SEC[k][1]}</span>${count(q, k) ? `<em>${count(q, k)}</em>` : ''}</button>`).join('')}</div>` : ''}`).join('')}</div></div></div>`;
  }
  const grid = l => `<div class="gr">${l.map(([a, x, ic, t]) => `<button ${act(a, x)}>${icon(ic)}${t}</button>`).join('')}</div>`;
  const body = s.sheet === 'projects' ? `<h3>I tuoi progetti</h3>${projectList(s.p)}`
    : s.sheet === 'more' ? `<h3>${p.name}</h3>${grid([['sec', 'todo', 'todo', `ToDo${openTodo(p) ? ` (${openTodo(p)})` : ''}`], ['sec', 'releases', 'pkg', 'Release'], ['sec', 'commits', 'commit', 'Commit'], ['msg', 'Elenco dei branch', 'branch', 'Branch'], ['msg', 'Elenco dei tag', 'tag', 'Tag'], ['msg', 'Impostazioni del progetto', 'gear', 'Impostazioni']])}`
      : `<h3>Crea in ${p.name}</h3>${grid([['sec', 'todo', 'todo', 'ToDo'], ['msg', 'Nuova issue', 'issue', 'Issue'], ['msg', 'Nuova pull request', 'pr', 'Pull request'], ['msg', 'Scegli il workflow da avviare', 'play', 'Avvia workflow'], ['msg', 'Nuova release', 'pkg', 'Release'], ['msg', 'Carica un file', 'upload', 'Carica file']])}`;
  return `<div class="sc" ${act('close')}><div class="sh" role="dialog" aria-label="Scelta">${body}</div></div>`;
}

const STATUS = '<div class="st" aria-hidden="true"><span>9:30</span><span><svg viewBox="0 0 16 16"><path d="M8 13.5 1 5.2a10.5 10.5 0 0 1 14 0z"/></svg><svg viewBox="0 0 16 16"><path d="M14 2v12H2z"/></svg><svg viewBox="0 0 16 16"><path d="M6 1h4v1.5h1.5v12.5h-7V2.5H6z"/></svg></span></div>';
function render(id, opts = {}) {
  const el = document.getElementById('ph-' + id), s = S[id], p = PROJECTS[s.p];
  const y = opts.keep ? el.querySelector('.scr').scrollTop : 0;
  const [head, lead, bar] = SHELL[id](s, p);
  el.className = 'ph' + (id === 'd' ? ' fl' : '') + (opts.fresh ? ' new' : '');
  el.innerHTML = `${STATUS}${head}<div class="scr">${lead}${VIEW[s.sec](p, s)}</div>${bar}<div class="gst"><i></i></div>${sheet(id, s, p)}${s.msg ? `<div class="msg" role="status">${esc(s.msg)}</div>` : ''}`;
  el.querySelector('.scr').scrollTop = y;
}

const timers = {};
function act_(id, a, x) {
  const s = S[id], p = PROJECTS[s.p], leave = () => { s.sheet = s.dir = s.open = s.run = null; };
  let opts = {};
  if (a === 'sec') { leave(); s.sec = x; s.org = null; }
  else if (a === 'proj') { if (!isGlobal(s)) s.mem[s.p] = s.sec; leave(); s.p = +x; s.sec = s.mem[x] || VARIANTS.find(v => v.id === id).start; }
  else if (a === 'peek') { s.p = +x; }
  else if (a === 'org') { s.org = x; }
  else if (a === 'sheet') { s.sheet = x; opts = { fresh: true, keep: true }; }
  else if (a === 'close') { s.sheet = null; opts.keep = true; }
  else if (a === 'dir') { if (p.id === 'repo') { if (!s.dir) s.dir = x; else return toast(id, 'Il prototipo mostra un livello di cartelle'); } else return toast(id, 'Le cartelle si aprono in ErvisioRepo'); }
  else if (a === 'file') { if (p.id === 'repo' && !s.dir && TREE.text[x]) s.open = x; else return toast(id, 'Qui si aprono Makefile e CLAUDE.md di ErvisioRepo'); }
  else if (a === 'run') { const [n, name] = x.split('|'); s.run = p.runs.find(r => r.n === +n && r.name === name); s.sec = 'actions'; }
  else if (a === 'rerun') { const r = s.run || p.runs[0]; r.state = 'run'; r.dur = 'ora'; toast(id, `${r.name} #${r.n} rimesso in coda`); VARIANTS.forEach(v => v.id !== id && render(v.id, { keep: true })); return; }
  else if (a === 'back') { if (s.open) s.open = null; else if (s.dir) s.dir = null; else if (s.run) s.run = null; else s.sec = 'code'; }
  else if (a === 'tick') { const [k, i] = x.split('|'), t = PROJECTS.find(q => q.id === k).todo[i]; t[2] = !t[2]; VARIANTS.forEach(v => render(v.id, { keep: true })); return; }
  else if (a === 'msg') return toast(id, x);
  render(id, opts);
}
function toast(id, text) {
  S[id].msg = text; S[id].sheet = null; render(id, { keep: true });
  clearTimeout(timers[id]);
  timers[id] = setTimeout(() => { S[id].msg = ''; document.querySelector(`#ph-${id} .msg`)?.remove(); }, 2200);
}

/* ---------- Gallery ---------- */
const reel = document.getElementById('reel'), pick = document.getElementById('pick');
reel.innerHTML = VARIANTS.map(v => `<figure id="v-${v.id}"><figcaption><h2>${v.id.toUpperCase()}. ${v.name}</h2><p>${v.text}</p></figcaption><div class="ph" id="ph-${v.id}"></div><div class="why">${v.why.map(w => `<p><b>${w[0]}:</b> ${w[1]}</p>`).join('')}</div></figure>`).join('');
pick.innerHTML = VARIANTS.map(v => `<button data-v="${v.id}"><b>${v.id.toUpperCase()}</b>${v.name}</button>`).join('') + '<button class="mode" id="mode"></button>';
const modeText = () => { const d = document.documentElement.classList.contains('dark'); document.getElementById('mode').innerHTML = icon('eye') + (d ? 'Vedi in chiaro' : 'Vedi in scuro'); };
modeText();
VARIANTS.forEach(v => render(v.id));

pick.addEventListener('click', e => {
  const b = e.target.closest('button'); if (!b) return;
  if (b.id === 'mode') { const c = document.documentElement.classList; c.toggle('dark'); c.toggle('light'); modeText(); return; }
  document.getElementById('v-' + b.dataset.v).scrollIntoView({ behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'auto' : 'smooth', inline: 'center', block: 'nearest' });
});
const seen = new IntersectionObserver(es => es.forEach(e => {
  const b = pick.querySelector(`[data-v="${e.target.id.slice(2)}"]`);
  if (e.isIntersecting) b.setAttribute('aria-current', 'true'); else b.removeAttribute('aria-current');
}), { root: reel, threshold: .6 });
VARIANTS.forEach(v => seen.observe(document.getElementById('v-' + v.id)));
reel.addEventListener('click', e => {
  const b = e.target.closest('[data-a]'), ph = e.target.closest('.ph'); if (!b || !ph) return;
  if (b.dataset.a === 'close' && e.target !== b) return;
  act_(ph.id.slice(3), b.dataset.a, b.dataset.x);
});
reel.addEventListener('submit', e => {
  e.preventDefault();
  const id = e.target.closest('.ph').id.slice(3), inp = e.target.querySelector('input'), t = inp.value.trim();
  if (!t) return inp.focus();
  PROJECTS[S[id].p].todo.unshift([t, '22 dic']); VARIANTS.forEach(v => render(v.id, { keep: true }));
});
document.addEventListener('keydown', e => { if (e.key === 'Escape') VARIANTS.forEach(v => S[v.id].sheet && act_(v.id, 'close')); });
// Variant C: swipe from the left edge opens the drawer, swipe back closes it.
let sx = null;
const pc = document.getElementById('ph-c');
pc.addEventListener('touchstart', e => { sx = e.touches[0].clientX - pc.getBoundingClientRect().left; }, { passive: true });
pc.addEventListener('touchend', e => {
  if (sx === null) return;
  const dx = e.changedTouches[0].clientX - pc.getBoundingClientRect().left - sx;
  if (!S.c.sheet && sx < 60 && dx > 50) act_('c', 'sheet', 'drawer'); else if (S.c.sheet && dx < -60) act_('c', 'close'); sx = null;
}, { passive: true });
