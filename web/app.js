import { $, $$, el, cap, get, post, api, toast, oops, show, wait, open, shut } from './util.js'
import * as D from './deck.js'
import { sineShelf } from './shelf.js'
import { settings } from './settings.js'
import { tour, offerTour } from './tour.js'

const app = $('#app'), phone = matchMedia('(max-width:720px)')
export const S = { view: 'list', folder: '', filter: '', q: '', lib: { folders: [], pads: [] }, items: [], total: 0, queue: [], pads: [], pick: 0, filed: [], stations: [], tuned: null, words: {} }
const color = f => S.lib.folders.find(x => x.path === f.split('/')[0])?.color || '#EEF1F1'
export const m = D.m

// ---------- moving around ----------
export function go(view) {
  if (view === 'rec' && !D.rec) return
  if (view === 'sort' && !S.lib.pile && !S.filed.length) { toast('The pile is empty. Drop recordings in the top folder, or add some here.'); return }
  const was = S.view; S.view = app.dataset.view = view
  document.body.classList.remove('typing')
  if (view === 'sort') startSort(); else if (was === 'sort') $('#zero').hidden = true
  if (view === 'air') startAir(); else S.tuned = null
  if (view === 'settings') settings()
  if (view === 'list' || view === 'tree') list()
  if (view === 'rec') paper()
  $('#pilesay').textContent = view === 'sort' && !phone.matches ? 'Stop sorting' : 'Sort the pile'
  paintTree(); minis()
}
const back = () => go(S.view === 'rec' ? (S.from || 'list') : phone.matches ? 'tree' : 'list')
document.addEventListener('click', e => {
  const b = e.target.closest('[data-go],[data-act],[data-back]'); if (!b) return
  if (b.dataset.back !== undefined) return back()
  if (b.dataset.go) return go(b.dataset.go === 'sort' && S.view === 'sort' ? 'list' : b.dataset.go === 'list' && phone.matches && S.view === 'sort' ? 'tree' : b.dataset.go)
  acts[b.dataset.act]?.()
})
const acts = {
  play: () => { D.scrub.wake(); D.toggle() }, skim: () => D.startSkim(), rate: () => D.rate(),
  prev: () => step(-1), next: () => step(1), mark, undo,
  tag: () => { if (!D.rec) return; if (phone.matches && S.view !== 'rec') { S.from = S.view; go('rec') } $$('.tag.add').find(x => x.offsetParent)?.focus() },
  file: () => { if (S.view === 'sort') fileAt(S.pick); else if (D.rec) pickFolder(f => fileOne(D.rec.id, f)) },
}
function step(d) {
  if (S.view === 'air' && S.stations.length) { const i = S.stations.findIndex(s => s.folder === S.tuned); return tune(S.stations[(i + d + S.stations.length) % S.stations.length].folder) }
  if (S.view === 'sort') return d > 0 ? later() : D.seek(0)
  const i = S.items.findIndex(x => x.id === D.rec?.id), n = S.items[i + d]; if (n) openRec(n.id, true)
}

