// The deck: what is loaded, where it is, and the window and wheel that show it.
//
// Ordinary playback is a plain <audio> element and nothing else, so a phone keeps playing with its screen off.
// Only while a hand is on the wheel (or a key is winding) does scrub.js take over the sound.
import { Scrub } from './scrub.js'

const $ = s => document.querySelector(s)
export const TURN = 10 // one turn of the wheel is ten seconds. That is the whole law.
const COLS = 25        // columns of waveform a second
const clamp = (x, a, b) => x < a ? a : x > b ? b : x, lerp = (a, b, t) => a + (b - a) * t
export const hms = t => { t = Math.max(0, Math.floor(t)); const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = t % 60; return (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(s).padStart(2, '0') }
export const calm = matchMedia('(prefers-reduced-motion:reduce)').matches
export const pref = { get: (k, d) => { try { return JSON.parse(localStorage.getItem('ss.' + k)) ?? d } catch { return d } }, set: (k, v) => { try { localStorage.setItem('ss.' + k, JSON.stringify(v)) } catch { } } }

export const audio = new Audio()
audio.preload = 'auto'
export const scrub = new Scrub()
export const m = { pos: 0, v: 0, playing: false, rate: 1, grab: false, hand: false, wind: 0, zoom: 0, zoomTo: 0, reveal: 1, waiting: false }
export let rec = null
let cols = null, top = 1, heard = null, marks = [], seekAnim = null, skim = null, reel = null, still = null, gen = 0, wantPos = null
export const on = { end() { }, state() { }, trouble() { } }

export const dur = () => reel ? reel.length * 2 : rec ? rec.dur : 0
export const isSkimming = () => !!skim
export const reelAt = () => reel ? clamp(Math.floor(m.pos / 2), 0, reel.length - 1) : -1

// ---------- loading ----------
export async function load(r, { at = 0, play = false } = {}) {
  const g = ++gen
  stopReel(); audio.pause(); audio.onerror = null; audio.removeAttribute('src'); audio.load()
  rec = r; cols = null; heard = new Uint8Array(Math.ceil(r.dur) + 2); skim = null; seekAnim = null; still = null
  Object.assign(m, { pos: at, v: 0, grab: false, hand: false, wind: 0, zoom: 0, zoomTo: 0, reveal: 0, playing: false, waiting: false })
  setMarks(r.notes); titles()
  source(r, g, at)
  scrub.load(r)
  if (play) setPlay(true); else on.state()
  getPeaks(r, g)
}
export function refresh(r) { // labels changed, the sound didn't
  if (!rec || rec.id !== r.id) return
  const had = rec.ready; Object.assign(rec, r); setMarks(r.notes); titles(); volume()
  if (!had && r.ready) getPeaks(rec, gen)
}
async function getPeaks(r, g) {
  if (!r.ready || r.err) return
  const a = await fetch(`/api/rec/${r.id}/peaks`).catch(() => null)
  if (!a?.ok || g !== gen) return
  const b = new Uint8Array(await a.arrayBuffer())
  if (g !== gen) return
  cols = b; top = 8; for (let i = 0; i < b.length; i += 4) top = Math.max(top, b[i], b[i + 1])
  still = null; m.reveal = calm ? 1 : 0
}
function source(r, g, at) {
  const direct = r.direct && audio.canPlayType(r.direct)
  const use = (url, copy) => {
    wantPos = at; m.waiting = copy; titles()
    if (copy) return fetchCopy(url)
    ready(url, copy)
  }
  const fetchCopy = async url => { // ask until the copy is there; a long one takes a minute or two
    while (g === gen) {
      const a = await fetch(url, { headers: { Range: 'bytes=0-1' } }).catch(() => null)
      if (g !== gen) return
      if (a?.status === 202) continue
      if (a?.ok) return ready(url, true)
      m.waiting = false; setPlay(false); titles('This recording can\u2019t be played'); return on.trouble('This recording can\u2019t be played. The file may be damaged or unfinished.')
    }
  }
  const ready = (url, copy) => {
    audio.src = url
    audio.onerror = () => {
      if (g !== gen) return
      if (!copy) return use(`/api/rec/${r.id}/listen`, true)
      m.waiting = false; setPlay(false); titles('This recording can\u2019t be played'); on.trouble('This recording can\u2019t be played. The file may be damaged or unfinished.')
    }
    if (m.playing) kick()
  }
  if (r.err) { audio.removeAttribute('src'); titles(r.err); return }
  use(direct ? `/api/rec/${r.id}/audio` : `/api/rec/${r.id}/listen`, !direct)
}
audio.addEventListener('loadedmetadata', () => { if (!audio.readyState) return; /* news of a file already swapped for another */ m.waiting = false; titles(); if (wantPos) audio.currentTime = wantPos; wantPos = null; audio.playbackRate = m.rate; volume() })
audio.addEventListener('ended', () => { if (reel || m.hand) return; m.pos = dur(); setPlay(false); on.end() })
audio.addEventListener('pause', () => { if (!m.hand && !reel && m.playing && !audio.ended && !m.kicking) setPlay(false) }) // a headset or the lock screen did it
audio.addEventListener('play', () => { if (!m.playing && !m.hand && !reel) { m.playing = true; look(); on.state() } })
const kick = () => { if (!audio.getAttribute('src')) return; m.kicking = true; audio.play().catch(e => { if (e.name === 'NotAllowedError') setPlay(false) }).finally(() => { m.kicking = false }) }
// Loud recordings are turned down to meet quiet ones. A phone that won't let a page set the volume plays them as they are.
export function volume() { const g = rec && pref.get('match', true) && rec.loud > -90 && rec.loud ? Math.min(1, 10 ** ((-24 - rec.loud) / 20)) : 1; audio.volume = g; scrub.gain = g }

function titles(trouble) {
  if (reel) return
  $('#name').textContent = rec ? rec.name : 'Nothing loaded'
  const f = $('#facts'); f.replaceChildren()
  const put = s => { const x = document.createElement('span'); x.textContent = s; f.append(x) }
  if (!rec) return
  if (trouble) return put(trouble)
  if (m.waiting) return put('Making a copy your browser can play\u2026')
  ;[rec.folder.replaceAll('/', ' / ') || 'The pile', hms(rec.dur), rec.format].filter(Boolean).forEach(put)
}
export const lines = notes => (notes || '').split('\n').map((s, i) => { const x = /^((?:\d+:)?\d{1,3}:\d\d)\s+(.+)/.exec(s); return x && { t: x[1].split(':').reduce((a, b) => a * 60 + +b, 0), s: x[2], i } }).filter(Boolean).sort((a, b) => a.t - b.t)
function setMarks(n) { marks = lines(n).filter(k => !rec || k.t <= rec.dur + 1) }

// ---------- playing ----------
const ICON = { play: '<svg viewBox="0 0 26 26"><path d="M6 2.5v21L24.500 13z"/></svg>', stop: '<svg viewBox="0 0 26 26"><path d="M4.500 3h6v20h-6zM15.500 3h6v20h-6z"/></svg>' }
function look() {
  document.getElementById('app').classList.toggle('playing', m.playing)
  document.querySelectorAll('[data-act=play]').forEach(b => { b.innerHTML = m.playing ? ICON.stop : ICON.play; b.setAttribute('aria-label', m.playing ? 'Stop' : 'Play') })
  if ('mediaSession' in navigator) navigator.mediaSession.playbackState = m.playing ? 'playing' : 'paused'
}
export function setPlay(p) {
  if (!rec && !reel) p = false
  m.playing = p
  if (reel) p ? reelGo(m.pos) : audio.pause()
  else if (!m.hand) {
    if (p) { if (m.pos >= dur() - .05) { m.pos = 0; audio.currentTime = 0 } kick() } else audio.pause()
  }
  if (!p) skim = null
  look(); on.state()
}
export const toggle = () => setPlay(!m.playing)
export function rate() { m.rate = { 1: 1.5, 1.5: 2, 2: .5, .5: 1 }[m.rate]; audio.playbackRate = m.rate; document.querySelectorAll('.rate').forEach(b => b.textContent = m.rate + '\u00d7') }

export function seek(t, keepSkim) { // counter, wheel and playhead all travel
  if (!dur()) return
  if (!keepSkim) skim = null
  t = clamp(t, 0, Math.max(0, dur() - .05))
  if (reel) { m.pos = t; if (m.playing) reelGo(t); return }
  seekAnim = { from: m.pos, to: t, t0: performance.now() }
  audio.currentTime = t; if (wantPos !== null) wantPos = t
  if (!m.playing) scrub.near(t, 0)
}
export const nudge = s => seek((seekAnim ? seekAnim.to : m.pos) + s)

export function startSkim() { // the liveliest moments, in order: an hour in half a minute
  if (skim) { skim = null; on.state(); return }
  if (!rec || reel) return
  let s = rec.spots?.length ? rec.spots : Array.from({ length: Math.min(11, Math.floor(rec.dur / 6)) }, (_, i, a) => (i + .3) * rec.dur / Math.min(11, Math.floor(rec.dur / 6)))
  if (s.length < 2) { seek(0); setPlay(true); return }
  skim = { s, i: 0, t0: performance.now() }
  seek(s[0], true); setPlay(true); skim ||= { s, i: 0, t0: performance.now() }
}

// ---------- the reel: two seconds of everything just filed ----------
export function loadReel(items) { // {id, color, mini, spot, name, direct}
  gen++; audio.pause(); audio.onerror = null; audio.removeAttribute('src'); rec = null; cols = null; still = null; skim = null; marks = []; heard = null
  reel = items; Object.assign(m, { pos: 0, v: 0, hand: false, grab: false, playing: false, reveal: calm ? 1 : 0, zoom: 0, zoomTo: 0, waiting: false })
  $('#name').textContent = 'Nothing left to sort'
  $('#facts').textContent = `${items.length} recording${items.length === 1 ? '' : 's'} filed. Here is a bit of each`
  look()
}
let reelOn = -1, reelT = 0
function reelGo(t) { reelOn = -1; reelT = performance.now() - (t % (reel.length * 2)) * 1000 }
function reelTick(now) {
  if (!m.playing) return
  const t = (now - reelT) / 1000
  if (t >= reel.length * 2) { m.pos = 0; reelOn = -1; setPlay(false); return }
  m.pos = t; m.v = 1
  const i = Math.floor(t / 2)
  if (i !== reelOn) { reelOn = i; const x = reel[i]; audio.src = x.direct && audio.canPlayType(x.direct) ? `/api/rec/${x.id}/audio` : `/api/rec/${x.id}/listen`; wantPos = (x.spot || 0) + t % 2; audio.volume = x.vol; audio.play().catch(() => { }) }
}
function stopReel() { reel = null; reelOn = -1 }
export const inReel = () => !!reel

// ---------- the wheel ----------
const W = $('#wheel'); let rot, disc, last = { a: 0, t: 0 }, releaseAt = 0, movedAt = 0
{
  let s = '<g class="disc"><circle class="side" r="118" cy="3"/><circle class="face" r="118"/><g id="rot">'
  for (let i = 0; i < 50; i++) { const l = i % 5 === 0; s += `<line class="${l ? 'tk' : 'ts'}" y1="-114" y2="${l ? -103 : -108}" transform="rotate(${-i * 7.2})"/>` }
  for (let i = 0; i < 10; i++) s += `<text y="-86" transform="rotate(${-i * 36})">${i}</text>`
  W.innerHTML = s + '<circle class="hole" cy="-62" r="12.5"/></g><circle class="hub" r="42"/></g><path class="pointer" d="M-6.500 -124h13l-6.500 10.500z"/>'
  rot = $('#rot'); disc = $('.disc')
}
const ang = e => { const r = W.getBoundingClientRect(); return Math.atan2(e.clientY - r.top - r.height / 2, e.clientX - r.left - r.width / 2) * 180 / Math.PI }
function takeOver() { if (m.hand || !rec) return; m.hand = true; skim = null; seekAnim = null; audio.pause(); scrub.start(m.pos) }
function handBack() { // the hand is off and the speed has settled
  m.hand = false; scrub.stop()
  if (audio.src) audio.currentTime = m.pos
  if (m.playing) kick(); else m.v = 0
}
W.addEventListener('pointerdown', e => { if (!rec || rec.err) return; W.setPointerCapture(e.pointerId); scrub.wake(); takeOver(); m.grab = true; m.v = 0; last = { a: ang(e), t: e.timeStamp }; m.zoomTo = 1; disc.style.transform = 'translateY(2px)'; e.preventDefault(); W.focus({ preventScroll: true }) })
W.addEventListener('pointermove', e => {
  if (!m.grab) return
  const a = ang(e); let d = a - last.a; if (d > 180) d -= 360; if (d < -180) d += 360
  const dt = Math.max(.004, (e.timeStamp - last.t) / 1e3), s = d / 360 * TURN, was = Math.floor(m.pos)
  m.pos = clamp(m.pos + s, 0, dur()); m.v = lerp(m.v, s / dt, .45); last = { a, t: e.timeStamp }; movedAt = performance.now()
  if (Math.floor(m.pos) !== was && navigator.vibrate) navigator.vibrate(6) // a tick you can feel, once a second of sound
})
const drop = () => { if (!m.grab) return; m.grab = false; disc.style.transform = ''; releaseAt = performance.now() }
W.addEventListener('pointerup', drop); W.addEventListener('pointercancel', drop); W.addEventListener('lostpointercapture', drop)
let notch = 0
W.addEventListener('wheel', e => { e.preventDefault(); if (!rec) return; notch += Math.abs(e.deltaY) >= 100 ? Math.sign(e.deltaY) : e.deltaY / 40; m.zoomTo = 1; releaseAt = performance.now(); if (Math.abs(notch) >= .2) { nudge(notch); notch = 0 } }, { passive: false })
W.addEventListener('keydown', e => { const s = { ArrowRight: 1, ArrowUp: 1, ArrowLeft: -1, ArrowDown: -1, PageUp: 10, PageDown: -10 }[e.key]; if (s) { e.preventDefault(); e.stopPropagation(); nudge(s) } })
$('#wave').addEventListener('pointerdown', e => { if (!dur()) return; const r = $('#wav').getBoundingClientRect(), [a, b] = span(); seek(a + (e.clientX - r.left) / r.width * (b - a)) })

const hold = (el, dir) => {
  let t = 0
  el.addEventListener('pointerdown', e => { el.setPointerCapture(e.pointerId); scrub.wake(); t = setTimeout(() => { t = 0; if (reel || !rec) return; takeOver(); m.wind = dir }, 240) })
  const up = () => { if (t) { clearTimeout(t); nudge(dir * TURN) } t = 0; m.wind = 0 }
  el.addEventListener('pointerup', up); el.addEventListener('pointercancel', () => { clearTimeout(t); t = 0; m.wind = 0 })
  el.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); nudge(dir * TURN) } })
}
hold($('#rew'), -1); hold($('#fwd'), 1)

