export const $ = s => document.querySelector(s), $$ = s => [...document.querySelectorAll(s)]
export const el = (tag, props = {}, ...kids) => { const e = document.createElement(tag); for (const [k, v] of Object.entries(props)) { if (v == null || v === false) continue; if (k.startsWith('on')) e.addEventListener(k.slice(2), v); else if (k === 'class') e.className = v; else if (k === 'style') e.style.cssText = v; else if (k in e && k !== 'list' && k !== 'role') e[k] = v; else e.setAttribute(k, v) } e.append(...kids.filter(k => k != null && k !== false)); return e }
export const cap = (c, cls = '') => el('i', { class: 'cap ' + cls, style: c ? `--c:${c}` : '' })
export async function api(method, url, body) {
  let r
  try { r = await fetch(url, { method, headers: { 'X-SineShelf': '1', ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined }) } catch { throw Error('SineShelf can\u2019t be reached. Check that the server is running') }
  if (r.status === 401 && !url.includes('/login')) { location.reload(); throw Error('Sign in first') }
  const j = await r.json().catch(() => ({})); if (!r.ok) throw Error(j.error || 'Something went wrong'); return j
}
export const get = u => api('GET', u), post = (u, b = {}) => api('POST', u, b)
export function toast(text, { bad, act, fn, ms = bad ? 7000 : 4200 } = {}) {
  const t = el('div', { class: 'toast' + (bad ? ' bad' : '') }, el('span', {}, text)); if (act) t.append(el('button', { onclick: () => { t.remove(); fn() } }, act))
  const box = bad && $('#sheet').open ? $('#sheet') : $('#toasts'); if (box === $('#sheet')) { box.querySelectorAll('.toast').forEach(x => x.remove()); t.setAttribute('role', 'alert') } else { while (box.children.length > 2) box.firstChild.remove() } box.append(t); setTimeout(() => t.remove(), ms); return t
}
export const oops = e => toast(e.message || String(e), { bad: true })
export const show = f => f ? f.replaceAll('/', ' / ') : 'The pile'
export const wait = (fn, ms) => { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms) } }
const sheet = $('#sheet')
export function open(head, ...kids) {
  head.id = 'sheethead'; sheet.setAttribute('aria-labelledby', 'sheethead')
  sheet.replaceChildren(el('div', { class: 'top' }, head, el('button', { class: 'x', 'aria-label': 'Close', onclick: shut }, '\u00d7')), ...kids); if (!sheet.open) sheet.showModal(); return sheet
}
export const shut = () => sheet.open && sheet.close()
sheet.addEventListener('click', e => { if (e.target === sheet) shut() })
sheet.addEventListener('keydown', e => e.stopPropagation())