// ---------- the library ----------
export async function library() {
  S.lib = await get('/api/library'); paintTree()
  $('#tot').textContent = `${S.lib.total.toLocaleString()} recording${S.lib.total === 1 ? '' : 's'}`; $('#hrs').textContent = S.lib.reading ? `reading ${S.lib.reading}\u2026` : S.lib.hours >= 1 ? `${Math.round(S.lib.hours).toLocaleString()} hours` : `${Math.round(S.lib.hours * 60)} minutes`
  $('#pilen').textContent = S.lib.pile
}
function paintTree() {
  const row = (label, n, o) => el('li', {}, el('button', { class: (o.here ? 'here ' : '') + (o.sub ? 'sub' : ''), style: o.depth ? `padding-left:${20 + o.depth * 16}px` : '', onclick: o.go, 'aria-current': o.here ? 'true' : null, 'data-folder': o.folder ?? null }, o.dot, el('span', {}, label), el('span', { class: 'n' }, n ? n.toLocaleString() : '')))
  const at = (f, v = '') => S.view === 'list' && S.folder === f && S.filter === v && !phone.matches
  const pickIt = (f, v = '') => () => { S.folder = f; S.filter = v; S.q = $('#q').value = ''; go('list') }
  const kids = [row('Everything', S.lib.total, { go: pickIt(''), here: at(''), dot: cap('', 'o') })]
  for (const f of S.lib.folders) { const p = f.path.split('/'); kids.push(row(p.at(-1), f.count, { go: pickIt(f.path), here: at(f.path), folder: f.path, depth: p.length - 1, sub: p.length > 1, dot: cap(f.color, p.length > 1 ? 's' : '') })) }
  const more = [['Starred', 'star', S.lib.star], ['Needs a name', 'unnamed', S.lib.unnamed], ['Set aside', 'aside', S.lib.aside]].filter(x => x[2])
  if (more.length) kids.push(el('hr'), ...more.map(([a, v, n]) => row(a, n, { go: pickIt('', v), here: at('', v), dot: cap('', 'o') })))
  kids.push(el('li', {}, el('button', { class: 'sub', style: 'color:var(--ink2)', onclick: () => newFolder(S.view === 'list' ? S.folder : '') }, el('span', {}, '+'), el('span', {}, 'New folder'), '')))
  const t = $('#tree'), y = t.scrollTop; t.replaceChildren(...kids); t.scrollTop = y
}
let listN = 0
async function list(more) {
  const n = ++listN, p = new URLSearchParams({ folder: S.folder, view: S.filter, q: S.q, from: more ? S.items.length : 0 })
  const r = await get('/api/list?' + p).catch(e => (oops(e), null)); if (!r || n !== listN) return
  S.items = more ? S.items.concat(r.items) : r.items; S.total = r.total
  const title = S.filter ? { star: 'Starred', unnamed: 'Needs a name', aside: 'Set aside' }[S.filter] : S.folder ? show(S.folder) : 'Everything'
  $('#where').replaceChildren(title + ' ', el('span', {}, r.total.toLocaleString())); $('#fmenu').hidden = !!S.filter
  paintRows()
}
function paintRows() {
  const box = $('#rows'), y = box.scrollTop
  if (!S.items.length) {
    const none = S.lib.total + S.lib.aside === 0
    box.replaceChildren(el('div', { class: 'empty' }, el('b', {}, S.q ? 'Nothing matches' : none ? 'An empty shelf' : 'Nothing here yet'), S.q ? 'Try fewer words. Search looks at names, folders, people, places, tags and notes.' : none ? (S.lib.scanned ? 'Copy recordings into the folder you gave SineShelf, or drop some on this page. Loose files become the pile, ready to sort.' : 'Reading your folder\u2026') : 'File something here from the pile, or drop recordings on this page.', S.q ? '' : el('br'), S.q ? '' : el('button', { class: 'key', onclick: addFiles }, 'Add recordings')))
    return
  }
  box.replaceChildren(...S.items.map(r => el('button', { class: 'row' + (r.id === D.rec?.id ? ' live' : ''), draggable: true, 'data-id': r.id, onclick: () => openRec(r.id, true), ondragstart: e => { e.dataTransfer.setData('text/x-sineshelf', r.id); e.dataTransfer.effectAllowed = 'move' } },
    el('span', { class: 'nm' }, (r.star ? '\u2605 ' : '') + r.name), el('canvas', { 'aria-hidden': 'true' }), el('span', { class: 'dt' }, short(r.when) || (S.folder !== r.folder ? show(r.folder) : '')), el('span', { class: 'ln' }, r.err ? '\u2013' : r.dur ? D.hms(r.dur) : ''), el('span', { class: 'tg' }, r.tags.join(', ')))))
  if (S.items.length < S.total) box.append(el('button', { class: 'row', onclick: () => list(true) }, el('span', { class: 'nm' }, `Show more of the ${S.total.toLocaleString()}`)))
  box.scrollTop = y; minis()
}
const short = s => (s || '').replace(/^(January|February|March|April|May|June|July|August|September|October|November|December) /, x => x.slice(0, 3) + ' ')
const bytes = s => Uint8Array.from(atob(s || ''), c => c.charCodeAt(0))
function minis() {
  $$('#rows .row').forEach((b, i) => {
    const c = b.querySelector('canvas'), r = S.items[i]; if (!c || !r || !c.offsetParent) return
    const [g, w, h] = D.fit(c), a = r._m ||= bytes(r.mini), n = Math.floor(w / 3); g.fillStyle = getComputedStyle(b).color; g.globalAlpha = b.classList.contains('live') ? 1 : .62
    for (let j = 0; j < n; j++) { const s = Math.max(1, Math.round((a.length ? a[Math.floor(j / n * a.length)] / 255 : 0) * h / 2)); g.fillRect(j * 3, h / 2 - s, 2, s * 2) }
  })
}
const live = () => { $$('#rows .row').forEach(b => { const y = b.dataset.id === D.rec?.id; b.classList.toggle('live', y); y ? b.setAttribute('aria-current', 'true') : b.removeAttribute('aria-current') }); minis(); app.classList.toggle('loaded', !!D.rec); $('#stripname').textContent = D.rec?.name || '' }

export async function openRec(id, play) {
  D.scrub.wake()
  const r = await get('/api/rec/' + id).catch(e => (oops(e), null)); if (!r) return
  if (phone.matches && (S.view === 'list')) { S.from = S.view; S.view = app.dataset.view = 'rec' }
  D.load(r, { play: play && !r.err, at: 0 }); D.announce(); live(); paper(); return r
}
// The waveform is drawn while you look; ask again until it is there.
const again = async () => { if (D.rec && !D.rec.ready) { const r = await get('/api/rec/' + D.rec.id).catch(() => null); if (r && D.rec?.id === r.id) { const typing = document.activeElement?.closest('.paper,.namer'); D.refresh(r); live(); if (!typing) { paper(); if (S.view === 'sort') clue(r) } } } }
setInterval(again, 1200)

