#!/usr/bin/env python3
"""Draws docs/logo.svg, the moving logo at the top of the README: the letters stand on a shelf that is plucked.
Needs fontTools and brotli. The letters become outlines, so nothing has to be loaded to show it."""
import math, os
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
f = instantiateVariableFont(TTFont(f'{root}/web/archivo.woff2'), {'wght': 690, 'wdth': 125}); g, cmap, em = f.getGlyphSet(), f.getBestCmap(), f['head'].unitsPerEm
W, H, size = 1200, 340, 150
x, parts = 0, []
for c in 'SineShelf':
    a = g[cmap[ord(c)]].width / em * size - size * .01; parts.append((c, x, a)); x += a
left, width, base = (W - x) / 2, x, 208
shelf = base + size * .29
steps, long, plucks = 120, 6, [(0, 1, .30), (1.5, 2, .26), (3.0, 3, .24), (4.4, 4, .2)]  # when, how many waves, how far
def wave(t):
    rest = size * .085
    for t0, k, a in reversed(plucks):
        if t >= t0:
            u = t - t0
            if u < 1.05: return k, size * a * math.exp(-u / .3) * math.cos(2 * math.pi * 3.2 * u)
            return 1, rest * min(1, (u - 1.05) / .2)
    return 1, rest
y = lambda t, px: (lambda k, a: -a * math.sin(2 * math.pi * k * px / width))(*wave(t))
times = [i * long / steps for i in range(steps)] + [long]
pose = lambda t: 0 if t == long else t
line = lambda t: 'M' + 'L'.join(f'{left + width * i / 60:.1f} {shelf + y(pose(t), width * i / 60):.1f}' for i in range(61))
out = [f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" role="img" aria-label="SineShelf"><rect width="{W}" height="{H}" rx="26" fill="#424F57"/>']
for c, px, a in parts:
    pen = SVGPathPen(g, ntos=lambda v: f'{v:.1f}'.rstrip('0').rstrip('.')); g[cmap[ord(c)]].draw(TransformPen(pen, (size / em, 0, 0, -size / em, left + px, base)))
    lift = [min(y(pose(t), px + a * p) for p in (.1, .5, .9)) for t in times]
    out.append(f'<path fill="#F2F5F5" d="{pen.getCommands()}"><animateTransform attributeName="transform" type="translate" dur="{long}s" repeatCount="indefinite" values="{";".join(f"0 {v:.1f}" for v in lift)}"/></path>')
out.append(f'<path fill="none" stroke="#B6F3E4" stroke-width="{size * .13:.1f}" d="{line(5.9)}"><animate attributeName="d" dur="{long}s" repeatCount="indefinite" values="{";".join(line(t) for t in times)}"/></path></svg>')
s = ''.join(out); open(f'{root}/docs/logo.svg', 'w').write(s); print(len(s) // 1024, 'KB')
