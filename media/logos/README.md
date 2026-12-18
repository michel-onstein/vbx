# vbx logo proposals

**Status:** Decided — Loop. Five directions for a vbx logo, drawn in the
Q-Jam house style. Loop (concept 4) is the vbx logo and app icon
(ADR-029): `scripts/make-icon.py` draws the icon from the same geometry as
`loop` here, and `4-loop/lockup.svg` is the logo with its name.

The style is the Q-Jam Orbit logo (`~/src/qjam/media/brand/logo`):
monoline strokes of one weight with round caps, Q-Jam ink (`#0B2027`) on
white or snow (`#EEF6F6`) on night (`#071A1F`), and one signal-teal
(`#0FA3A3`) node as the only accent. The `vbx` lettering is drawn rather than
set, on the Q-jam logo's metrics and stroke weight, so the two logos read as
one family.

![All five concepts](contact-sheet.png)

| Concept | Idea |
|---|---|
| [1 Strand](1-strand/) | Beads on a thread; the last one is teal, the bead that is ready. |
| [2 Converge](2-converge/) | The v drawn as a dependency graph: two beads block the teal one where their edges meet. |
| [3 Orbit b](3-orbit-b/) | Q-Jam's Orbit as a lowercase b, its bowl's tail broken away into the teal node. The closest sibling to the parent brand. |
| [4 Loop](4-loop/) | Beads threaded on a ring, Orbit retold as a necklace, with the teal bead where Orbit's node sits. In the lockup the ring is centred on the lettering's midline. |
| [5 Crossing](5-crossing/) | The x as two threads meeting at one bead: the bottleneck vbx exists to find. |

Where a mark is a letter of the name (Converge, Orbit b, Crossing) it takes
that letter's place in the lockup, as Orbit takes the Q's in Q-jam. Strand and
Loop stand before the word.

## Files

Each concept folder holds `mark.svg`, `mark-reverse.svg`, `lockup.svg`,
`lockup-reverse.svg` and `app-icon.svg` (Apple's 1024 grid: an 824 body with
a 185.4 corner), with PNG previews. `contact-sheet.svg` puts all five side by
side, with each app icon at 150, 64, 32 and 16 px.

Every file is written by [`generate.py`](generate.py). Change the geometry
there and regenerate rather than editing an SVG or PNG:

```bash
python3 media/logos/generate.py
```

PNGs come from `rsvg-convert` when it is installed, otherwise from headless
Google Chrome.
