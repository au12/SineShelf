import { $, el, get, post, toast, oops, show } from './util.js'
import * as D from './deck.js'
import { S, paint, library } from './app.js'
import { tour } from './tour.js'

const I = { sun: 'M12 4V2M12 22v-2M4 12H2M22 12h-2M6 6 4.500 4.500M19.500 19.500 18 18M18 6l1.500-1.500M4.500 19.500 6 18M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8', bulb: 'M9 18h6M10 21h4M12 3a6 6 0 0 0-4 10.500c.8.8 1 1.500 1 2.500h6c0-1 .2-1.700 1-2.500A6 6 0 0 0 12 3', level: 'M4 14v-4M8 18V6M12 15V9M16 20V4M20 14v-4', key: 'M4 8h16v9H4zM4 17l1 2h14l1-2', tag: 'M3 12V4h8l10 10-8 8zM7.500 8.500h.01', copy: 'M4 7h16M4 12h16M4 17h10', wave: 'M2 12c2.500-8 5-8 7.500 0s5 8 7.500 0 3-6 5-6', lock: 'M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 7 0v3', help: 'M9 9a3 3 0 1 1 4 2.800c-.7.3-1 .8-1 1.700M12 17h.01M12 2.500a9.500 9.500 0 1 0 0 19 9.500 9.500 0 0 0 0-19', list: 'M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01', tour: 'M5 21V4h12l-2 4 2 4H5', info: 'M12 11v6M12 7.500h.01M12 2.500a9.500 9.500 0 1 0 0 19 9.500 9.500 0 0 0 0-19' }
const icon = k => { const s = el('span', { class: 'ic', 'aria-hidden': 'true' }); s.innerHTML = `<svg viewBox="0 0 24 24"><path d="${I[k]}"/></svg>`; return s }
const dot = c => el('i', { class: 'dot', style: `--d:${{ ok: '#53BE70', do: '#F0A92E', bad: '#E94740', off: '#8D9AA1' }[c]}` })
const group = (name, ...rows) => el('section', { class: 'sg' }, el('h4', {}, name), el('div', { class: 'card' }, ...rows))
const row = (ic, b, s, end, go) => el('button', { class: 'set', onclick: go }, icon(ic), el('span', {}, el('b', {}, b), el('small', {}, s)), el('span', { class: 'end' }, end || '', '\u203A'))
const sw = (ic, b, s, on, set) => el('label', { class: ic ? 'set' : 'set plain' }, ic ? icon(ic) : '', el('span', {}, el('b', {}, b), el('small', {}, s)), el('input', { type: 'checkbox', class: 'sw', checked: on, onchange: e => set(e.target.checked) }))
const choice = (ic, b, s, opts, val, set) => el('label', { class: 'set' }, icon(ic), el('span', {}, el('b', {}, b), el('small', {}, s)), el('span', { class: 'end' }, el('select', { 'aria-label': b, onchange: e => set(e.target.value) }, ...opts.map(([v, t]) => el('option', { value: v, selected: v === val }, t))), '\u2195'))
const local = (k, v) => { D.pref.set(k, v); paint(); D.volume(); toast('Saved') }
const saveP = async (b, say = 'Saved') => { try { await post('/api/settings', b); toast(say); return true } catch (e) { oops(e); settings() } }