// ---------- the window: one cell, used for everything lit ----------
const DIG = `.#####. ...##.. .#####. .#####. ##...## ####### .#####. ####### .#####. .#####.
####### ..###.. ####### ####### ##...## ####### ####### ####### ####### #######
##...## .####.. ##...## ##...## ##...## ##..... ##...## .....## ##...## ##...##
##...## ...##.. .....## .....## ##...## ##..... ##..... ....##. ##...## ##...##
##...## ...##.. ....##. ..####. ####### ######. ######. ....##. .#####. #######
##...## ...##.. ...##.. ..####. .###### ####### ####### ...##.. .#####. .######
##...## ...##.. ..##... .....## .....## .....## ##...## ...##.. ##...## .....##
##...## ...##.. .##.... .....## .....## .....## ##...## ..##... ##...## .....##
##...## ...##.. ##..... ##...## .....## ##...## ##...## ..##... ##...## ##...##
####### .###### ####### ####### .....## ####### ####### ..##... ####### #######
.#####. .###### ####### .#####. .....## .#####. .#####. ..##... .#####. .#####.`.split('\n').map(r => r.split(' '))
const tok = {}; export const repaint = () => { for (const k in tok) delete tok[k]; still = null }
const css = n => tok[n] || (tok[n] = getComputedStyle(document.documentElement).getPropertyValue(n).trim())
export function fit(c) {
  const w = c.offsetWidth, h = c.offsetHeight, d = devicePixelRatio || 1
  if (c._w !== w || c._h !== h || c._d !== d) { c._w = w; c._h = h; c._d = d; c.width = Math.round(w * d); c.height = Math.round(h * d) }
  const g = c.getContext('2d'); g.setTransform(d, 0, 0, d, 0, 0); g.clearRect(0, 0, w, h); return [g, w, h, d]
}
let counted = ''
function drawCounter() {
  const c = $('#ctr'), t = Math.max(0, m.pos), H = Math.floor(t / 3600) % 10, M = Math.floor(t / 60) % 60, S = Math.floor(t) % 60, key = `${H}:${M}:${S}:${c.offsetWidth}:${css('--lamp')}:${devicePixelRatio}`
  if (key === counted) return; counted = key
  const [g, , h, d] = fit(c), p = h / 11, cell = Math.max(1, Math.round(p * d * .72)) / d; let x = 0
  const digit = n => { g.fillStyle = css('--lamp'); for (let r = 0; r < 11; r++) for (let k = 0; k < 7; k++) if (DIG[r][n][k] === '#') g.fillRect(x + k * p, r * p, cell, cell); x += 8 * p }
  const unit = s => { g.fillStyle = css('--lamp2'); g.font = `620 expanded ${Math.round(p * 2.9)}px Archivo`; g.fillText(s, x, h - p * .3); x += p * 4.4 }
  digit(H); unit('h'); digit(M / 10 | 0); digit(M % 10); unit('m'); digit(S / 10 | 0); digit(S % 10); unit('s')
}
const mt = { l: 0, r: 0, pl: 0, pr: 0 }
function drawMeters(dt) { // a lookup in the drawn waveform, not a measurement, so it costs nothing and never disturbs the sound
  const c = $('#mtr'); if (!c.offsetWidth) return
  const i = Math.floor(m.pos * COLS) * 4, live = cols && Math.abs(m.v) > .05 && i + 3 < cols.length, db = x => clamp((x * 60 / 255 - 12) / 48, 0, 1)
  for (const [k, x] of [['l', live ? db(cols[i + 2] + 18) : 0], ['r', live ? db(cols[i + 3] + 18) : 0]]) { mt[k] = x > mt[k] ? x : Math.max(x, mt[k] - dt * 1.5); mt['p' + k] = x >= mt['p' + k] ? x : Math.max(x, mt['p' + k] - dt * .28) }
  const [g, w, h] = fit(c), small = w < 200, lx = small ? 0 : 16, n = Math.floor((w - lx + 1) / 4), bh = small ? 9 : 10, gap = small ? 5 : 4
  ;['l', 'r'].forEach((k, j) => {
    const y = j * (bh + gap), v = Math.round(mt[k] * n), pk = Math.round(mt['p' + k] * n)
    for (let q = 0; q < n; q++) { g.fillStyle = q === n - 1 && v >= n ? css('--clip') : q < v || (q === pk - 1 && pk > 1) ? css('--lamp') : css('--lamp3'); g.fillRect(lx + q * 4, y, 3, bh) }
    if (!small) { g.textAlign = 'left'; g.fillStyle = css('--lamp2'); g.font = '640 expanded 9.5px Archivo'; g.fillText(k === 'l' ? 'L' : 'R', 0, y + bh - 1.5) }
  })
  if (!small) { g.fillStyle = css('--lamp2'); g.font = '600 expanded 9px Archivo'; g.textAlign = 'center';[-40, -30, -20, -10, -3].forEach(d => g.fillText(String(-d), lx + (d + 48) / 48 * n * 4 - 1, h - 4)) }
}
function span() { // the whole recording, or one turn around the playhead
  const z = m.zoom, D = Math.max(dur(), .1); if (z <= 0 || D <= TURN) return [0, D]; if (z >= 1) return [m.pos - TURN / 2, m.pos + TURN / 2]
  const w = Math.exp(lerp(Math.log(D), Math.log(TURN), z)), k = lerp(m.pos / D, .5, z); return [m.pos - w * k, m.pos + w * (1 - k)]
}
function drawWave() {
  const D = dur(), [a, b] = span(), flat = m.zoom <= 0 || D <= TURN, [g, w, h] = fit($('#wav')); if (!w) return
  const small = w < 600, topY = small ? 9 : 22, foot = small ? 0 : 20, half = Math.floor((h - topY - foot) / 2 / 4), mid = topY + half * 4, n = Math.floor((w + 1) / 4), per = (b - a) / n
  const L1 = css('--lamp'), L2 = css('--lamp2'), L3 = css('--lamp3')
  if (!D) { g.fillStyle = L3; for (let i = 0; i < n; i++) { g.fillRect(i * 4, mid - 4, 3, 3); g.fillRect(i * 4, mid, 3, 3) } return }
  const peak = i => {
    let j0 = Math.floor((a + i * per) * COLS), j1 = Math.max(j0 + 1, Math.floor((a + (i + 1) * per) * COLS)), l = 0, r = 0, k = 0, l2 = 0, r2 = 0
    const step = Math.max(1, Math.floor((j1 - j0) / 40))
    for (let j = j0; j < j1; j += step) { const x = cols[j * 4] || 0, y = cols[j * 4 + 1] || 0; if (x > l) l = x; if (y > r) r = y; l2 += x; r2 += y; k++ }
    const s = 1 / top; return per > .3 ? [(.6 * l + .4 * l2 / k) * s, (.6 * r + .4 * r2 / k) * s] : [l * s, r * s]
  }
  if (!still || still.n !== n) still = { n, l: null }
  if (flat && !still.l && (cols || reel)) still.l = Array.from({ length: n }, (_, i) => reel ? (() => { const t = (i + .5) * per, x = reel[Math.min(reel.length - 1, Math.floor(t / 2))], k = x.mini[Math.floor(t / 2 % 1 * x.mini.length)] / 255 || .05; return [k, k] })() : peak(i))
  const wave = !cols && !reel, now = performance.now() / 1000
  const lim = m.reveal < 1 ? n * m.reveal : n
  for (let i = 0; i < n; i++) {
    const t = a + (i + .5) * per; if (t < 0 || t > D) continue
    if (wave) { // a moving wave means it is being drawn; lying flat means there is nothing to draw
      const y = rec?.err ? 0 : Math.round(Math.sin(i / n * Math.PI * 4 - now * (calm ? 0 : 3)) * half * .35); g.fillStyle = L2; g.fillRect(i * 4, mid - y * 4 - 2, 3, 3); continue
    }
    if (i > lim) { g.fillStyle = L3; g.fillRect(i * 4, mid - 4, 3, 3); g.fillRect(i * 4, mid, 3, 3); continue }
    const [l, r] = flat ? still.l[i] : peak(i); let was = 0
    if (heard) for (let s = Math.max(0, Math.floor(t - per / 2)); s <= t + per / 2 && !was; s++) was = heard[s]
    g.fillStyle = reel ? reel[Math.min(reel.length - 1, Math.floor(t / 2))].color : was ? L1 : L2
    const up = Math.max(1, Math.round(l * half)), dn = Math.max(1, Math.round(r * half))
    for (let k = 0; k < up; k++) g.fillRect(i * 4, mid - 4 - k * 4, 3, 3); for (let k = 0; k < dn; k++) g.fillRect(i * 4, mid + k * 4, 3, 3)
  }
  g.textAlign = 'left'; let edge = -99
  for (const f of marks) {
    const x = Math.round((f.t - a) / (b - a) * w / 4) * 4; if (x < -140 || x > w + 4) continue; g.fillStyle = L1
    if (small) g.fillRect(x, 0, 3, 5); else { g.fillRect(x, 2, 3, 14); if (x > edge) { g.font = '560 12.5px Archivo'; g.fillText(f.s, x + 8, 13); edge = x + 20 + g.measureText(f.s).width } }
  }
  if (foot && !reel) {
    g.fillStyle = L2; g.font = '600 expanded 10px Archivo'; const y = h - 3
    if (m.zoom < .5) { const st = D > 5400 ? 1200 : D > 1500 ? 600 : D > 400 ? 120 : D > 90 ? 30 : D > 12 ? 5 : 1; for (let t = 0; t < D * .95; t += st) { const x = (t - a) / (b - a) * w; g.textAlign = t ? 'center' : 'left'; g.fillText(t ? st < 60 ? hms(t) : t / 60 + ' min' : '0', x, y) } g.textAlign = 'right'; g.fillText(hms(D), w, y) }
    else { g.textAlign = 'center'; for (let t = Math.ceil(a); t <= b; t++) if (t >= 0 && t <= D) g.fillText(hms(t), (t - a) / (b - a) * w, y) }
  }
  const x = clamp((m.pos - a) / (b - a) * w, 1, w - 2), y0 = small ? 7 : 18, y1 = h - foot + (small ? 0 : 4)
  g.fillStyle = '#000'; g.fillRect(Math.round(x) - 3, y0, 7, y1 - y0); g.fillStyle = '#fff'; g.fillRect(Math.round(x) - 1, y0, 3, y1 - y0)
}