// ---------- the labels ----------
async function save(change, id = D.rec?.id) {
  if (!id) return
  try { const { rec } = await api('PATCH', '/api/rec/' + id, change); if (D.rec?.id === id) { D.refresh(rec); D.announce(); paper(); live() } const i = S.items.findIndex(x => x.id === id); if (i >= 0) { S.items[i] = { ...S.items[i], name: rec.name, when: rec.whenText, star: rec.star, tags: rec.tags, folder: rec.folder }; paintRows() } return rec }
  catch (e) { oops(e); paper() }
}
const extra = new Set()
export function paper() {
  const r = D.rec, boxes = [$('#paper'), $('#paper2')]
  $('#recwhere').textContent = r ? show(r.folder) : ''
  for (const box of boxes) {
    if (!box.offsetParent && box.id === 'paper2' && S.view !== 'rec') { box.replaceChildren(); continue }
    if (!r || D.inReel()) { box.replaceChildren(); continue }
    if (box.contains(document.activeElement) && document.activeElement.matches('input,textarea') && box.dataset.id === r.id && document.activeElement.value !== document.activeElement.defaultValue) continue
    box.dataset.id = r.id
    const L = (a, b) => [el('span', { class: 'legend l' }, a), el('div', {}, b)]
    const input = (key, value, hint, label) => el('input', { class: 'in', value, defaultValue: value, placeholder: hint, 'aria-label': label, autocomplete: 'off', onchange: e => save({ [key]: ['who'].includes(key) ? e.target.value.split(',') : e.target.value }), onkeydown: e => { if (e.key === 'Enter') e.target.blur(); if (e.key === 'Escape') { e.target.value = value; e.target.blur() } } })
    const out = [...L('Name', input('title', r.title, r.file, 'Name')),
    ...L('Recorded', input('whenText', r.whenText, r.suggestText ? r.suggestText + '?' : 'summer 1994, about 1987\u2026', 'When it was recorded'))]
    const has = { who: r.who.length, where: r.where, source: r.source, notes: r.notes }
    if (has.who || extra.has('who')) out.push(...L('Who', input('who', r.who.join(', '), 'Names, with commas', 'Who is on it')))
    if (has.where || extra.has('where')) out.push(...L('Where', input('where', r.where, 'The lake house', 'Where')))
    if (has.source || extra.has('source')) out.push(...L('Source', input('source', r.source, 'Cassette, side A', 'What it came from')))
    const add = el('input', { class: 'tag add', placeholder: 'Add a tag', 'aria-label': 'Add a tag', list: 'words', autocomplete: 'off', onfocus: words, onkeydown: e => { if (e.key === 'Enter' && e.target.value.trim()) { const t = e.target.value; e.target.value = ''; addTag(t) } if (e.key === 'Escape') e.target.blur() }, onchange: e => { if (e.target.value.trim() && document.activeElement !== e.target) { const t = e.target.value; e.target.value = ''; addTag(t) } } })
    out.push(...L('Tags', el('div', { class: 'chips' }, ...r.tags.map(t => el('button', { class: 'tag', title: 'Remove', 'aria-label': `Remove the tag ${t}`, onclick: () => save({ tags: r.tags.filter(x => x !== t) }) }, t)), add)))
    const cues = D.lines(r.notes)
    out.push(...L('Marks', el('div', { class: 'cues say' }, ...(cues.length ? cues.map(k => el('button', { onclick: () => D.seek(k.t) }, el('span', {}, D.hms(k.t)), el('span', {}, k.s))) : [el('span', { style: 'color:var(--ink2)' }, 'None yet')]))))
    if (r.was) out.push(...L('Was', el('div', { class: 'say' }, r.was)))
    const only = r.notes.split('\n').every(x => !x.trim() || /^(\d+:)?\d{1,3}:\d\d\s/.test(x)) // nothing but marks
    const lack = [['who', 'Who'], ['where', 'Where'], ['source', 'Source'], ['notes', 'Notes']].filter(([k]) => (!has[k] || k === 'notes' && only) && !extra.has(k))
    out.push(el('div', { class: 'adds' }, ...lack.map(([k, n]) => el('button', { onclick: () => { extra.add(k); paper(); box.querySelector(k === 'notes' ? 'textarea' : `[aria-label="${{ who: 'Who is on it', where: 'Where', source: 'What it came from' }[k]}"]`)?.focus() } }, '+ ' + n)), el('button', { 'aria-pressed': String(r.star), 'aria-label': 'Star', onclick: () => save({ star: !r.star }) }, r.star ? '\u2605 Starred' : '\u2606 Star'), el('button', { onclick: recMenu }, 'More')))
    // Notes that are nothing but marks are already listed above.
    if (has.notes && !only || extra.has('notes')) out.push(el('textarea', { class: 'field', rows: Math.min(8, Math.max(3, r.notes.split('\n').length + 1)), value: r.notes, defaultValue: r.notes, 'aria-label': 'Notes', placeholder: 'Anything worth knowing. A line that starts with a time, like 0:40 dog barks, becomes a mark.', onchange: e => save({ notes: e.target.value }) }))
    const was = box.contains(document.activeElement) ? document.activeElement : null, name = was?.getAttribute('aria-label') || was?.textContent, typed = was?.value, caret = was?.selectionStart
    box.replaceChildren(...out)
    if (was) { const now = [...box.querySelectorAll('input,textarea,button')].find(x => (x.getAttribute('aria-label') || x.textContent) === name); if (now) { if (typed !== undefined && typed !== was.defaultValue) now.value = typed; now.focus({ preventScroll: true }); try { now.setSelectionRange(caret, caret) } catch { } } else box.tabIndex = -1, box.focus({ preventScroll: true }) }
  }
}
const words = async () => { S.words = await get('/api/words').catch(() => ({})); let d = $('#words'); if (!d) { d = el('datalist', { id: 'words' }); document.body.append(d) } d.replaceChildren(...(S.words.tags || []).map(t => el('option', { value: t }))) }
function addTag(t) {
  const r = D.rec, up = r.folder.split('/').find(f => f.toLowerCase() === t.trim().toLowerCase())
  if (up) return toast(`It is already in ${up}, and search looks there too.`)
  save({ tags: [...r.tags, t] }).then(() => $$('.tag.add').find(x => x.offsetParent)?.focus())
}
function mark() {
  const r = D.rec; if (!r || D.inReel()) return
  const t = Math.floor(m.pos), put = s => save({ notes: (r.notes ? r.notes.trimEnd() + '\n' : '') + `${D.hms(t)} ${s}` })
  const i = el('input', { class: 'field', placeholder: 'What happens here?', 'aria-label': 'What happens here', enterKeyHint: 'done' })
  open(el('h3', {}, `A mark at ${D.hms(t)}`), el('form', { onsubmit: e => { e.preventDefault(); shut(); put(i.value.trim() || 'Mark') } }, i, el('div', { class: 'acts' }, el('button', { type: 'submit', class: 'key' }, 'Mark it')))); i.focus()
}
function recMenu() {
  const r = D.rec, line = (t, s, fn) => el('button', { onclick: () => { shut(); fn() } }, el('span', {}, t, s ? el('br') : '', s ? el('small', {}, s) : ''))
  open(el('h3', {}, r.name), el('div', { class: 'pick' },
    line('File it somewhere else', '', () => pickFolder(f => fileOne(r.id, f))),
    line('Save a copy to this device', r.file, () => el('a', { href: `/api/rec/${r.id}/audio?save`, download: r.file }).click()),
    line(r.aside ? 'Put it back' : 'Set aside', r.aside ? 'Returns to the folder it came from' : 'Moves it to the folder _Set aside. Nothing is ever deleted', () => aside(r.id)),
    r.canGoBack ? line('Give back the original', 'Removes everything SineShelf wrote and returns the file exactly as it was, with its first name', () => ask('Give back the original?', 'The labels on this recording will be gone, and this can\u2019t be undone. The sound is the same either way.', 'Give it back', async () => { try { const { rec } = await post(`/api/rec/${r.id}/original`); D.refresh(rec); paper(); live(); list(); toast('The original is back') } catch (e) { oops(e) } })) : '',
    r.sidecar ? el('p', { style: 'padding:10px;color:var(--ink2);margin:0' }, 'This file can\u2019t hold labels itself, so they are in a small text file beside it.') : ''))
}
export function ask(title, text, yes, fn) { open(el('h3', {}, title), el('p', {}, text), el('div', { class: 'acts' }, el('button', { class: 'key dark', onclick: shut }, 'Keep'), el('button', { class: 'key red', onclick: () => { shut(); fn() } }, yes))) }

