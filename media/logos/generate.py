#!/usr/bin/env python3
"""Generate the vbx logo proposals, drawn in the Q-Jam house style.

Every SVG and PNG under media/logos/ is written by this script. Change the
geometry here and re-run; never edit the outputs by hand.

    python3 media/logos/generate.py

The style is Q-Jam's Orbit logo (~/src/qjam/media/brand/logo): monoline,
round-capped strokes of one weight, Q-Jam ink on white, and a single
signal-teal node as the only accent. The lettering is drawn, not set, with
the Q-jam logo's metrics, so a vbx lockup sits beside the Q-Jam logo as kin.

Each concept gets:
  mark.svg             the symbol alone, 100x100, light grounds
  mark-reverse.svg     the symbol on Night
  lockup.svg           the symbol with drawn "vbx" lettering, light grounds
  lockup-reverse.svg   the same, snow on Night
  app-icon.svg         macOS app icon on Apple's 1024 grid
and PNG previews of each. A contact sheet compares all five, small sizes
included.

PNGs are rendered with rsvg-convert when it is installed, otherwise with
headless Google Chrome; without either only the SVGs are written.
"""

import shutil
import subprocess
import tempfile
from math import atan2, cos, degrees, hypot, radians, sin
from pathlib import Path

OUT = Path(__file__).resolve().parent

# --- Palette: Q-Jam Signal Teal (q-jam brand/COLOURS.md) ---------------------
INK = "#0B2027"
TEAL = "#0FA3A3"
SNOW = "#EEF6F6"
NIGHT = "#071A1F"
WHITE = "#FFFFFF"


def polar(cx, cy, r, deg):
    """Point on a circle; 0 deg = right, 90 deg = down (SVG orientation)."""
    a = radians(deg)
    return cx + r * cos(a), cy + r * sin(a)


def n(v):
    return f"{round(v, 2):g}"


# --- A tiny drawing surface that knows its own bounding box ------------------
# Shapes are given in local units and placed by (ox, oy, s); the SVG is written
# in final coordinates, so a lockup needs no transforms and its viewBox is the
# exact ink extent.


class Pen:
    def __init__(self, ox=0.0, oy=0.0, s=1.0):
        self.ox, self.oy, self.s = ox, oy, s
        self.parts = []
        self.box = [1e9, 1e9, -1e9, -1e9]

    def at(self, ox, oy, s):
        """A pen drawing into the same picture with another placement."""
        p = Pen(ox, oy, s)
        p.parts, p.box = self.parts, self.box
        return p

    def _pt(self, x, y):
        return self.ox + x * self.s, self.oy + y * self.s

    def _grow(self, x, y, pad):
        b = self.box
        b[0], b[1] = min(b[0], x - pad), min(b[1], y - pad)
        b[2], b[3] = max(b[2], x + pad), max(b[3], y + pad)

    def line(self, pts, w, color):
        """Polyline with round caps and joins."""
        q = [self._pt(*p) for p in pts]
        sw = w * self.s
        for x, y in q:
            self._grow(x, y, sw / 2)
        d = "M" + " L".join(f"{n(x)} {n(y)}" for x, y in q)
        self.parts.append(
            f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{n(sw)}" '
            'stroke-linecap="round" stroke-linejoin="round"/>')

    def arc(self, cx, cy, r, a0, a1, w, color, tail=None):
        """Clockwise arc from a0 to a1 degrees, optionally continued by a
        straight tail to a local point (for letters such as b)."""
        x0, y0 = self._pt(*polar(cx, cy, r, a0))
        x1, y1 = self._pt(*polar(cx, cy, r, a1))
        sr, sw = r * self.s, w * self.s
        large = 1 if (a1 - a0) % 360 > 180 else 0
        steps = 48
        for i in range(steps + 1):
            self._grow(*self._pt(*polar(cx, cy, r, a0 + (a1 - a0) * i / steps)), sw / 2)
        d = f"M{n(x0)} {n(y0)} A{n(sr)} {n(sr)} 0 {large} 1 {n(x1)} {n(y1)}"
        if tail:
            tx, ty = self._pt(*tail)
            self._grow(tx, ty, sw / 2)
            d += f" L{n(tx)} {n(ty)}"
        self.parts.append(
            f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{n(sw)}" '
            'stroke-linecap="round" stroke-linejoin="round"/>')

    def ring(self, cx, cy, r, w, color):
        x, y = self._pt(cx, cy)
        sr, sw = r * self.s, w * self.s
        self._grow(x, y, sr + sw / 2)
        self.parts.append(f'<circle cx="{n(x)}" cy="{n(y)}" r="{n(sr)}" fill="none" '
                          f'stroke="{color}" stroke-width="{n(sw)}"/>')

    def dot(self, cx, cy, r, color):
        x, y = self._pt(cx, cy)
        sr = r * self.s
        self._grow(x, y, sr)
        self.parts.append(f'<circle cx="{n(x)}" cy="{n(y)}" r="{n(sr)}" fill="{color}"/>')

    def body(self):
        return "".join(self.parts)


