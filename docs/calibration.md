# Map calibration

Replay positions are world metres. To draw them on a map, each floor plan image needs a transform from world
`(x, y)` to image pixels, and each floor needs a `z` range that says which samples belong to it.
[`maps/calibration.json`](../maps/calibration.json) holds both for every calibrated map. The 2D viewer uses it, and the
melee target search reads it when `R6_MAP_CALIBRATION` points at it ([Melee](format/melee.md#what-a-swing-hit)).

## File format

```json
{
  "_about": {
    "imageBase": "https://raw.githubusercontent.com/nicktstewart/siegemaps/main/",
    "...": "description, formula, floorSelection"
  },
  "maps": {
    "ChaletY10": {
      "floors": [
        { "name": "B",  "file": "assets/map-sources/chalet/b1.jpg", "z": [null, -1.5],
          "matrix": [[63.0, 0], [0, -63.0]], "offset": [2347.9, 1744.0] },
        { "name": "1F", "file": "assets/map-sources/chalet/1f.jpg", "z": [-1.5, 2.5], "...": "..." },
        { "name": "2F", "file": "assets/map-sources/chalet/2f.jpg", "z": [2.5, null], "...": "..." }
      ]
    }
  }
}
```

| Field | Meaning |
| --- | --- |
| map key | the parser's map name ([Map IDs](format/header.md#map-ids)), e.g. `ChaletY10`, `KanalY11` |
| `name` | floor label shown in the viewer (`B`, `1F`, `2F`, `B2`, `Roof`, …) |
| `file` | the floor plan, relative to `imageBase` |
| `z` | `[lo, hi)`: a sample belongs to this floor when `lo ≤ z < hi`; `null` is an open end |
| `matrix` | 2 × 2 world-to-pixel matrix |
| `offset` | pixel offset |

The transform:

```text
px = matrix[0][0]*x + matrix[0][1]*y + offset[0]
py = matrix[1][0]*x + matrix[1][1]*y + offset[1]
```

i.e. `px = M·(x, y) + offset`. The pixel origin is the image's top-left with y down. World +x is east and world +y
is north, so on every map calibrated so far the matrix is `[[s, 0], [0, −s]]`: a y flip, no rotation or mirror. The
calibration tool calls this orientation `flipY`. A matrix may scale x and y differently; all current entries use one
scale per floor.

In the viewer, a sample whose `z` falls in no floor's range is drawn on the first floor.

## Floor plans

The images are not in this repository. `imageBase` points at the
[nicktstewart/siegemaps](https://github.com/nicktstewart/siegemaps) repository, whose `assets/map-sources/<map>/`
folders hold one image per floor (`b1.jpg`, `1f.jpg`, `2f.jpg`, …), based on Sternab's map collection. Some floor
plans were redrawn or resampled there so that a map's floors share one frame.

Two kinds of floor-plan sets exist:

- **Aligned sets.** All floors share one canvas and scale, so every floor has the same matrix and offset (Chalet,
  Bank, Border, Clubhouse, Fortress, Kafe, Kanal, Lair, Nighthaven Labs).
- **Per-floor sets.** The floors are drawn on different canvases: they share the scale but need their own offset
  (Consulate, Oregon, Coastline, Outback, Calypso Casino), and Villa's basement also has its own scale.

Calibrated maps: Bank, Border, Calypso Casino, Chalet, Clubhouse, Coastline, Consulate, Fortress, Kafe Dostoyevsky,
Kanal, Lair, Nighthaven Labs, Oregon (Tier 3 is drawn on the top floor), Outback and Villa.

### Floor boundaries

Floors are told apart only by `z`. Feet heights cluster at each floor's level, with gaps between floors (stairs
and ramps fill some of the gap). The boundaries go in those gaps: for example Chalet B / 1F at −1.5 and 1F / 2F at
2.5, Villa 8.0 and 12.3, Fortress 24.75. Maps sit at very different absolute heights (Nighthaven Labs floors are
around 30 m), so the ranges are per map.

## Maps without a calibration

Rounds on a map without an entry still open in the viewer. It draws all floors on one plain grid with 5 m cells
(20 px per metre), sized to the players' positions with a 30 m margin, and says that there is no floor plan yet.

## The calibration tool

[`viewer/calibrate.html`](../viewer/calibrate.html) draws round exports' movement over each floor plan and lets you
move either layer into place by hand. Serve the repository over HTTP (for example `python -m http.server`) and open
`/viewer/calibrate.html`, optionally with `?map=<name>`.

### Loading data

- The page loads `maps/calibration.json` (from the checkout, next to the page, or from GitHub).
- Drop round exports onto the page to add samples: `r6-dissect -m round.rec -o round.json`. Several rounds of the
  same map add up. The map picker lists maps with samples first.
- Floor plans load from `imageBase`.
- A map with no entry starts from a default: one `1F` image (or the floors listed in the page for maps being added),
  `flipY`, 60 px/m. The floors' z boundaries are then guessed from the biggest gaps (over 0.8 m) in the samples' z
  values.

### Controls

| Input | Action |
| --- | --- |
| left-drag, **Walk** mode | moves the movement samples over the image (changes the offset) |
| left-drag, **Map** mode | moves the image under the samples (the same offset change, seen from the image) |
| right-drag, or Space + drag | pans the view |
| wheel | zooms the view around the cursor |
| arrow keys | nudge the offset 0.5 px (Shift: 5 px) |
| `[` / `]` | scale −0.1 / +0.1 px per metre (Shift: 1), keeping the point under the screen centre fixed |
| `1`–`9` | pick a floor |

The side panel edits the current floor:

- **Orientation**: `flipY` (the Siege default), `identity`, `flipX`, `rot180`, and four axis-swapping variants.
- **Scale x / y**, locked together by default.
- **Offset x / y**.
- **z from / to**: the floor's range; empty is open.
- **Linked floors**: "scale changes apply to every floor" (on by default) and "offset changes apply to every floor"
  (off by default). Turn the offset link on for aligned floor-plan sets, off for per-floor sets.
- **Reset map to calibration.json** discards local edits.

The **Fit** section shows how many samples fall on the current floor and the share that lands on a wall (image
pixels darker than 110 of 255) or off the image. Lower is better, but players hug walls, so judge by eye. You can show
only defenders or attackers, fade the image, change the dot size, show other floors' samples in grey, and join
samples into paths.

### Saving

Edits are saved in the browser as you go. The **Result** box shows the map's entry. **Copy entry** copies it for
pasting into `maps/calibration.json`; **Download calibration.json** downloads the whole file with this map merged
in. Matrices are written to 3 decimals and offsets to 1.

## Collecting calibration data

Pro rounds give plenty of samples, but a map that is new or out of the competitive pool needs its own. The fastest
source is a solo custom game:

1. Start a custom game on the map and record it.
2. Walk indoors on every floor. Hug the outer walls, walk through doorways, and take every staircase up and down.
3. Export the round with `-m` and drop it on the calibration page.

Walls give the alignment: a path along an outer wall must follow the drawn wall, and a path through a doorway must
pass through the drawn opening. Staircases tie floors together: the turns of a stair loop must land on the drawn
flights of both floors, and they show the z gap that separates the floors.

A good fit puts samples inside rooms, through doors and windows, and on stairs on every floor. Interior walls can be
destroyed mid-round in real matches, so tracks crossing an interior wall are not always an error.

## Map orientation and scale notes

- Every Siege map so far uses the `flipY` orientation: world +x to the right of the image, world +y up.
- Scales differ between maps (47.5–89 px/m in the current file) because each map's drawings have their own scale.
  Scale bars printed on the drawings are not always right.
- An unconstrained fit tends to prefer scales that are too small (more samples land inside a smaller building).
  Check the scale against walls with traffic on both sides and against stair loops.