// ---------- folders ----------
export function pickFolder(done, title = 'File it in') {
  let at = 0, shown = []
  const box = el('div', { class: 'pick', role: 'listbox' }), i = el('input', { class: 'field', placeholder: 'Type a folder, or a new one like Radio / Jingles', 'aria-label': 'Folder', autocomplete: 'off' })
  const paint = () => {
    const q = i.value.trim().toLowerCase().replace(/\s*\/\s*/g, '/'), fs = S.lib.folders.filter(f => q.split(/\s+/).every(w => f.path.toLowerCase().includes(w)))
    shown = fs.map(f => ({ f: f.path, c: f.color })); if (q && !S.lib.folders.some(f => f.path.toLowerCase() === q)) shown.push({ f: i.value.trim().replace(/\s*\/\s*/g, '/'), fresh: true })
    at = Math.min(at, Math.max(0, shown.length - 1))
    box.replaceChildren(...shown.map((x, n) => el('button', { class: n === at ? 'at' : '', onclick: () => { shut(); done(x.f) } }, x.fresh ? el('span', {}, '+') : cap(x.c, x.f.includes('/') ? 's' : ''), el('span', {}, x.fresh ? `New folder: ${show(x.f)}` : show(x.f)))))
    box.children[at]?.scrollIntoView({ block: 'nearest' })
  }
  i.addEventListener('input', () => { at = 0; paint() })
  i.addEventListener('keydown', e => { if (e.key === 'ArrowDown') { at++; paint(); e.preventDefault() } else if (e.key === 'ArrowUp') { at = Math.max(0, at - 1); paint(); e.preventDefault() } else if (e.key === 'Enter' && shown[at]) { e.preventDefault(); shut(); done(shown[at].f) } })
  open(el('h3', {}, title), i, box); paint(); i.focus()
}
function newFolder(inside) {
  const i = el('input', { class: 'field', placeholder: 'Radio', 'aria-label': 'Name of the folder' })
  open(el('h3', {}, inside ? `New folder in ${show(inside)}` : 'New folder'), el('form', { onsubmit: async e => { e.preventDefault(); if (!i.value.trim()) return; try { const r = await post('/api/folders', { do: 'new', path: (inside ? inside + '/' : '') + i.value }); shut(); await library(); if (S.view === 'list') { S.folder = r.path; go('list') } else pads() } catch (x) { oops(x) } } }, i, el('div', { class: 'acts' }, el('button', { class: 'key', type: 'submit' }, 'Make it')))); i.focus()
}
$('#fmenu').onclick = () => {
  const f = S.folder, info = S.lib.folders.find(x => x.path === f), line = (t, s, fn) => el('button', { onclick: () => { shut(); fn() } }, el('span', {}, t, el('br'), el('small', {}, s)))
  const sw = info && !f.includes('/') ? el('div', { class: 'swatches', role: 'group', 'aria-label': 'Color' }, ...['#F88A2F', '#F6D236', '#53BE70', '#459CDF', '#A67AD6', '#E94740', '#4FBEC4', '#EEF1F1'].map((c, i) => el('button', { style: `--c:${c}`, class: c === info.color ? 'on' : '', 'aria-label': ['Orange', 'Yellow', 'Green', 'Blue', 'Violet', 'Red', 'Teal', 'White'][i], onclick: async () => { try { await post('/api/folders', { do: 'color', path: f, color: c }); shut(); await library() } catch (e) { oops(e) } } }))) : ''
  open(el('h3', {}, f ? show(f) : 'Your recordings'), sw, el('div', { class: 'pick' },
    line('Add recordings', f ? 'From this device, into this folder' : 'From this device, onto the pile', addFiles),
    line(f ? 'New folder inside' : 'New folder', 'A real folder on the disk', () => newFolder(f)),
    f ? line('Rename or move', 'Type a new path, like Field / Weather', () => { const i = el('input', { class: 'field', value: show(f), 'aria-label': 'New name' }); open(el('h3', {}, 'Rename or move'), el('form', { onsubmit: async e => { e.preventDefault(); try { const r = await post('/api/folders', { do: 'rename', path: f, to: i.value.replace(/\s*\/\s*/g, '/') }); shut(); S.folder = r.path; await library(); go('list') } catch (x) { oops(x) } } }, i, el('div', { class: 'acts' }, el('button', { class: 'key', type: 'submit' }, 'Rename')))); i.select() }) : '',
    f ? line('Pack it to share', 'A zip with a page that plays everything, with no app needed', () => el('a', { href: '/api/page?folder=' + encodeURIComponent(f), download: '' }).click()) : '',
    f && !info?.count ? line('Remove this folder', 'It is empty', async () => { try { await post('/api/folders', { do: 'delete', path: f }); S.folder = f.split('/').slice(0, -1).join('/'); await library(); go('list') } catch (e) { oops(e) } }) : ''))
}
async function fileOne(id, folder) { try { const { rec, change } = await api('PATCH', '/api/rec/' + id, { folder }); if (D.rec?.id === id) { D.refresh(rec); paper() } if (change) toast(`Filed in ${show(rec.folder)}`, { act: 'Undo', fn: undo }); fresh() } catch (e) { oops(e) } }
async function aside(id) { try { const { rec } = await post(`/api/rec/${id}/aside`); if (D.rec?.id === id) { D.refresh(rec); paper() } toast(rec.aside ? 'Set aside' : 'Put back', { act: 'Undo', fn: undo }); fresh() } catch (e) { oops(e) } }
async function undo() {
  await S.saving
  try { const { change: c } = await post('/api/undo'); toast(`${c.what} was undone`); S.filed = S.filed.filter(x => x.id !== c.id); await library(); if (S.view === 'sort') { await fill(); const i = S.queue.findIndex(x => x.id === c.id); if (i >= 0) S.queue.unshift(...S.queue.splice(i, 1)); $('#zero').hidden = true; $('#bench').hidden = false; $('#quit').textContent = 'Stop sorting'; await deal(false) } else { list(); if (D.rec?.id === c.id) { D.refresh(await get('/api/rec/' + c.id)); paper(); live() } } } catch (e) { oops(e) }
}
const fresh = async () => { await library().catch(() => { }); if (S.view === 'list') list() }

