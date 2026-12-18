#!/usr/bin/env python3
"""Generate the vbx app-icon artwork: the Loop mark, in the Q-Jam style.

    ./scripts/make-icon.py Resources            # write vbx-icon.svg

Loop is concept 4 of the logo proposals in media/logos/: beads threaded on a
ring, Q-Jam's Orbit mark retold as a necklace, with the one signal-teal bead
where Orbit's node sits. It is drawn in Q-Jam's palette (q-jam
brand/COLOURS.md): snow on Q-Jam ink, teal as the only accent. The geometry
below is the `loop` mark of media/logos/generate.py, in its 100x100 box;
change both together.

Geometry follows Apple's macOS icon grid: a 1024x1024 canvas with the icon
body inset 100pt on every side and a 185.4pt corner radius. Anything drawn
outside that body is shadow only, so the artwork survives the squircle mask
macOS applies in the Dock.
"""
import math
import pathlib
import sys

CANVAS = 1024.0
INSET = 100.0
BODY = CANVAS - 2 * INSET  # 824
RADIUS = 0.225 * BODY  # 185.4

# Q-Jam Signal Teal.
INK = "#0B2027"    # the tile
SNOW = "#EEF6F6"   # the ring and the two open beads
TEAL = "#0FA3A3"   # the ready bead, the only accent

# The mark, in its 100x100 box: a ring of radius 33 at the Orbit mark's
# lighter thread weight, two snow beads, and the teal bead at 45 degrees
# (lower right), where Orbit's node sits.
RING_C, RING_R, RING_W = 50.0, 33.0, 13 * 0.55
BEADS = ((165, 12.0, SNOW), (285, 12.0, SNOW), (45, 14.0, TEAL))

# The mark's 100 box spans this share of the icon body.
ART = 0.62


def polar(cx, cy, r, deg):
    """Point on a circle; 0 deg = right, 90 deg = down (SVG orientation)."""
    a = math.radians(deg)
    return cx + r * math.cos(a), cy + r * math.sin(a)


def icon_svg():
    s = ART * BODY / 100
    o = CANVAS / 2 - 50 * s

    def at(v):
        return o + v * s

    body = f'x="{INSET}" y="{INSET}" width="{BODY}" height="{BODY}" rx="{RADIUS}" ry="{RADIUS}"'
    out = []
    add = out.append
    add('<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" '
        'viewBox="0 0 1024 1024" role="img" aria-label="vbx">')
    add('<defs>')
    add('<filter id="cast" x="-30%" y="-30%" width="160%" height="170%">'
        '<feDropShadow dx="0" dy="18" stdDeviation="20" flood-color="#000000" '
        'flood-opacity="0.38"/></filter>')
    add('</defs>')
    add(f'<rect {body} fill="{INK}" filter="url(#cast)"/>')
    add(f'<circle cx="{at(RING_C):.1f}" cy="{at(RING_C):.1f}" r="{RING_R * s:.1f}" fill="none" '
        f'stroke="{SNOW}" stroke-width="{RING_W * s:.1f}"/>')
    for angle, r, colour in BEADS:
        x, y = polar(RING_C, RING_C, RING_R, angle)
        add(f'<circle cx="{at(x):.1f}" cy="{at(y):.1f}" r="{r * s:.1f}" fill="{colour}"/>')
    # A hairline on the body's edge keeps the ink tile distinct on a dark Dock.
    add(f'<rect x="{INSET + 1}" y="{INSET + 1}" width="{BODY - 2}" height="{BODY - 2}" '
        f'rx="{RADIUS - 1}" ry="{RADIUS - 1}" fill="none" stroke="#FFFFFF" '
        'stroke-opacity="0.14" stroke-width="2"/>')
    add('</svg>')
    return "\n".join(out) + "\n"


def main(argv):
    out_dir = pathlib.Path(argv[1] if len(argv) > 1 else "Resources")
    out_dir.mkdir(parents=True, exist_ok=True)
    path = out_dir / "vbx-icon.svg"
    path.write_text(icon_svg())
    print(path)


if __name__ == "__main__":
    main(sys.argv)
