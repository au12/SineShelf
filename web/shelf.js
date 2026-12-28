// The logo: nine letters standing on a shelf that is a sine wave.
// Drag across for pitch, up and down for loudness. The wave you see is the tone you hear.
// It stays silent while a recording plays.
export function sineShelf(el, { size = 19, audio = () => null, quiet = () => false } = {}) {
  const NS = 'http://www.w3.org/2000/svg'
  el.replaceChildren()
  el.style.cssText += `;position:relative;display:inline-block;touch-action:none;cursor:ns-resize;font:690 ${size}px/1 Archivo;font-stretch:125%;letter-spacing:-.01em;padding:${size * .3}px 0 ${size * .62}px;user-select:none;-webkit-user-select:none;white-space:nowrap`
  const letters = [...'SineShelf'].map(c => { const s = document.createElement('span'); s.textContent = c; s.style.display = 'inline-block'; el.append(s); return s })
  const svg = document.createElementNS(NS, 'svg'), line = document.createElementNS(NS, 'path')
  svg.append(line); svg.style.cssText = 'position:absolute;left:0;top:0;width:100%;height:100%;overflow:visible;pointer-events:none'
  line.setAttribute('fill', 'none'); line.setAttribute('stroke', 'currentColor'); line.setAttribute('stroke-width', size * .13); el.append(svg)
  const rest = size * .085, calm = matchMedia('(prefers-reduced-motion:reduce)').matches
  const s = { amp: rest, k: 1, held: false, t0: 0, from: rest, k0: 1, ph: 1, loud: false }
  let osc = null, gain = null, raf = 0
  const draw = () => {
    const w = el.offsetWidth || 1, y0 = size * 1.42, f = x => -s.amp * s.ph * Math.sin(2 * Math.PI * s.k * x / w)
    let d = ''
    for (let i = 0; i <= 72; i++) d += (i ? 'L' : 'M') + (w * i / 72).toFixed(2) + ' ' + (y0 + f(w * i / 72)).toFixed(2)
    line.setAttribute('d', d)
    for (const l of letters) l.style.transform = `translateY(${Math.min(...[.1, .5, .9].map(p => f(l.offsetLeft + l.offsetWidth * p))).toFixed(2)}px)`
  }
  const hush = () => { if (osc) { const a = osc.context; gain.gain.setTargetAtTime(0, a.currentTime, .03); osc.stop(a.currentTime + .2); osc = null } }
  const tone = () => {
    const ac = quiet() ? null : audio()
    if (!ac) return hush()
    if (!osc) { osc = ac.createOscillator(); gain = ac.createGain(); gain.gain.value = 0; osc.connect(gain).connect(ac.destination); osc.start() }
    osc.frequency.setTargetAtTime(220 * s.k, ac.currentTime, .012)
    gain.gain.setTargetAtTime(Math.min(.14, Math.abs(s.amp) / size * .3), ac.currentTime, .012)
  }
  const tick = n => {
    const t = (n - s.t0) / 1e3
    s.k = s.k0; s.amp = s.from * Math.exp(-t / .26); s.ph = calm ? 1 : Math.cos(2 * Math.PI * 6.5 * t)
    if (t > .9) { s.amp = rest * Math.min(1, (t - .9) / .18); s.ph = 1; s.k = 1; draw(); hush(); if (t < 1.08) raf = requestAnimationFrame(tick); return }
    draw(); if (s.loud) tone(); raf = requestAnimationFrame(tick)
  }
  const pluck = (amp = size * .3, k = 1 + Math.floor(Math.random() * 4), loud = true) => { cancelAnimationFrame(raf); s.from = amp; s.k0 = k; s.loud = loud; s.t0 = performance.now(); raf = requestAnimationFrame(tick) }
  const at = e => { const r = el.getBoundingClientRect(); return [Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)), e.clientY] }
  let y = 0, moved = false
  el.addEventListener('pointerdown', e => { el.setPointerCapture(e.pointerId); cancelAnimationFrame(raf); s.held = true; moved = false; s.ph = 1; y = at(e)[1] })
  el.addEventListener('pointermove', e => { if (!s.held) return; const [x, v] = at(e); moved ||= Math.abs(v - y) > 2; s.k = 1 + 3 * x; s.amp = Math.max(-size * .5, Math.min(size * .5, (y - v) * .5)); draw(); tone() })
  const up = e => { if (!s.held) return; s.held = false; const [x] = at(e); pluck(moved ? s.amp : size * .3, moved ? s.k : 1 + 3 * x) }
  el.addEventListener('pointerup', up); el.addEventListener('pointercancel', up)
  el.addEventListener('keydown', e => { if (e.key === 'Enter') { e.stopPropagation(); pluck() } })
  el.tabIndex = 0; el.setAttribute('role', 'button'); el.setAttribute('aria-label', 'SineShelf. Pluck the shelf')
  draw(); document.fonts.ready.then(draw)
  return { nudge: () => pluck(size * .16, 1, false), pluck, draw, state: s, sounding: () => !!osc }
}