// ---------- sorting the pile ----------
// Wait for what is still being saved, or it would be dealt a second time.
async function fill() { await S.saving; const r = await get('/api/list?view=pile'); S.queue = r.items; S.lib.pile = r.total }
async function startSort() {
  document.activeElement?.blur?.(); $('#quit').textContent = 'Stop sorting'
  S.filed = []; $('#zero').hidden = true; $('#bench').hidden = false
  try { await fill() } catch (e) { return oops(e) }
  S.pads = [...S.lib.pads]; pads()
  if (!S.queue.length) return zero()
  const i = S.queue.findIndex(x => x.id === D.rec?.id); if (i > 0) S.queue.unshift(...S.queue.splice(i, 1))
  deal(true)
}
const padMax = () => phone.matches ? innerHeight <= 760 ? 4 : 6 : innerWidth <= 1180 ? 6 : 9
function pads() {
  if (S.view === 'sort') for (const f of S.lib.pads) if (S.pads.length < 9 && !S.pads.includes(f)) S.pads.push(f)
  S.pads = S.pads.filter(f => S.lib.folders.some(x => x.path === f))
  const count = f => S.lib.folders.find(x => x.path === f)?.count ?? 0
  $('#pads').replaceChildren(...S.pads.slice(0, padMax()).map((f, i) => { const p = f.split('/'), n = p.pop(); return el('button', { class: 'key pad' + (i === S.pick ? ' pick' : ''), 'data-i': i, 'aria-current': i === S.pick ? 'true' : null, onclick: () => fileAt(i) }, el('span', { class: 'up' }, el('span', {}, String(i + 1)), el('b', { class: 'ret' }, 'Enter'), el('b', {}, String(count(f)))), el('span', { class: 'lo' }, cap(color(f)), el('span', {}, p.length ? el('small', {}, p.join(' / ')) : '', n))) }),
    ...(S.pads.length ? [] : [el('button', { class: 'key', style: 'height:64px', onclick: () => newFolder('') }, 'Make your first folder')]))
}
const count = () => { const n = S.lib.pile; if ($('#zero').hidden) $('#sorthead').replaceChildren('The pile, ', el('span', {}, `${n.toLocaleString()} left`)); $('#pilen').textContent = n }
async function deal(play) {
  count(); const x = S.queue[0]; if (!x) return S.lib.pile > 0 ? (await fill(), S.queue.length ? deal(play) : zero()) : zero()
  const r = await get('/api/rec/' + x.id).catch(() => null); if (!r) { S.queue.shift(); return deal(play) }
  if (S.queue[0] !== x || S.view !== 'sort') return
  const n = $('#namer'); n.value = x.draft || r.title; S.guess = null; S.plain = false; if (x.draft) preview()
  D.load(r, { play: play && !r.err, at: r.first || 0 }); D.announce(); live(); paper(); clue(r)
  const near = r.clues.map(c => /, in (.+)\.$/.exec(c.text)?.[1].replaceAll(' / ', '/')).find(f => S.pads.includes(f)); if (near) { let i = S.pads.indexOf(near); if (i >= padMax()) { S.pads.splice(i, 1); i = padMax() - 1; S.pads.splice(i, 0, near) } S.pick = i } S.pick = Math.min(S.pick, Math.max(0, Math.min(S.pads.length, padMax()) - 1)); pads()
}
function clue(r) {
  const p = $('#clue'); if ($('#namer').value.trim() && S.guess) return
  p.replaceChildren(...r.clues.flatMap(c => [c.text, ' ']))
  if (r.err) p.replaceChildren(r.err + '. You can still file it, or set it aside.')
}
const preview = wait(async () => {
  const r = D.rec, line = $('#namer').value.trim(); if (S.view !== 'sort' || !r) return
  if (!line) { S.guess = null; S.plain = false; return clue(r) }
  const g = await get('/api/preview?' + new URLSearchParams({ id: r.id, line, when: r.suggest || '', ...(S.plain ? { plain: 1 } : {}) })).catch(() => null); if (!g || D.rec !== r || $('#namer').value.trim() !== line) return
  S.guess = { line, ...g }; $('#clue').replaceChildren('Will be saved as ', el('b', {}, g.file), g.whenText ? `, recorded ${/^(The|About|Between|Spring|Summer|Fall|Winter)/.test(g.whenText) ? g.whenText[0].toLowerCase() + g.whenText.slice(1) : g.whenText}. ` : '. ', g.found ? el('button', { class: 'chipdate', onclick: () => { S.plain = true; S.guess = null; preview() } }, 'That isn\u2019t a date') : '')
}, 160)
$('#namer').addEventListener('input', preview)
$('#namer').addEventListener('focus', () => { if (phone.matches) document.body.classList.add('typing') })
$('#namer').addEventListener('blur', () => setTimeout(() => document.body.classList.remove('typing'), 120))
$('#namer').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); phone.matches ? e.target.blur() : fileAt(S.pick) } else if (e.key === 'Escape') e.target.blur() })
$('#else').onclick = () => pickFolder(f => fileTo(f))
$('#aside').onclick = () => fileTo(null)
$('#skip').onclick = () => later()
function later() { if (S.queue.length < 2) return toast('This is the last one'); S.queue.push(S.queue.shift()); deal(true) }
const fileAt = i => { const f = i < padMax() ? S.pads[i] : null; if (f) { S.pick = i; fileTo(f, $$('.pad')[i]) } else if (!S.pads.length) newFolder('') }
async function fileTo(folder, key) {
  const r = D.rec, x = S.queue[0]; if (!x || r?.id !== x.id || S.view !== 'sort') return
  const line = $('#namer').value.trim(); let g = S.guess
  if (line && line !== r.title && g?.line !== line) g = await get('/api/preview?' + new URLSearchParams({ id: r.id, line, when: r.suggest || '', ...(S.plain ? { plain: 1 } : {}) })).catch(() => null)
  const change = {}; if (folder !== null) change.folder = folder
  if (line && line !== r.title && g) { change.title = g.title; if (g.when) change.when = g.when } else if (r.suggest) change.when = r.suggest
  const name = change.title || r.name
  S.queue.shift(); S.lib.pile--; S.guess = null
  fly(name, key); clack()
  // The next one is already playing while this one is saved.
  const job = (S.saving = (S.saving || Promise.resolve()).then(async () => {
    try {
      if (folder === null) { if (Object.keys(change).length) await api('PATCH', '/api/rec/' + r.id, change); await post(`/api/rec/${r.id}/aside`) } else {
        const { rec } = await api('PATCH', '/api/rec/' + r.id, change); S.filed.push({ id: r.id, name: rec.name, color: color(rec.folder), mini: bytes(x.mini).length ? bytes(x.mini) : new Uint8Array(20).fill(90), spot: r.spots?.[Math.floor(r.spots.length / 2)] ?? r.first ?? 0, direct: r.direct, vol: r.loud > -90 && r.loud ? Math.min(1, 10 ** ((-24 - r.loud) / 20)) : 1 })
      }
    } catch (e) { S.lib.pile++; x.draft = line; S.queue.push(x); count(); oops(Error(`${name} wasn\u2019t filed. ${e.message}`)) }
  }))
  if (S.queue.length || S.lib.pile > 0) deal(true); else { await job; await library().catch(() => { }); S.queue.length ? deal(true) : zero() }
}
function fly(name, key) {
  logos.forEach(l => l.nudge()); if (!key) return
  const c = key.querySelector('.up b:last-child'); if (c) c.textContent = +c.textContent + 1
  if (D.calm) return
  const to = key.getBoundingClientRect(), from = $('#name').getBoundingClientRect(), s = el('div', { class: 'slip' }, name); document.body.append(s)
  const x = to.left + to.width / 2 - s.offsetWidth / 2, y = to.top + to.height / 2 - 14
  s.animate([{ transform: `translate(${from.left}px,${from.top}px)` }, { transform: `translate(${x}px,${y}px) scale(.82)`, opacity: 1, offset: .86 }, { transform: `translate(${x}px,${y + 8}px) scale(.7)`, opacity: 0 }], { duration: 250, easing: 'cubic-bezier(.45,.05,.3,1)' }).onfinish = () => s.remove()
  setTimeout(() => { const k = $$('.pad')[key.dataset.i]; k?.classList.add('down'); setTimeout(() => k?.classList.remove('down'), 110) }, 205)
}
function clack() { // 70 ms, and only ever in the gap between two recordings
  const ac = D.scrub.ac; if (!ac || ac.state !== 'running' || !D.pref.get('clack', true)) return
  const sr = ac.sampleRate, n = sr * .07 | 0, b = ac.createBuffer(1, n, sr), d = b.getChannelData(0)
  for (let i = 0; i < n; i++) { const t = i / sr; d[i] = ((Math.random() * 2 - 1) * Math.exp(-t * 260) * .5 + Math.sin(6.283 * 170 * t) * Math.exp(-t * 70) * .45 + (t > .022 ? Math.sin(6.283 * 940 * (t - .022)) * Math.exp(-(t - .022) * 210) * .22 : 0)) * .5 }
  const s = ac.createBufferSource(); s.buffer = b; s.connect(ac.destination); s.start()
}
function zero() { // the reward is made of what was just filed
  count(); $('#sorthead').textContent = 'The pile is empty'; $('#bench').hidden = true; const z = $('#zero'); z.hidden = false; $('#quit').textContent = 'Done'
  const f = S.filed
  if (!f.length) { paper(); z.replaceChildren(el('h3', {}, 'Nothing left to sort'), el('p', {}, 'Loose files in the top of your folder land here. Add some, or go and listen.'), el('button', { class: 'key', style: 'padding:0 18px', onclick: addFiles }, 'Add recordings')); return }
  D.loadReel(f); paper(); live(); D.setPlay(true); logos.forEach(l => l.pluck())
  z.replaceChildren(el('h3', {}, 'Nothing left to sort'), el('p', {}, `You filed ${f.length} recording${f.length > 1 ? 's' : ''}. Playing two seconds of each, colored by folder.`), el('ol', { class: 'night' }, ...f.map((x, i) => el('li', {}, el('button', { onclick: () => { D.seek(i * 2 + .02); if (!m.playing) D.setPlay(true) } }, cap(x.color), el('span', {}, x.name))))))
}
setInterval(() => { if (S.view === 'sort' && D.inReel()) { const i = D.reelAt(); $$('.night button').forEach((b, k) => b.classList.toggle('live', k === i && m.playing)) } }, 120)

