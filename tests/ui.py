"""Drives the real app in a real browser, at desktop and phone sizes, and checks what happened to the files.

    go build -o /tmp/sineshelf . && python3 tests/ui.py /tmp/sineshelf
"""
import base64, hmac, struct, json, math, os, re, shutil, subprocess, sys, tempfile, time, urllib.request
from playwright.sync_api import sync_playwright

BIN = sys.argv[1]; ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__))); PORT = 7499; URL = f'http://127.0.0.1:{PORT}'
CHROME = os.environ.get('CHROME') or ('/usr/bin/google-chrome' if os.path.exists('/usr/bin/google-chrome') else None)
seed = tempfile.mkdtemp(); subprocess.run([f'{ROOT}/tools/demo.sh', seed], check=True, stdout=subprocess.DEVNULL)
passed = 0
def ok(what, good, more=''):
    global passed
    if not good: raise AssertionError(f'{what} {more}')
    passed += 1; print('  ok', what)
def tree(d): return sorted(os.path.relpath(os.path.join(a, f), d) for a, _, fs in os.walk(d) for f in fs)
def tags(p): j = json.loads(subprocess.check_output(['ffprobe', '-v', 'error', '-of', 'json', '-show_format', p])); return {k.upper(): v for k, v in j['format'].get('tags', {}).items()}
def sound(p): return subprocess.check_output(['ffmpeg', '-v', 'error', '-i', p, '-map', '0:a:0', '-c', 'copy', '-f', 'hash', '-'])

class App:
    all = []
    def __init__(self, seeded=True, setup=True):
        self.lib, self.data = tempfile.mkdtemp(), tempfile.mkdtemp(); App.all.append(self)
        if seeded: shutil.rmtree(self.lib); shutil.copytree(seed, self.lib)
        self.start()
        if setup: self.post('/api/setup', {'open': True}); self.settle()
    def start(self):
        self.p = subprocess.Popen([BIN], env={**os.environ, 'RECORDINGS': self.lib, 'DATA': self.data, 'PORT': str(PORT), 'TZ': 'America/New_York'}, stdout=subprocess.DEVNULL)
        for _ in range(100):
            try: urllib.request.urlopen(URL + '/api/state'); return
            except OSError: time.sleep(.05)
        raise RuntimeError('it never started')
    def post(self, u, b): return json.load(urllib.request.urlopen(urllib.request.Request(URL + u, json.dumps(b).encode(), {'X-SineShelf': '1', 'Content-Type': 'application/json'})))
    def get(self, u): return json.load(urllib.request.urlopen(URL + u))
    def settle(self):
        for _ in range(600):
            c = self.get('/api/check')
            if c[-1]['say'] == 'All drawn' and not self.get('/api/library')['reading']: return
            time.sleep(.1)
        raise RuntimeError('it never finished reading')
    def stop(self): self.p.terminate(); self.p.wait(10); shutil.rmtree(self.lib, True); shutil.rmtree(self.data, True)

def page(b, w, h, phone=False, **k):
    c = b.new_context(viewport={'width': w, 'height': h}, has_touch=phone, is_mobile=phone, color_scheme=k.get('scheme', 'dark'), timezone_id='America/New_York'); p = c.new_page(); p.errors = []
    p.on('pageerror', lambda e: p.errors.append(f'{e} {e.stack}')); p.goto(URL)
    if k.get('wait', True): p.wait_for_selector('body[data-ready]', state='attached')
    return p
def wait(p, js, ms=7000):  # the page forbids eval, so ask from outside
    end = time.time() + ms / 1000
    while time.time() < end:
        if p.evaluate(f'!!({js})'): return
        p.wait_for_timeout(40)
    raise AssertionError(f'never happened: {js}')