def trimmed(a, b, ta, tb):
    """The segment a-b with ta cut from a's end and tb from b's."""
    (ax, ay), (bx, by) = a, b
    L = hypot(bx - ax, by - ay)
    ux, uy = (bx - ax) / L, (by - ay) / L
    return [(ax + ux * ta, ay + uy * ta), (bx - ux * tb, by - uy * tb)]


# --- The five marks -----------------------------------------------------------
# Every mark is drawn in a 100x100 box with the artwork inset ~5, at the Orbit
# mark's weight (13) unless the idea needs a lighter line. Each takes the ink
# colour and the node colour; the node is the only teal.

MW = 13           # the Orbit mark's stroke weight
GAP = 7           # clear space between a stroke's cap and a bead it meets


def strand(p, ink, node, w=MW):
    """1 Strand: beads on a thread. Two open beads, then the teal one at the
    end of the strand: the bead that is ready."""
    r = 13
    beads = [(21, 76), (50, 49), (80, 22)]
    lw = w * 0.72
    for a, b in zip(beads, beads[1:]):
        p.line(trimmed(a, b, r + lw / 2 + GAP * 0.6, r + lw / 2 + GAP * 0.6), lw, ink)
    for c in beads[:2]:
        p.ring(*c, r, lw, ink)
    p.dot(*beads[2], r + lw / 2, node)


def converge(p, ink, node, w=MW):
    """2 Converge: the v drawn as a dependency graph. Two open beads block the
    teal one where their edges meet; the v of vbx, and of every DAG."""
    r = 11
    a, b, c = (20, 21), (80, 21), (50, 77)
    lw = w * 0.85
    for top in (a, b):
        p.line(trimmed(top, c, r + lw / 2 + GAP * 0.7, 14 + GAP * 0.7), lw, ink)
        p.ring(*top, r, lw, ink)
    p.dot(*c, 14, node)


def orbit_b(p, ink, node, w=MW):
    """3 Orbit b: Q-Jam's Orbit as a lowercase b. The bowl is a bead on the
    stem's thread, and its tail has broken away into the teal node, exactly
    as in the Q-Jam mark: a sibling of the parent brand."""
    stem_x, top = 22, 10
    cx, cy, r = 47, 58, 25
    p.line([(stem_x, top), (stem_x, cy)], w, ink)
    # The bowl runs clockwise from the stem round the top, down the far side,
    # and stops short of the lower right, where the node has broken away.
    p.arc(cx, cy, r, 180, 360 + 22, w, ink)
    p.arc(cx, cy, r, 68, 180, w, ink)
    nx, ny = polar(cx, cy, r + 15.5, 45)
    p.dot(nx, ny, 8.5, node)