// ---------- on air ----------
async function startAir() { try { S.stations = await get('/api/onair') } catch (e) { return oops(e) } S.airAt = Date.now(); paintAir(); if (S.stations.length && !S.tuned) tune(S.stations[Math.floor(Math.random() * S.stations.length)].folder) }
async function tune(f) {
  D.scrub.wake(); S.tuned = f
  try { S.stations = await get('/api/onair'); S.airAt = Date.now() } catch (e) { return oops(e) }
  const s = S.stations.find(x => x.folder === f); if (!s || S.tuned !== f) return
  const t0 = Date.now(), r = await get('/api/rec/' + s.now.id).catch(() => null); if (!r || S.tuned !== f || S.view !== 'air') return
  const at = s.at + (Date.now() - t0) / 1000
  if (at >= r.dur - .5) return setTimeout(() => tune(f), 700)
  D.load(r, { at, play: true }); D.announce(); live(); paper(); paintAir(); logos.forEach(l => l.nudge())
}
function paintAir() {
  $('#stations').replaceChildren(...(S.stations.length ? S.stations.map(s => { const at = Math.min(s.now.dur, s.at + (Date.now() - S.airAt) / 1000); return el('button', { class: 'key dark station' + (s.folder === S.tuned ? ' on' : ''), 'aria-pressed': String(s.folder === S.tuned), onclick: () => tune(s.folder) }, el('span', {}, cap(s.color), el('b', {}, s.folder), el('small', {}, s.hours >= 1 ? Math.round(s.hours) + ' h' : Math.ceil(s.hours * 60) + ' min')), el('small', {}, s.now.name), el('i', { style: `--p:${(at / s.now.dur * 100).toFixed(1)}%` })) }) : [el('div', { class: 'empty' }, el('b', {}, 'No stations yet'), 'File a few recordings into folders and each folder starts broadcasting.')]))
}
setInterval(async () => { if (S.view !== 'air' || document.hidden) return; if (S.stations.some(s => s.at + (Date.now() - S.airAt) / 1000 > s.now.dur)) { try { S.stations = await get('/api/onair'); S.airAt = Date.now() } catch { } } paintAir() }, 5000)
D.on.end = () => { if (S.view === 'air' && S.tuned) tune(S.tuned) }
D.on.state = () => { }
D.on.trouble = t => toast(t, { bad: true })