def totp(key):
    h = hmac.new(base64.b32decode(key), struct.pack('>q', int(time.time()) // 30), 'sha1').digest(); o = h[-1] & 15
    return f"{(struct.unpack('>I', h[o:o + 4])[0] & 0x7fffffff) % 1000000:06d}"
def turn(p, deg, steps=24):
    r = p.locator('#wheel').bounding_box(); x, y, R = r['x'] + r['width'] / 2, r['y'] + r['height'] / 2, r['width'] * .38
    p.mouse.move(x, y - R); p.mouse.down()
    for i in range(1, steps + 1): a = math.radians(deg * i / steps); p.mouse.move(x + R * math.sin(a), y - R * math.cos(a)); p.wait_for_timeout(14)

def desktop(b):
    print('desktop'); a = App(); p = page(b, 1440, 900)
    ok('a mystery from the pile is loaded, and quiet', p.evaluate('SS.D.rec.folder===""&&!SS.D.m.playing'))
    p.click('.row:has-text("Owls")'); wait(p, 'SS.D.audio.currentTime>.3&&!SS.D.audio.paused'); ok('a click on a row plays it', True)
    p.keyboard.press('Space'); wait(p, 'SS.D.audio.paused'); ok('Space stops it', True)

    # The wheel: one turn is ten seconds, with sound under the hand.
    p.evaluate('SS.D.seek(20)'); p.wait_for_timeout(500); turn(p, 180); p.wait_for_timeout(250)
    at = p.evaluate('SS.D.m.pos'); ok('half a turn is five seconds', abs(at - 25) < .15, at); ok('the hand has the sound', p.evaluate('SS.D.m.hand&&SS.D.audio.paused'))
    p.evaluate('window.loud=0;window._f=SS.D.scrub.tape.run.bind(SS.D.scrub.tape);SS.D.scrub.tape.run=o=>{_f(o);for(const v of o)loud=Math.max(loud,Math.abs(v))};0')
    r = p.locator('#wheel').bounding_box(); x, y, R = r['x'] + r['width'] / 2, r['y'] + r['height'] / 2, r['width'] * .38
    for i in range(60): t = math.radians(180 - i * 4); p.mouse.move(x + R * math.sin(t), y - R * math.cos(t)); p.wait_for_timeout(16)
    ok('turning back makes sound', p.evaluate('loud') > .01, p.evaluate('loud')); p.mouse.up(); wait(p, '!SS.D.m.hand'); p.wait_for_timeout(300)
    ok('letting go leaves the player where the wheel is', abs(p.evaluate('SS.D.audio.currentTime-SS.D.m.pos')) < .1)
    p.keyboard.press('Space'); wait(p, '!SS.D.audio.paused'); turn(p, 40, 8); ok('a finger on the wheel holds the sound', p.evaluate('SS.D.audio.paused')); p.mouse.up(); wait(p, '!SS.D.audio.paused&&!SS.D.m.hand'); ok('letting go plays on', True)
    was = p.evaluate('SS.D.m.pos'); f = p.locator('#fwd').bounding_box(); p.mouse.move(f['x'] + 20, f['y'] + 20); p.mouse.down(); p.wait_for_timeout(1500); p.mouse.up(); wait(p, '!SS.D.m.hand'); ok('holding a key winds', p.evaluate('SS.D.m.pos') > was + 3)
    p.click('#fwd'); p.keyboard.press('Space')

    # Skim, marks, tags, dates
    p.click('.row:has-text("Rain on the tin roof")'); wait(p, 'SS.D.m.playing'); p.keyboard.press('k'); p.wait_for_timeout(400); a0 = p.evaluate('SS.D.m.pos'); p.wait_for_timeout(3000); ok('skim jumps ahead by itself', p.evaluate('SS.D.m.pos') > a0 + 20); p.keyboard.press('Space')
    p.evaluate('SS.D.seek(65)'); p.wait_for_timeout(350); p.keyboard.press('m'); p.fill('#sheet input', 'dog barks'); p.keyboard.press('Enter'); p.wait_for_selector('.cues:visible >> text=dog barks')
    rain = f'{a.lib}/Field/Weather/Rain on the tin roof.mp3'; ok('a mark is a line in the file\'s notes', '1:05 dog barks' in tags(rain)['COMMENT'], tags(rain))
    p.fill('.tag.add:visible', 'gutter'); p.keyboard.press('Enter'); p.wait_for_selector('.tag:visible >> text=gutter'); ok('a tag is in the file', tags(rain)['KEYWORDS'] == 'storm; thunder; gutter', tags(rain))
    p.fill('.tag.add:visible', 'field'); p.keyboard.press('Enter'); p.wait_for_selector('text=already in Field'); ok('a folder name isn\'t repeated as a tag', 'field' not in tags(rain)['KEYWORDS'])
    p.fill('[aria-label="When it was recorded"]:visible', 'late 80s'); p.keyboard.press('Enter'); wait(p, "document.querySelector('#paper [aria-label=\"When it was recorded\"]').value=='Between 1987 and 1989'"); ok('dates are read as people say them', tags(rain)['DATE_EDTF'] == '[1987..1989]')
    p.fill('[aria-label="When it was recorded"]:visible', 'blursday'); p.keyboard.press('Enter'); p.wait_for_selector('.toast.bad'); ok('nonsense is refused', tags(rain)['DATE_EDTF'] == '[1987..1989]')
    p.keyboard.press('/'); p.keyboard.type('weather gutter'); wait(p, 'SS.S.total===1'); ok('search joins folders and tags', True); p.keyboard.press('Escape')

    # Sorting
    before = {n: sound(f'{a.lib}/{n}') for n in ('20190603_142210.m4a', 'DR0000_0012.wav')}; old = open(f'{a.lib}/DR0000_0012.wav', 'rb').read(); t0 = os.stat(f'{a.lib}/DR0000_0012.wav').st_mtime
    p.click('.pile'); wait(p, 'SS.D.rec?.file.startsWith("20190603")&&SS.D.m.playing'); ok('sorting starts playing', True)
    wait(p, "document.querySelector('.pad.pick')?.innerText.includes('Machines')"); ok('the likely folder is offered', True)
    p.keyboard.type('Coil again, angrier'); wait(p, "document.querySelector('#clue').innerText.includes('2019-06-03 Coil again, angrier.m4a')"); p.keyboard.press('Enter')
    wait(p, 'SS.D.rec?.file.startsWith("aircheck")&&SS.D.m.playing'); ok('the next one is already playing', True); p.evaluate('SS.S.saving')
    f = f'{a.lib}/Machines/2019-06-03 Coil again, angrier.m4a'; ok('it is filed, named and dated on the disk', os.path.exists(f) and not os.path.exists(f'{a.lib}/20190603_142210.m4a'), tree(a.lib)); ok('its sound is untouched', sound(f) == before['20190603_142210.m4a']); ok('its first name is inside', tags(f)['ORIGINALFILENAME'] == '20190603_142210.m4a')
    p.keyboard.press('Escape'); p.keyboard.press('1'); wait(p, 'SS.D.rec?.file.startsWith("DR0000")'); p.evaluate('SS.S.saving'); ok('a digit files at once and keeps an unnamed file\'s name', any(x.endswith('/aircheck_2001_B.mp3') for x in tree(a.lib)))
    p.keyboard.press('Control+z'); wait(p, 'SS.D.rec?.file.startsWith("aircheck")'); ok('undo brings it back to the pile', os.path.exists(f'{a.lib}/aircheck_2001_B.mp3'))
    p.keyboard.press('ArrowDown'); wait(p, 'SS.D.rec?.file.startsWith("DR0000")'); p.keyboard.type('1987 boat story, the lake', delay=60)
    wait(p, 'document.querySelector("#namer").value==="1987 boat story, the lake"'); ok('a label may start with digits', p.input_value('#namer') == '1987 boat story, the lake'); wait(p, "document.querySelector('#clue').innerText.includes('1987 boat story, the lake.wav')")
    p.click('#else'); p.fill('#sheet input', 'Family / Boats'); p.keyboard.press('Enter'); wait(p, 'SS.D.rec?.file.startsWith("New Recording")'); p.evaluate('SS.S.saving')
    f = f'{a.lib}/Family/Boats/1987 boat story, the lake.wav'; ok('a new folder can be made on the way', os.path.exists(f), tree(a.lib)); ok('a WAV keeps its sound', sound(f) == before['DR0000_0012.wav']); ok('its date only moved two seconds', abs(os.stat(f).st_mtime - t0 - 2) < .01)
    p.click('#aside'); wait(p, 'SS.D.rec?.file.startsWith("REC")'); p.evaluate('SS.S.saving'); ok('set aside moves it to a real folder', os.path.exists(f'{a.lib}/_Set aside/New Recording 7.m4a'))
    for _ in range(9):
        if p.locator('#zero').is_visible(): break
        now = p.evaluate('SS.D.rec.id'); p.keyboard.press('Escape'); p.keyboard.press('3'); wait(p, f'!SS.D.rec||SS.D.rec.id!="{now}"')
    p.wait_for_selector('#zero h3'); wait(p, 'SS.D.m.playing&&!SS.D.audio.paused'); ok('an empty pile plays back what was filed', p.locator('.night button').count() == 7, p.locator('.night button').count()); p.wait_for_timeout(2300); ok('two seconds of each', p.evaluate('SS.D.reelAt()') >= 1)
    ok('nothing is left loose', not [x for x in tree(a.lib) if '/' not in x], tree(a.lib)); p.click('#quit')

    # Give back the original
    p.click('.row:has-text("boat story")'); wait(p, 'SS.D.rec?.name.includes("boat")'); p.click('.adds:visible >> text=More'); p.click('#sheet >> text=Give back the original'); p.click('#sheet >> text=Give it back'); p.wait_for_selector('text=The original is back')
    ok('the original comes back byte for byte', open(f'{a.lib}/Family/Boats/DR0000_0012.wav', 'rb').read() == old and abs(os.stat(f'{a.lib}/Family/Boats/DR0000_0012.wav').st_mtime - t0) < .01)

    # Moving things in Finder while the app runs
    i = p.evaluate("SS.S.items.find(x=>x.name.startsWith('Owls')).id"); os.makedirs(f'{a.lib}/Birds'); os.rename(f'{a.lib}/Field/Animals/Owls, back porch.flac', f'{a.lib}/Birds/owls.flac'); time.sleep(5.1); a.post('/api/scan', {})
    r = a.get('/api/rec/' + i); ok('a file moved behind our back is still the same recording', r['folder'] == 'Birds' and r['ready'] and r['notes'].startswith('0:05'), r)
    p.wait_for_selector('#tree >> text=Birds'); ok('the page notices by itself', True)

    # On air
    p.click('.air'); wait(p, 'SS.S.tuned&&SS.D.m.playing&&!SS.D.audio.paused'); p.click('.station:has-text("Field")'); wait(p, 'SS.S.tuned=="Field"&&SS.D.rec.folder.startsWith("Field")&&!SS.D.audio.paused&&SS.D.audio.readyState>2'); s1 = next(x for x in a.get('/api/onair') if x['folder'] == 'Field')
    ok('a station plays from where the clock says', s1['now']['id'] != p.evaluate('SS.D.rec.id') or abs(s1['at'] - p.evaluate('SS.D.audio.currentTime')) < 1.5, s1['at'])
    p.click('[data-act=next]:visible'); wait(p, 'SS.S.tuned!="Field"&&!SS.D.rec.folder.startsWith("Field")&&!SS.D.audio.paused'); ok('next is the next station', True); p.keyboard.press('Space')

    # The logo
    p.evaluate('SS.D.setPlay(false)'); g = p.locator('.tree .logo').bounding_box(); p.mouse.move(g['x'] + 80, g['y'] + 15); p.mouse.down(); p.mouse.move(g['x'] + 85, g['y'] - 4, steps=5); ok('the logo sings when pulled', p.evaluate('SS.logos()[0].sounding()')); p.mouse.up(); p.wait_for_timeout(1300); ok('and falls silent', not p.evaluate('SS.logos()[0].sounding()'))

    # Settings, tour, light paint
    p.click('.brand >> text=Settings'); p.select_option('select[aria-label=Paint]', 'zinc'); ok('the paint changes', p.evaluate('getComputedStyle(document.body).backgroundColor') == 'rgb(196, 204, 207)')
    p.click('text=Help and support'); p.click('text=Check everything'); p.wait_for_selector('text=Sound comes out'); p.click('#settings .up'); p.click('text=Activity'); p.wait_for_selector('.hist >> text=Set aside'); p.click('#settings .up'); p.click('.set:has-text("Take the tour")')
    n = 0
    while p.locator('#tour').is_visible() and n < 9: p.wait_for_timeout(900); p.locator('#tour .key.dark').click(); n += 1; p.wait_for_timeout(100)
    ok('the tour runs to its end', n >= 3, n); ok('no errors on the page', not p.errors, p.errors); a.stop()

def small(b):
    print('small phone'); a = App(); p = page(b, 360, 640, True); p.tap('.pile'); wait(p, 'SS.D.m.playing')
    ok('sorting fits a small phone', p.evaluate("document.documentElement.scrollWidth<=360&&[...document.querySelectorAll('.pad,.more .key')].filter(x=>x.offsetParent).every(x=>{const r=x.getBoundingClientRect();return r.height>=38&&r.right<=360})"), p.evaluate("[...document.querySelectorAll('.pad,.more .key')].filter(x=>x.offsetParent).map(x=>x.getBoundingClientRect().height+' '+x.getBoundingClientRect().right).join()")); p.screenshot(path='/tmp/small.png'); a.stop()

def phone(b):
    print('phone'); a = App(); p = page(b, 390, 844, True)
    ok('it opens on the folders', p.locator('.tree').is_visible() and not p.locator('.window').is_visible())
    p.tap('#tree >> text=Everything'); p.tap('.row:has-text("Wind in")'); wait(p, 'SS.D.m.playing'); ok('a recording has its own page', p.locator('#v-rec').is_visible() and p.locator('#wheel').is_visible())
    p.tap('#v-rec [data-back]'); ok('the strip keeps it playing', p.locator('#strip').is_visible() and p.evaluate('SS.D.m.playing')); p.tap('#v-list [data-back]'); p.tap('.pile'); wait(p, 'SS.S.view=="sort"&&SS.D.m.playing')
    wait(p, "(()=>{const b=[...document.querySelectorAll('.pad')].filter(x=>x.offsetParent).map(x=>x.getBoundingClientRect());return b.length==6&&b[0].width>150&&b[0].top==b[1].top&&b.every(r=>r.height>=44)})()"); ok('six folders, side by side', True)
    p.tap('#namer'); p.wait_for_timeout(100); ok('the deck steps aside for the keyboard', not p.locator('#wheel').is_visible()); p.keyboard.type('Angry coil'); wait(p, "document.querySelector('#clue').innerText.includes('Angry coil')"); p.keyboard.press('Enter'); p.wait_for_timeout(250); p.tap('.pad:has-text("Machines")'); wait(p, 'SS.D.rec?.file.startsWith("aircheck")'); p.evaluate('SS.S.saving'); ok('labeling works on a phone', os.path.exists(f'{a.lib}/Machines/2019-06-03 Angry coil.m4a'), tree(a.lib))
    p.tap('#undo2'); wait(p, 'SS.D.rec?.file.startsWith("20190603")'); ok('undo is within reach', True)
    for v in ('tree', 'list', 'rec', 'sort', 'air', 'settings'): p.evaluate(f'SS.go("{v}")'); p.wait_for_timeout(250); ok(f'{v} fits the screen', p.evaluate('document.documentElement.scrollWidth') <= 390 and p.evaluate("[...document.querySelectorAll('button,input')].filter(x=>x.offsetParent&&!x.closest('#toasts')).every(x=>{const r=x.getBoundingClientRect();return r.left>=-1&&r.right<=391})"))
    ok('no errors on the page', not p.errors, p.errors); a.stop()

def fresh(b):
    print('a new shelf'); a = App(seeded=False, setup=False); p = page(b, 1100, 700, wait=False)
    p.fill('#password', 'short'); p.keyboard.press('Enter'); p.wait_for_selector('text=at least 8'); p.fill('#password', 'long enough'); p.keyboard.press('Enter'); p.wait_for_selector('text=An empty shelf'); ok('a password is set on the first visit', True)
    q = page(b, 390, 700, True, wait=False); q.wait_for_selector('text=Come in'); q.fill('#password', 'wrong one'); q.keyboard.press('Enter'); q.wait_for_selector("text=That isn't the password"); q.fill('#password', 'long enough'); q.keyboard.press('Enter'); q.wait_for_selector('body[data-ready]', state='attached'); ok('another device signs in with it', True)
    q.evaluate('SS.go("settings")'); q.tap('text=Password'); q.tap('text=Set it up'); q.wait_for_selector('img[alt^="QR"]'); key = q.evaluate("document.querySelector('.form p[style*=select]').textContent"); q.fill('#newcode', totp(key)); q.screenshot(path='/tmp/two.png'); q.tap('button:has-text("Turn it on")'); q.wait_for_selector('text=Set, with two-step sign-in')
    r = page(b, 1100, 700, wait=False); r.fill('#password', 'long enough'); r.keyboard.press('Enter'); r.wait_for_selector('#code:visible'); r.fill('#code', totp(key)); r.keyboard.press('Enter'); r.wait_for_selector('body[data-ready]', state='attached'); ok('two-step sign-in asks for the code', True)
    with p.expect_file_chooser() as c: p.click('.empty .key')
    c.value.set_files([f'{seed}/DR0000_0012.wav', f'{seed}/Family/Holidays/It\'s a train.flac', __file__]); p.wait_for_selector('text=2 recordings added'); ok('recordings can be added from the page', len(tree(a.lib)) == 2, tree(a.lib)); p.click('.toast >> text=Sort'); p.wait_for_selector('text=Make your first folder'); p.click('text=Make your first folder'); p.fill('#sheet input', 'Family'); p.keyboard.press('Enter'); p.wait_for_selector('.pad >> text=Family'); ok('the first folder can be made while sorting', os.path.isdir(f'{a.lib}/Family'))
    ok('no errors on the page', not p.errors + q.errors, p.errors + q.errors); a.stop()

with sync_playwright() as pw:
    b = pw.chromium.launch(executable_path=CHROME, args=['--autoplay-policy=no-user-gesture-required'])
    try:
        for f in (desktop, phone, small, fresh):
            if len(sys.argv) < 3 or f.__name__ in sys.argv[2:]: f(b)
    except BaseException:
        for c in b.contexts:
            for q in c.pages: q.screenshot(path=f'/tmp/ui-failed-{b.contexts.index(c)}.png'); print('page errors:', getattr(q, 'errors', ''))
        raise
    finally:
        for x in App.all: x.p.kill()
        shutil.rmtree(seed, True)
print(passed, 'checks passed')
