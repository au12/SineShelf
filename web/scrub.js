// Sound under the hand: plays the stretch around the playhead at whatever speed the wheel turns, both ways.
//
// It uses a script node because an AudioWorklet doesn't exist on a plain http:// home address.
// If a stretch hasn't arrived yet it stays silent; it never plays the wrong spot.
const RATE = 24000, SECS = 10, SIZE = RATE * SECS

export class Tape { // no browser in here, so tests can run it
  constructor() { this.parts = new Map(); this.p = 0; this.want = 0; this.r = 0; this.v = 0; this.env = 0; this.on = false }
  at(p) {
    const i = Math.floor(p); if (i < 0) return 0
    const c = this.parts.get(Math.floor(i / SIZE)); return c ? c[i % SIZE] || 0 : 0
  }
  run(out) {
    // Head for where the hand will be, a little behind it, as heavy tape would.
    this.want += this.v * out.length
    for (let q = 0; q < out.length; q++) {
      let goal = this.on ? this.v + (this.want - this.p) / (RATE * .06) : 0
      if (goal > 30) goal = 30; else if (goal < -30) goal = -30
      this.r += (goal - this.r) * .012
      if (Math.abs(this.want - this.p) > RATE * 1.5) this.p = this.want
      this.p += this.r
      const a = Math.abs(this.r); let v = 0
      if (a > 1.4) { const n = Math.min(8, Math.ceil(a)); for (let j = 0; j < n; j++) v += this.at(this.p + (j - n / 2) * a / n); v = v / n * 1.2 }
      else if (a > .002) { const f = this.p - Math.floor(this.p); v = this.at(this.p) * (1 - f) + this.at(this.p + 1) * f }
      const e = !this.on || a > 4.6 ? 0 : Math.min(1, a * 1.8) // real sound up to about four times speed, silence above
      this.env += (e - this.env) * .004
      out[q] = v * this.env
    }
  }
}

export class Scrub {
  constructor() { this.tape = new Tape(); this.gain = 1; this.ac = null; this.id = null; this.loading = new Map() }
  wake() { // needs a touch or a key first
    if (!this.ac) {
      const AC = window.AudioContext || window.webkitAudioContext; if (!AC) return null
      try { this.ac = new AC({ sampleRate: RATE }) } catch { this.ac = new AC() }
      if (navigator.audioSession) try { navigator.audioSession.type = 'playback' } catch { }
      if (this.ac.sampleRate === RATE) {
        this.node = this.ac.createScriptProcessor(512, 1, 1); this.out = this.ac.createGain()
        this.node.onaudioprocess = e => this.tape.run(e.outputBuffer.getChannelData(0))
        this.node.connect(this.out).connect(this.ac.destination)
      }
    }
    if (this.ac.state !== 'running') this.ac.resume().catch(() => { })
    return this.ac
  }
  load(r) { this.id = r.id; this.dur = r.dur; this.tape.parts.clear(); for (const c of this.loading.values()) c.abort(); this.loading.clear() }
  start(pos) { const t = this.tape; t.p = t.want = pos * RATE; t.r = t.v = 0; t.on = true; if (this.out) this.out.gain.value = this.gain; this.near(pos, 0) }
  follow(pos, v) { const t = this.tape; t.want = pos * RATE; t.v = v; if (Math.abs(v) < 6) this.near(pos, v) }
  stop() { this.tape.on = false }
  near(pos, v) {
    const c = Math.floor(pos / SECS); this.need(c)
    const f = pos / SECS - c; if (f > .55 || v > 1.5) this.need(c + 1); if (f < .45 || v < -.5) this.need(c - 1)
  }
  async need(c) {
    if (c < 0 || c * SECS >= this.dur || this.tape.parts.has(c) || this.loading.has(c) || !this.id || this.loading.size > 3) return
    const stop = new AbortController(), id = this.id; this.loading.set(c, stop)
    try {
      const a = await fetch(`/api/rec/${id}/pcm?c=${c}`, { signal: stop.signal }); if (!a.ok) throw 0
      const s = new Int16Array(await a.arrayBuffer()), f = new Float32Array(s.length); for (let i = 0; i < s.length; i++) f[i] = s[i] / 32768
      if (id !== this.id) return
      const p = this.tape.parts; p.set(c, f); if (p.size > 9) { const far = [...p.keys()].sort((a, b) => Math.abs(b - c) - Math.abs(a - c))[0]; p.delete(far) }
    } catch { await new Promise(r => setTimeout(r, 600)) } finally { if (this.loading.get(c) === stop) this.loading.delete(c) }
  }
}