// ---------- bringing recordings in ----------
export function addFiles() { const i = el('input', { type: 'file', multiple: true, accept: 'audio/*,video/mp4,video/3gpp,.wav,.w64,.aif,.aiff,.flac,.mp3,.m4a,.caf,.ogg,.opus,.amr,.wma,.3gp,.dss,.qta' }); i.onchange = () => send([...i.files]); i.click() }
async function send(files) {
  if (!files.length) return; const folder = S.view === 'list' ? S.folder : ''; let n = 0, no = 0
  const t = toast('', { ms: 1e8 }), say = t.firstChild
  for (const [i, f] of files.entries()) {
    await new Promise(done => {
      const x = new XMLHttpRequest(), d = new FormData(); d.append('file', f, f.name); x.open('POST', '/api/upload?' + new URLSearchParams({ folder, modified: f.lastModified })); x.setRequestHeader('X-SineShelf', '1')
      const pc = p => say.textContent = `Adding ${files.length > 1 ? `${i + 1} of ${files.length}` : f.name}${p ? `, ${p}%` : ''}`; pc()
      x.upload.onprogress = e => pc(Math.round(e.loaded / e.total * 100)); x.onload = () => { let j = {}; try { j = JSON.parse(x.response) } catch { } if (x.status === 200) { n += j.saved; no += j.refused?.length || 0 } else { no++; oops(Error(j.error || 'It didn\u2019t arrive')) } done() }; x.onerror = () => { no++; done() }; x.send(d)
    })
  }
  t.remove(); toast(`${n} recording${n === 1 ? '' : 's'} added${folder ? ' to ' + show(folder) : ' to the pile'}${no ? `. ${no} ${no > 1 ? 'were' : 'was'} left out` : ''}`, { act: !folder && n && S.view !== 'sort' ? 'Sort' : '', fn: () => go('sort') })
  await library(); S.view === 'sort' ? startSort() : list()
}
addEventListener('dragover', e => { e.preventDefault(); $$('.over').forEach(x => x.classList.remove('over')); e.target.closest?.('[data-folder]')?.classList.add('over') })
addEventListener('drop', e => { e.preventDefault(); $$('.over').forEach(x => x.classList.remove('over')); const id = e.dataTransfer.getData('text/x-sineshelf'), f = e.target.closest?.('[data-folder]')?.dataset.folder; if (id) { if (f) fileOne(id, f) } else send([...e.dataTransfer.files]) })