// ---------- one loop ----------
let prev = performance.now(), ramp = 0, lastBar = 0
function frame(now) {
  requestAnimationFrame(frame)
  const dt = Math.min(.05, (now - prev) / 1e3); prev = now
  if (reel) reelTick(now)
  else if (m.grab) { if (now - movedAt > 60) m.v = lerp(m.v, 0, .35) }
  else if (m.hand) {
    ramp = m.wind ? Math.min(2.4, ramp + dt * .9) : 0
    const goal = m.wind ? m.wind * 3 * 4 ** ramp : m.playing ? m.rate : 0
    m.v = goal + (m.v - goal) * Math.exp(-dt / (Math.abs(m.v) > 2.4 && !m.wind ? .36 : .11))
    m.pos = clamp(m.pos + m.v * dt, 0, dur())
    if (!m.wind && Math.abs(m.v - goal) < .06) handBack()
    else if (m.pos <= 0 && m.v < 0 && !m.wind || m.pos >= dur() && m.v > 0) { m.v = 0; if (!m.wind) handBack() }
  } else if (rec) {
    if (seekAnim) { const k = calm ? 1 : clamp((now - seekAnim.t0) / 240, 0, 1); m.pos = lerp(seekAnim.from, seekAnim.to, 1 - (1 - k) ** 3); if (k >= 1) seekAnim = null }
    else if (m.playing && !audio.paused && !audio.seeking && audio.readyState > 2) { // the element reports in steps; glide between them
      const t = audio.currentTime; m.v = m.rate; m.pos += dt * m.rate; if (Math.abs(m.pos - t) > .18) m.pos = t; else m.pos = lerp(m.pos, t, .08); m.pos = clamp(m.pos, 0, dur())
    } else if (!m.playing) m.v = 0
    if (skim && now - skim.t0 > 2600) { skim.t0 = now; if (++skim.i < skim.s.length) seek(skim.s[skim.i], true); else { const s = skim.s[0]; skim = null; setPlay(false); seek(s) } }
  }
  if (m.hand) scrub.follow(m.pos, m.v)
  if (m.zoomTo && !m.grab && !m.wind && releaseAt && now - releaseAt > 650 && Math.abs(m.v) < 2.4) m.zoomTo = 0
  if (m.reveal < 1 && (cols || reel)) m.reveal = Math.min(1, m.reveal + dt / .28)
  if (heard && Math.abs(m.v) <= 2.5 && Math.abs(m.v) > .2) heard[Math.floor(m.pos)] = 1
  const dz = m.zoomTo - m.zoom; m.zoom = calm || Math.abs(dz) < .004 ? m.zoomTo : m.zoom + dz * (1 - Math.exp(-dt / .055))
  if (now - lastBar > 250) {
    lastBar = now; document.querySelectorAll('[data-act=skim]').forEach(b => { b.classList.toggle('on', !!skim); b.setAttribute('aria-pressed', String(!!skim)) })
    W.setAttribute('aria-valuemax', Math.floor(dur())); W.setAttribute('aria-valuenow', Math.floor(m.pos)); W.setAttribute('aria-valuetext', hms(m.pos))
    $('#stripbar').style.width = (dur() ? m.pos / dur() * 100 : 0) + '%'; $('#striptime').textContent = `${hms(m.pos)} of ${hms(dur())}`
    if (m.playing && rec && 'mediaSession' in navigator) try { navigator.mediaSession.setPositionState({ duration: dur(), position: Math.min(m.pos, dur()), playbackRate: m.rate }) } catch { }
  }
  if (!$('.window').offsetHeight) return
  rot.setAttribute('transform', `rotate(${m.pos % TURN / TURN * 360})`)
  drawCounter(); drawMeters(dt); drawWave()
}
look(); document.fonts.ready.then(() => { counted = ''; requestAnimationFrame(frame) })
addEventListener('resize', () => { still = null; counted = '' })
document.addEventListener('visibilitychange', () => { if (!document.hidden && rec && !m.hand && !reel) m.pos = audio.currentTime || m.pos })

if ('mediaSession' in navigator) for (const [k, f] of [['play', () => setPlay(true)], ['pause', () => setPlay(false)], ['seekbackward', () => nudge(-10)], ['seekforward', () => nudge(10)], ['seekto', e => seek(e.seekTime)]]) try { navigator.mediaSession.setActionHandler(k, f) } catch { }
export function announce() { if (rec && 'mediaSession' in navigator && window.MediaMetadata) navigator.mediaSession.metadata = new MediaMetadata({ title: rec.name, artist: rec.whenText || '', album: rec.folder.replaceAll('/', ' / ') || 'The pile', artwork: [{ src: '/icon-512.png', sizes: '512x512', type: 'image/png' }] }) }
