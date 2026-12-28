import { $, $$, el } from './util.js'
import * as D from './deck.js'
import { S, go, openRec, logos } from './app.js'

const phone = matchMedia('(max-width:720px)')
let at = -1, stops = []
const sleep = ms => new Promise(r => setTimeout(r, ms))
// Each stop does the thing with your own recordings, then says one line about it.
const all = [
  { say: 'This is the shelf. Drag along it to bend the wave: the wave you see is the tone you hear.', at: '.tree .logo', on: async () => { go(phone.matches ? 'tree' : 'list'); D.setPlay(false); logos.forEach(l => l.pluck(undefined, 3)) } },
  { say: 'The wheel is where you are in the recording. One turn is ten seconds. Turn it to hear the sound go by under your hand, or flick it and let it run.', at: '#wheel', need: () => S.items.length, on: async () => { if (!D.rec) await openRec(S.items[0].id, false); if (phone.matches) go('rec'); const p = D.m.pos; D.seek(Math.min(D.dur() - 1, p + 6)); await sleep(700); D.seek(p) } },
  { say: 'Skim plays the liveliest moments of a recording, a few seconds each. An hour goes by in half a minute.', at: '[data-act=skim]', need: () => S.items.some(x => x.dur > 60), on: async () => { const x = S.items.filter(x => !x.err).sort((a, b) => b.dur - a.dur)[0]; await openRec(x.id, false); if (phone.matches) go('rec'); D.startSkim() } },
  { say: 'Loose files are the pile. Listen, say what it is in one line, and press a folder or its number. The next one is already playing. Nothing is ever deleted, and Undo takes back any step.', at: '#pads', need: () => S.lib.pile, on: async () => { D.setPlay(false); go('sort'); await sleep(500) } },
  { say: 'On air turns every folder into a station that never stops. Come back in ten minutes and it has moved on ten minutes.', at: '#stations', need: () => S.lib.folders.some(f => f.count), on: async () => { go('air') } },
]
const clean = () => $$('.shown').forEach(x => x.classList.remove('shown'))
export function tour() { stops = all.filter(s => !s.need || s.need()); at = -1; D.pref.set('toured', true); $('#offer').replaceChildren(); next() }
function end() { clean(); $('#tour').hidden = true; D.setPlay(false); go(phone.matches ? 'tree' : 'list') }
async function next() {
  clean(); if (++at >= stops.length) return end()
  const s = stops[at], t = $('#tour'); t.hidden = false
  t.replaceChildren(el('p', { role: 'status' }, s.say), el('div', {}, el('small', {}, `${at + 1} of ${stops.length}`), el('button', { class: 'key', onclick: end }, 'Stop'), el('button', { class: 'key dark', onclick: next }, at === stops.length - 1 ? 'Done' : 'Next')))
  await s.on(); await sleep(60); const x = $$(s.at).find(e => e.getClientRects().length); if (x) { x.classList.add('shown'); const r = x.getBoundingClientRect(); t.style.cssText = r.top + r.height / 2 > innerHeight / 2 ? 'bottom:auto;top:max(14px,env(safe-area-inset-top))' : '' }
}
export function offerTour() {
  if (D.pref.get('toured', false) || !S.lib.total) return
  $('#offer').replaceChildren(el('div', { class: 'notice' }, 'New here? See how it works in a minute, with your own recordings.', el('div', {}, el('button', { class: 'key', onclick: tour }, 'Show me'), el('button', { class: 'key dark', onclick: () => { D.pref.set('toured', true); $('#offer').replaceChildren() } }, 'Later'))))
}