def loop(p, ink, node, w=MW):
    """4 Loop: beads threaded on a ring, Orbit's ring retold as a necklace.
    A strand closed on itself, and the one teal bead sitting where the
    Orbit's node sits."""
    c, r = 50, 33
    p.ring(c, c, r, w * 0.55, ink)
    for a in (165, 285):
        p.dot(*polar(c, c, r, a), 12, ink)
    # The teal bead stands off the ring a little, where Orbit's node sits.
    p.dot(*polar(c, c, r, 45), 14, node)


def crossing(p, ink, node, w=MW):
    """5 Crossing: the x of vbx as two threads crossing at one bead. The bead
    where every path meets is the bottleneck vbx exists to find."""
    c = (50, 50)
    hole = 23
    for a, b in (((16, 16), (84, 84)), ((84, 16), (16, 84))):
        p.line(trimmed(a, c, 0, hole), w, ink)
        p.line(trimmed(c, b, hole, 0), w, ink)
    p.dot(*c, 13, node)


# --- Lettering: "vbx" with the Q-jam logo's metrics ---------------------------
# Outer edges: cap height 5.4, x-height 20, baseline 60 (round overshoot 0.6).
# Stroke weight 7, round caps, the same bowl radius as Q-jam's a.

W = 7
H = W / 2
R = 17.1
TOP, BASE = 20 + H, 60 - H
ASC = 5.4 + H
DIAG = 30          # centreline width of v and x


def letter_v(p, x, ink):
    p.line([(x + H, TOP), (x + H + DIAG / 2, BASE), (x + H + DIAG, TOP)], W, ink)
    return x + DIAG + W


def letter_b(p, x, ink):
    s = x + H
    p.line([(s, ASC), (s, BASE)], W, ink)
    p.ring(s + R, 40, R, W, ink)
    return s + 2 * R + H


def letter_x(p, x, ink):
    p.line([(x + H, TOP), (x + H + DIAG * 0.9, BASE)], W, ink)
    p.line([(x + H + DIAG * 0.9, TOP), (x + H, BASE)], W, ink)
    return x + DIAG * 0.9 + W


LETTERS = {"v": letter_v, "b": letter_b, "x": letter_x}
SPACE = {("v", "b"): 6, ("b", "x"): 6}
MARK_GAP = 14      # mark to lettering, when the mark stands beside the word


def lockup(concept, ink, node):
    """The concept's mark with drawn "vbx" lettering. A mark that is a letter
    takes that letter's place, as Orbit takes the Q's in Q-jam; the others
    stand before the word at cap height."""
    pen = Pen()
    mark_fn, replaces, (sc, dy) = concept["mark"], concept["replaces"], concept["fit"]
    # Stroke in mark units that lands at the lettering's weight once scaled.
    mw = W / sc
    x = 0.0
    if not replaces:
        mark_fn(pen.at(-5 * sc, dy, sc), ink, node, mw)
        x = pen.box[2] + MARK_GAP
    prev = None
    for ch in "vbx":
        if prev:
            x += SPACE[(prev, ch)]
        if ch == replaces:
            start = pen.box[2] if pen.box[2] > -1e8 else 0
            sub = Pen()
            mark_fn(sub.at(0, 0, sc), ink, node, mw)
            ox = x - sub.box[0]
            mark_fn(pen.at(ox, dy, sc), ink, node, mw)
            x = ox + sub.box[2]
            del start
        else:
            x = LETTERS[ch](pen, x, ink)
        prev = ch
    return pen


def svg(view_box, body, title="vbx", extra=""):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{view_box}" role="img">'
            f"<title>{title}</title>{extra}{body}</svg>\n")


def framed(pen, pad, ground=None):
    x0, y0, x1, y1 = pen.box
    x0, y0, x1, y1 = x0 - pad, y0 - pad, x1 + pad, y1 + pad
    vb = f"{n(x0)} {n(y0)} {n(x1 - x0)} {n(y1 - y0)}"
    bg = (f'<rect x="{n(x0)}" y="{n(y0)}" width="{n(x1 - x0)}" height="{n(y1 - y0)}" '
          f'fill="{ground}"/>') if ground else ""
    return vb, bg + pen.body(), (x1 - x0, y1 - y0)