// ---------- keys ----------
const digit = { t: 0, key: '' }
addEventListener('pointerdown', () => D.scrub.wake(), { capture: true })
addEventListener('keydown', e => {
  if ($('#sheet').open || app.hidden) return
  const k = e.key.toLowerCase(), typing = e.target.matches?.('input,textarea,select'), press = q => { const b = $(q); b?.classList.add('down'); setTimeout(() => b?.classList.remove('down'), 110) }
  if ((e.ctrlKey || e.metaKey) && k === 'z' && !(typing && e.target.value)) { e.preventDefault(); return undo() }
  if (e.ctrlKey || e.metaKey || e.altKey || typing) return
  const sorting = S.view === 'sort' && !$('#bench').hidden
  if (e.code === 'Space') { if (e.target.closest?.('button') && !e.target.closest('.row,.pad,.deck,.stations')) return; e.preventDefault(); if (!e.repeat) { D.scrub.wake(); press('#go'); D.toggle() } return }
  if (k === 'arrowright' || k === 'arrowleft') { e.preventDefault(); return D.nudge((k === 'arrowright' ? 1 : -1) * (e.shiftKey ? 1 : 5)) }
  if (sorting) { // here letters are the label. Only digits, arrows and Enter are keys.
    // A digit files a moment later. If more follows, it was the start of a label, like 1987.
    if (/^[0-9]$/.test(e.key) && !digit.t) { e.preventDefault(); const i = +e.key - 1; if (e.key === '0' || i >= Math.min(padMax(), S.pads.length)) { $('#namer').value += e.key; $('#namer').focus(); return preview() } S.pick = i; pads(); digit.key = e.key; digit.t = setTimeout(() => { digit.t = 0; fileAt(i) }, 420); return }
    if (digit.t) { clearTimeout(digit.t); digit.t = 0; if (k === 'enter') { e.preventDefault(); return fileAt(S.pick) } if (e.key.length === 1) { e.preventDefault(); $('#namer').value = digit.key + e.key; $('#namer').focus(); preview() } return }
    if (k === 'arrowdown') { e.preventDefault(); return later() }
    if (k === 'enter' && !e.target.closest?.('button')) { e.preventDefault(); return fileAt(S.pick) }
    if (k === 'tab' && !e.target.closest?.('button')) { e.preventDefault(); return $('#namer').focus() }
    if (e.key.length === 1) { $('#namer').focus() } return
  }
  if (k === 'arrowdown' || k === 'arrowup') { if (S.view === 'list' || S.view === 'air') { e.preventDefault(); step(k === 'arrowdown' ? 1 : -1) } return }
  const act = { m: 'mark', t: 'tag', f: 'file', z: 'undo', k: 'skim' }[k]
  if (act) { e.preventDefault(); $$(`[data-act=${act}]`).forEach(b => { b.classList.add('down'); setTimeout(() => b.classList.remove('down'), 110) }); acts[act]() }
  else if (k === '/') { e.preventDefault(); if (S.view !== 'list') go('list'); $('#q').focus() } else if (k === 'escape') back()
})
$('#q').addEventListener('input', wait(() => { S.q = $('#q').value; list() }, 160))
$('#q').addEventListener('keydown', e => { if (e.key === 'Escape') { e.target.value = S.q = ''; e.target.blur(); list() } })
$('#recwhere').onclick = () => { }

// ---------- the logo ----------
export let logos = []
const shelve = () => { logos = $$('.logo').map(e => e._s ||= sineShelf(e, { size: +e.dataset.size || (phone.matches ? 26 : 19), audio: () => D.scrub.wake(), quiet: () => m.playing })) }

// ---------- opening up ----------
export function paint() { const r = document.documentElement, p = D.pref.get('paint', ''); p ? r.dataset.paint = p : delete r.dataset.paint; const l = D.pref.get('lamp', ''); l ? r.dataset.lamp = l : delete r.dataset.lamp; D.repaint(); minis() }
matchMedia('(prefers-color-scheme:light)').addEventListener('change', () => setTimeout(paint, 30))
phone.addEventListener('change', () => { if (!phone.matches && ['tree', 'rec'].includes(S.view)) go('list'); minis(); paper() })
addEventListener('resize', wait(() => { minis(); if (S.view === 'sort') { S.pick = Math.min(S.pick, padMax() - 1); pads() } }, 120))

function door(st) {
  const d = $('#door'); d.hidden = false; const logo = el('b', { class: 'logo' }), bad = el('p', { class: 'bad', role: 'alert' })
  const pw = el('input', { class: 'field', type: 'password', id: 'password', placeholder: st.new ? 'Choose a password' : 'Password', 'aria-label': 'Password', autocomplete: st.new ? 'new-password' : 'current-password' })
  const code = el('input', { class: 'field', id: 'code', inputMode: 'numeric', autocomplete: 'one-time-code', maxLength: 7, placeholder: 'Code from your phone', 'aria-label': 'Code from your authenticator app', hidden: true })
  const run = async (u, b) => { try { bad.textContent = ''; const a = await post(u, b); if (a.code) { code.hidden = false; code.focus(); return } location.reload() } catch (e) { bad.textContent = e.message; (code.hidden ? pw : code).select() } }
  d.replaceChildren(el('div', {}, logo, el('p', {}, st.new ? 'Pluck the shelf. Then choose who gets in: these are recordings of people, so a password is a good idea.' : 'Pluck the shelf while you think of it.'),
    el('form', { onsubmit: e => { e.preventDefault(); run(st.new ? '/api/setup' : '/api/login', { password: pw.value, code: code.value }) } }, pw, code, bad, el('button', { class: 'key', type: 'submit' }, st.new ? 'Set the password' : 'Come in')),
    st.new ? el('button', { class: 'plainb', style: 'margin-top:14px', onclick: () => run('/api/setup', { open: true }) }, 'No password. It stays on my home network') : ''))
  let ac; sineShelf(logo, { size: Math.min(58, innerWidth / 7), audio: () => { ac ||= new (window.AudioContext || window.webkitAudioContext)(); ac.resume(); return ac } }).pluck(18, 2, false)
}
async function begin() {
  paint(); const st = await get('/api/state').catch(e => { oops(e); setTimeout(begin, 3000); throw e }); S.state = st
  if (st.new || !st.in) return door(st)
  app.hidden = false; S.view = app.dataset.view = phone.matches ? 'tree' : 'list'
  await library(); await list(); shelve(); await document.fonts.ready; shelve(); logos.forEach(l => l.draw()); logos[0]?.nudge()
  const ev = new EventSource('/api/events'), change = wait(async () => { if (S.view === 'sort') { await library().catch(() => { }); const have = new Set(S.queue.map(x => x.id)); const r = await get('/api/list?view=pile').catch(() => null); if (r && !S.saving) for (const x of r.items) if (!have.has(x.id)) S.queue.push(x); count(); return } fresh() }, 500); ev.onmessage = change
  post('/api/scan').catch(() => { }); document.addEventListener('visibilitychange', () => { if (!document.hidden) post('/api/scan').catch(() => { }) })
  if (S.lib.pile && !phone.matches) { const r = await get('/api/list?view=pile'); if (r.items[0] && !D.rec) { const x = await get('/api/rec/' + r.items[0].id); if (!D.rec) { D.load(x, { at: x.first || 0 }); live(); paper() } } } // a mystery is always loaded
  offerTour(); document.body.dataset.ready = 1
}
Object.assign(window, { SS: { S, D, go, logos: () => logos, tour } })
begin()
