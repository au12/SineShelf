#!/usr/bin/env python3
"""Takes the README's screenshots against the made-up library. Usage: go build -o /tmp/ss . && python3 tools/screens.py /tmp/ss
Needs FFmpeg, Playwright and Chrome (or CHROME=/path/to/it)."""
import json, os, shutil, subprocess, sys, tempfile, time, urllib.request
from playwright.sync_api import sync_playwright
root = os.path.dirname(os.path.dirname(os.path.abspath(__file__))); out = f'{root}/docs/screenshots'; os.makedirs(out, exist_ok=True)
lib, data, port = tempfile.mkdtemp(), tempfile.mkdtemp(), 7479; url = f'http://127.0.0.1:{port}'
subprocess.run([f'{root}/tools/demo.sh', lib], check=True)
app = subprocess.Popen([sys.argv[1]], env={**os.environ, 'RECORDINGS': lib, 'DATA': data, 'PORT': str(port), 'TZ': 'America/New_York'})
def get(u): return json.load(urllib.request.urlopen(url + u))
def post(u, b): return urllib.request.urlopen(urllib.request.Request(url + u, json.dumps(b).encode(), {'X-SineShelf': '1', 'Content-Type': 'application/json'})).read()
try:
    time.sleep(1.5); post('/api/setup', {'open': True})
    while get('/api/library')['reading'] or any('still to draw' in c['say'] for c in get('/api/check')): time.sleep(1)
    with sync_playwright() as pw:
        b = pw.chromium.launch(executable_path=os.environ.get('CHROME', '/usr/bin/google-chrome'), args=['--autoplay-policy=no-user-gesture-required'])
        def page(w, h, phone=False, scale=2):
            p = b.new_context(viewport={'width': w, 'height': h}, device_scale_factor=scale, has_touch=phone, is_mobile=phone, color_scheme='dark', timezone_id='America/New_York').new_page()
            p.goto(url); p.wait_for_selector('body[data-ready]', state='attached'); p.evaluate("localStorage.setItem('tour','done')"); p.wait_for_timeout(600); return p
        def shot(p, name): p.screenshot(path=f'{out}/{name}.jpg', type='jpeg', quality=86); print(name)
        d = page(1440, 900, scale=1.5); later = d.locator('text=Later')
        if later.count(): later.first.click()
        d.click('.row:has-text("Owls")'); d.wait_for_timeout(3200); shot(d, 'desktop-shelf')
        d.click('.pile'); d.wait_for_timeout(1600); d.keyboard.type('Grandpa boat story, the lake, summer 1994', delay=15); d.wait_for_timeout(900); shot(d, 'desktop-sort')
        d.keyboard.press('Escape'); d.click('.air'); d.wait_for_timeout(900); d.click('.station:has-text("Field")'); d.wait_for_timeout(2200); shot(d, 'desktop-on-air')
        d.evaluate('SS.D.setPlay(false)'); d.click('.brand .legend'); d.wait_for_timeout(700); shot(d, 'desktop-settings')
        m = page(390, 844, True); later = m.locator('text=Later')
        if later.count() and later.first.is_visible(): later.first.tap()
        m.wait_for_timeout(300); shot(m, 'mobile-folders')
        m.tap('text=Everything'); m.wait_for_timeout(500); m.tap('.row:has-text("Owls")'); m.wait_for_timeout(2600); shot(m, 'mobile-recording')
        m.tap('#v-rec [data-back]'); m.tap('#v-list [data-back]'); m.tap('.pile'); m.wait_for_timeout(1800); shot(m, 'mobile-sort')
        b.close()
finally:
    app.terminate(); app.wait(10); shutil.rmtree(lib, True); shutil.rmtree(data, True)