# --- macOS app icon: Apple's 1024 grid, 824 body, 185.4 corner ---------------

def app_icon(concept):
    body, inset, radius = 824, 100, 185.4
    art = 0.62 * body            # the mark's 100 box spans 56% of the body
    s = art / 100
    o = 512 - 50 * s
    pen = Pen()
    concept["mark"](pen.at(o, o, s), SNOW, TEAL)
    ground = (f'<rect x="{inset}" y="{inset}" width="{body}" height="{body}" '
              f'rx="{radius}" ry="{radius}" fill="{INK}"/>')
    return svg("0 0 1024 1024", ground + pen.body())


# --- Concepts -----------------------------------------------------------------
# fit: (scale from mark units to lettering units, vertical offset). A mark
# beside the word spans cap height to baseline, except Loop, whose ring is
# centred on the lettering's midline (y 40, halfway up the x-height); a mark standing in for a
# letter matches that letter's height, and its node may hang below the
# baseline as the Q's does in Q-jam.

CONCEPTS = [
    dict(slug="1-strand", name="Strand", mark=strand, replaces=None, fit=(0.62, 2.4),
         idea="Beads on a thread, the last one teal: the bead that is ready."),
    dict(slug="2-converge", name="Converge", mark=converge, replaces="v", fit=(0.66, 2.4),
         idea="The v drawn as a dependency graph: two beads block the teal one where they meet."),
    dict(slug="3-orbit-b", name="Orbit b", mark=orbit_b, replaces="b", fit=(0.66, 1.5),
         idea="Q-Jam's Orbit as a lowercase b: the bowl's tail breaks away into the teal node."),
    dict(slug="4-loop", name="Loop", mark=loop, replaces=None, fit=(0.62, 40 - 50 * 0.62),
         idea="Beads threaded on a ring, Orbit retold as a necklace, the teal bead where its node sits."),
    dict(slug="5-crossing", name="Crossing", mark=crossing, replaces="x", fit=(0.5, 15),
         idea="The x as two threads meeting at one bead: the bottleneck vbx finds."),
]


def mark_svg(concept, ink, ground=None):
    pen = Pen()
    concept["mark"](pen, ink, TEAL)
    bg = f'<rect width="100" height="100" fill="{ground}"/>' if ground else ""
    return svg("0 0 100 100", bg + pen.body())


def lockup_svg(concept, ink, ground=None):
    vb, body, size = framed(lockup(concept, ink, TEAL), 12 if ground else 2, ground)
    return svg(vb, body), size


# --- Contact sheet ------------------------------------------------------------

def sheet():
    col_w, row_h, pad = 1450, 250, 40
    rows = []
    y = 110
    for c in CONCEPTS:
        icon = app_icon(c)
        lock, (lw, lh) = lockup_svg(c, INK, WHITE)
        rlock, _ = lockup_svg(c, SNOW, NIGHT)
        cell = []
        cell.append(f'<text x="{pad}" y="{y + 26}" font-family="Atkinson Hyperlegible Next, '
                    f'Helvetica, sans-serif" font-size="22" font-weight="700" fill="{INK}">'
                    f'{c["slug"][0]} · {c["name"]}</text>')
        cell.append(f'<text x="{pad}" y="{y + 52}" font-family="Atkinson Hyperlegible Next, '
                    f'Helvetica, sans-serif" font-size="15" fill="#0D7A7A">{c["idea"]}</text>')
        top = y + 70
        # mark, large, on white
        cell.append(nested(mark_svg(c, INK), pad, top, 150, 150))
        # lockups on white and on night, in fixed columns
        k = min(120 / lh, 400 / lw)
        for i, doc in enumerate((lock, rlock)):
            x0 = 220 + i * 440
            if i:
                cell.append(f'<rect x="{x0 - 20}" y="{top - 5}" width="440" height="160" rx="12" fill="{NIGHT}"/>')
            cell.append(nested(doc, x0, top + 75 - lh * k / 2, lw * k, lh * k))
        # app icon at 150, 64, 32 and 16
        ix = 1110
        for size in (150, 64, 32, 16):
            cell.append(nested(icon, ix, top + (150 - size) / 2, size, size))
            ix += size + 14
        rows.append("".join(cell))
        y += row_h
    h = y + 20
    title = (f'<text x="{pad}" y="62" font-family="Atkinson Hyperlegible Next, Helvetica, sans-serif" '
             f'font-size="34" font-weight="700" fill="{INK}">vbx logo proposals '
             f'<tspan fill="#0D7A7A" font-weight="400">in the Q-Jam style</tspan></text>')
    body = f'<rect width="{col_w}" height="{h}" fill="{WHITE}"/>' + title + "".join(rows)
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {col_w} {h}" width="{col_w}" height="{h}">{body}</svg>\n', (col_w, h)