export async function settings() {
  const box = $('#settings'); let st
  try { st = await get('/api/settings') } catch (e) { return oops(e) }
  const page = (title, text, ...kids) => { box.replaceChildren(el('button', { class: 'up', onclick: settings }, '\u2039 Settings'), el('h3', {}, title), el('p', {}, text), ...kids); box.scrollTop = 0 }
  const state = (c, b, s) => el('div', { class: 'state' }, dot(c), el('b', {}, b), el('small', {}, s))
  const info = (...t) => el('details', { class: 'info' }, el('summary', {}, 'How it works'), ...t.map(x => el('p', {}, x)))
  const p = st.prefs

  const labels = () => page('Names and labels', 'What you write about a recording is saved inside the file itself, so it goes wherever the file goes.',
    p.neverTouch ? state('off', 'Files are never changed', 'Labels go into a small text file beside each recording.') : state('ok', 'Labels live inside the files', 'The sound is checked before and after every save. If it would change, nothing is saved.'),
    el('div', { class: 'card' }, sw('', 'Name the file too', 'The first time you name a recording, its file gets that name and date. The old name is kept inside.', p.tidyNames, v => saveP({ tidyNames: v })), sw('', 'Never change my files', 'Labels go beside the recordings instead. Filing still moves them.', p.neverTouch, async v => { p.neverTouch = v; await saveP({ neverTouch: v }); labels() })),
    info('WAV and AIFF: labels are added behind the sound as ID3 and INFO chunks. No byte of sound is moved, and a recorder\u2019s own bext, iXML and cue chunks stay as they are.', 'MP3, FLAC, M4A, Ogg and Opus: a copy is labeled, the stored sound is compared by SHA-256, and the copy takes the file\u2019s place.', 'The file\u2019s date moves on by two seconds with each save. It still looks right to you, and a backup notices the change.', 'The first name and date are kept in the file. \u201cGive back the original\u201d rebuilds the first file, byte for byte.'))
  const space = () => page('Waveforms and copies', 'SineShelf draws a waveform for every recording, and makes a copy to listen to when your browser can\u2019t play a format. Your recordings are never converted.',
    S.lib.reading ? state('do', `Reading ${S.lib.reading} recordings`, 'This runs by itself, one at a time, and lets playback go first.') : state('ok', 'Up to date', 'New recordings are read as they arrive.'),
    el('div', { class: 'card' }, sw('', 'Draw waveforms ahead of time', 'Off, a waveform is drawn the first time you open a recording. That lets sleeping disks sleep.', p.analyze, v => saveP({ analyze: v })),
      el('label', { class: 'set plain' }, el('span', {}, el('b', {}, 'Room for listening copies'), el('small', {}, 'The oldest go first when it is full')), el('span', { class: 'end' }, el('select', { onchange: e => saveP({ listenGB: +e.target.value }) }, ...[1, 5, 10, 25, 50, 100].map(n => el('option', { value: n, selected: n === p.listenGB }, n + ' GB'))), '\u2195'))),
    el('button', { class: 'key', style: 'margin:16px 0;padding:0 18px', onclick: async () => { try { await post('/api/scan'); await library(); toast('The folder has been read again') } catch (e) { oops(e) } } }, 'Read the folder again'))
  const access = () => {
    const cur = el('input', { class: 'field', type: 'password', id: 'current', autocomplete: 'current-password' }), nw = el('input', { class: 'field', type: 'password', id: 'new', autocomplete: 'new-password' })
    const code = el('input', { class: 'field', id: 'code', inputMode: 'numeric', autocomplete: 'one-time-code', maxLength: 7 }), two = el('div', { class: 'form' })
    const step = async (b, say) => { try { await post('/api/twostep', b); toast(say); await settings() } catch (e) { oops(e) } }
    const start = async () => {
      try {
        const k = await post('/api/twostep'), c = el('input', { class: 'field', id: 'newcode', inputMode: 'numeric', autocomplete: 'one-time-code', maxLength: 7 })
        two.replaceChildren(el('p', {}, 'Scan this with your authenticator app, then type the code it shows. On the phone itself, press ', el('a', { href: k.link }, 'add it here'), '.'), el('img', { src: k.qr, alt: 'QR code for your authenticator app', style: 'width:200px;height:200px;image-rendering:pixelated;border-radius:4px;background:#fff' }), el('p', { style: 'overflow-wrap:anywhere;user-select:all' }, k.key), el('label', {}, 'Code', c), el('button', { class: 'key', onclick: () => step({ key: k.key, code: c.value }, 'Two-step sign-in is on') }, 'Turn it on')); c.focus()
      } catch (e) { oops(e) }
    }
    page('Access', 'One password for the whole shelf. Everyone who has it can listen, label and file.',
      st.open ? state('do', 'No password', 'Anyone on your home network can open SineShelf. Visitors from outside are turned away until there is one.') : state('ok', 'A password is set', 'Each device stays signed in for six months.'),
      el('form', { class: 'form', onsubmit: async e => { e.preventDefault(); if (await saveP({ password: nw.value, current: cur.value, code: code.value }, 'The password is set. Other devices have to sign in again')) { settings() } } }, st.open ? '' : el('label', {}, 'Current password', cur), st.twoStep ? el('label', {}, 'Code from your phone', code) : '', el('label', {}, 'New password, at least 8 characters', nw), el('button', { class: 'key', type: 'submit' }, st.open ? 'Set the password' : 'Change the password')),
      st.open ? '' : el('div', { style: 'display:flex;gap:10px;flex-wrap:wrap' }, el('button', { class: 'key dark', style: 'padding:0 18px', onclick: async () => { await post('/api/logout'); location.reload() } }, 'Sign out here'), el('button', { class: 'key', style: 'padding:0 18px', onclick: async () => { if (await saveP({ open: true, current: cur.value, code: code.value }, 'The password is gone')) settings() } }, 'Remove the password')),
      st.open ? '' : el('h4', { style: 'margin:22px 0 6px' }, 'Two-step sign-in'), st.open ? '' : el('p', { class: 'p' }, st.twoStep ? 'On. Signing in also takes a code from your authenticator app. To turn it off, fill in the current password and a code above.' : 'Off. Turn it on if SineShelf can be reached from outside your home: signing in then also takes a code from an authenticator app.'), two)
    if (!st.open) two.append(st.twoStep ? el('button', { class: 'key', onclick: () => step({ current: cur.value, code: code.value }, 'Two-step sign-in is off') }, 'Turn it off') : el('button', { class: 'key', onclick: start }, 'Set it up'))
  }
  const help = () => {
    const out = el('div', { class: 'card' })
    page('Help and support', 'If something is off, start with the check. It walks the same steps the app does.',
      el('button', { class: 'key', style: 'padding:0 18px;margin-bottom:14px', onclick: async e => { e.target.disabled = true; out.replaceChildren(el('div', { class: 'set plain' }, 'Checking\u2026')); try { out.replaceChildren(...(await get('/api/check')).map(c => el('div', { class: 'set plain' }, el('span', {}, el('b', {}, c.name), el('small', {}, c.say)), dot(c.ok ? 'ok' : 'bad')))) } catch (x) { oops(x) } e.target.disabled = false } }, 'Check everything'), out,
      el('h4', { style: 'margin:22px 0 6px' }, 'Report'), el('p', { class: 'p' }, 'One file to send along when you ask for help. Names of recordings and folders, labels, addresses and passwords are left out.'),
      el('div', { style: 'display:flex;gap:10px;flex-wrap:wrap;margin-bottom:16px' }, el('a', { class: 'key', href: '/api/report', download: '', style: 'padding:0 18px;text-decoration:none' }, 'Make a report'), el('button', { class: 'key dark', style: 'padding:0 18px', onclick: () => post('/api/mark').then(() => toast('Marked')).catch(oops) }, 'Mark this moment')),
      el('div', { class: 'card' }, sw('', 'Debug mode', 'Records in detail what the app does. Switches itself off after a week.', st.debug, v => saveP({ debug: v }))))
  }
  const activity = async () => {
    const h = await get('/api/history').catch(e => (oops(e), [])), line = c => [c.old && c.new && c.old.title !== c.new.title ? `Named ${c.new.title || 'nothing'}` : '', c.from !== c.to && c.from ? `${c.from} \u2192 ${c.to}` : c.to].filter(Boolean).join('. ')
    page('Activity', 'Everything SineShelf did to your files, newest first.', el('ul', { class: 'card hist' }, ...(h.length ? h.map(c => el('li', { class: c.undone ? 'undone' : '' }, el('span', {}, el('b', {}, c.what), ' ', el('small', {}, new Date(c.time).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' }))), c.undone ? el('small', {}, 'undone') : c.id ? el('button', { onclick: async () => { try { await post('/api/undo', { n: c.n }); toast('Undone'); await library(); activity() } catch (e) { oops(e) } } }, 'Undo') : '', el('small', {}, line(c)))) : [el('li', {}, 'Nothing yet')])))
  }
  const about = () => page('About', 'Your folder is the library. If SineShelf goes away, everything is still there, named and labeled.',
    el('div', { class: 'card' }, ...[['Version', S.state.version], ['Recordings', S.lib.total.toLocaleString()], ['Length', S.lib.hours.toFixed(1) + ' hours'], ['Folders', S.lib.folders.length]].map(([a, b]) => el('div', { class: 'set plain' }, el('span', {}, a), el('span', { class: 'end' }, String(b)))), el('a', { class: 'set plain', href: 'https://github.com/au12/SineShelf', target: '_blank', rel: 'noopener', style: 'color:inherit;text-decoration:none' }, el('span', {}, 'github.com/au12/SineShelf'), el('span', { class: 'end' }, '\u203A'))),
    el('p', { style: 'margin-top:14px' }, 'MIT license. Built on FFmpeg, TagLib and the typeface Archivo.'))

  const back = el('button', { class: 'back', 'data-back': '', 'aria-label': 'Back to folders' }); back.innerHTML = $('.back').innerHTML
  box.replaceChildren(el('div', { class: 'title2' }, back, el('h3', {}, 'Settings')),
    st.canWrite ? '' : state('bad', 'The recordings folder can\u2019t be changed', 'You can listen, but not label or file. In the container\u2019s settings, make the path read/write.'),
    group('Display and sound', choice('sun', 'Paint', 'The color of the case', [['', 'Like this device'], ['slate', 'Slate'], ['zinc', 'Zinc']], D.pref.get('paint', ''), v => local('paint', v)), choice('bulb', 'Bulb', 'The light in the window', [['', 'Ice'], ['amber', 'Amber'], ['white', 'White']], D.pref.get('lamp', ''), v => local('lamp', v)),
      sw('level', 'Match loudness', 'Turns loud recordings down to meet quiet ones. Not on iPhone, which doesn\u2019t let a page do that', D.pref.get('match', true), v => local('match', v)), sw('key', 'Clack when filing', 'Only ever between two recordings', D.pref.get('clack', true), v => local('clack', v))),
    group('Recordings', row('tag', 'Names and labels', p.neverTouch ? 'Beside the files, which are never changed' : 'Inside the files' + (p.tidyNames ? ', and the file is named to match' : ''), '', labels), row('wave', 'Waveforms and copies', S.lib.reading ? `Reading ${S.lib.reading} recordings` : 'Up to date', '', space)),
    group('Access', row('lock', 'Password', st.open ? 'None. Open on your home network' : st.twoStep ? 'Set, with two-step sign-in' : 'Set', dot(st.open ? 'do' : 'ok'), access)),
    group('Help', row('help', 'Help and support', st.debug ? 'Debug mode is on' : 'Check everything, make a report', st.debug ? dot('do') : '', help), row('list', 'Activity', 'What was done to your files, with undo', '', activity), row('tour', 'Take the tour', 'One minute', '', () => tour()), row('info', 'About', `SineShelf ${S.state.version}`, '', about)))
}