def nested(doc, x, y, w, h):
    inner = doc.strip().replace('<svg xmlns="http://www.w3.org/2000/svg" ',
                                f'<svg x="{n(x)}" y="{n(y)}" width="{n(w)}" height="{n(h)}" ', 1)
    return inner


# --- Rendering ----------------------------------------------------------------

CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"


def render(svg_path, png_path, width, height):
    rsvg = shutil.which("rsvg-convert")
    if rsvg:
        subprocess.run([rsvg, "-w", str(width), str(svg_path), "-o", str(png_path)], check=True)
        return True
    if not Path(CHROME).exists():
        return False
    with tempfile.TemporaryDirectory() as tmp:
        html = Path(tmp) / "page.html"
        html.write_text(
            "<!doctype html><html><head><style>html,body{margin:0;background:transparent}"
            f"img{{display:block;width:{width}px;height:{height}px}}</style></head>"
            f'<body><img src="{svg_path.as_uri()}"></body></html>')
        subprocess.run([CHROME, "--headless", "--disable-gpu", "--hide-scrollbars",
                        "--default-background-color=00000000", "--force-device-scale-factor=1",
                        f"--window-size={width},{height}", f"--screenshot={png_path}",
                        "--allow-file-access-from-files", html.as_uri()],
                       check=True, capture_output=True)
    return True


def main():
    written = []
    for c in CONCEPTS:
        d = OUT / c["slug"]
        d.mkdir(exist_ok=True)
        files = {
            "mark.svg": mark_svg(c, INK),
            "mark-reverse.svg": mark_svg(c, SNOW, NIGHT),
            "lockup.svg": lockup_svg(c, INK)[0],
            "lockup-reverse.svg": lockup_svg(c, SNOW, NIGHT)[0],
            "app-icon.svg": app_icon(c),
        }
        for name, text in files.items():
            (d / name).write_text(text)
            written.append(d / name)
    doc, (sw, sh) = sheet()
    (OUT / "contact-sheet.svg").write_text(doc)
    print(f"wrote {len(written) + 1} SVGs")

    jobs = [(OUT / "contact-sheet.svg", OUT / "contact-sheet.png", sw, sh)]
    for c in CONCEPTS:
        d = OUT / c["slug"]
        _, (lw, lh) = lockup_svg(c, INK)
        px_h = 240
        px_w = round(px_h * lw / lh)
        jobs += [
            (d / "mark.svg", d / "mark-512.png", 512, 512),
            (d / "lockup.svg", d / "lockup.png", px_w, px_h),
            (d / "lockup-reverse.svg", d / "lockup-reverse.png", px_w, px_h),
            (d / "app-icon.svg", d / "app-icon-512.png", 512, 512),
        ]
    done = 0
    for src, dst, w, h in jobs:
        if not render(src, dst, w, h):
            print("no rsvg-convert or Google Chrome: PNG previews skipped")
            return
        done += 1
    print(f"wrote {done} PNGs")


if __name__ == "__main__":
    main()
