#!/usr/bin/env python3
# /// script
# dependencies = ["fonttools>=4.54"]
# ///
"""Builds the game's own pixel fonts from the glyph grids beside this script.

    uv run tools/pixelfont/build.py          (or any Python with fontTools)

Every *.txt here is one font: `family:`, `file:` (the TTF, from the repository
root) and `gap:` (columns from a glyph to the next one), then one block per
printable ASCII character:

    =<char> <rows below the baseline> [this glyph's own gap]
    @<rows the glyph is lifted above the baseline>      (optional)
    .##.                                                (top row first)

The space is =SPACE. The TTF is drawn on a 16 px em, so config.yaml lists it
with size_px: 16, in display.fonts or, for a small cut, display.small_fonts.
"""
import sys
from pathlib import Path

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.ttGlyphPen import TTGlyphPen

ROOT = Path(__file__).resolve().parents[2]
EM = 16      # pixels, one interface text line (uiTextCharHeight)
UNIT = 64    # font units per pixel
CHARS = [chr(c) for c in range(ord(" "), ord("~") + 1)]


def fail(path, line, text):
    sys.exit(f"{path}:{line}: {text}")


def load(path):
    """Returns the header fields and {char: (pixels, advance)}; pixels are
    (column, row) cells with row 0 standing on the baseline."""
    head, blocks = {}, {}
    block, gap = None, None
    for n, line in enumerate(path.read_text(encoding="ascii").splitlines(), 1):
        if line.startswith("=") and " " in line:
            name, *nums = line[1:].split(" ")
            char = " " if name == "SPACE" else name
            if char not in CHARS or char in blocks:
                fail(path, n, f"unknown or repeated character {name!r}")
            nums = [int(v) for v in nums]
            block = {"line": n, "below": nums[0], "gap": nums[1] if len(nums) > 1 else gap, "lift": 0, "rows": []}
            blocks[char] = block
        elif block is None:
            if line:
                key, _, value = line.partition(": ")
                head[key] = value
                if key == "gap":
                    if not value.isdigit():
                        fail(path, n, "gap is a whole number of columns")
                    gap = int(value)
        elif line.startswith("@"):
            block["lift"] = int(line[1:])
        elif line:
            if set(line) - set(".#") or block["rows"] and len(line) != len(block["rows"][0]):
                fail(path, n, "a row is dots and hashes, as wide as the row above")
            block["rows"].append(line)
    for key in ("family", "file", "gap"):
        if not head.get(key):
            fail(path, 1, f"{key}: is required")
    missing = [c for c in CHARS if c not in blocks]
    if missing:
        fail(path, 1, f"no glyph for {' '.join(missing)}")
    glyphs = {}
    for char, b in blocks.items():
        top = len(b["rows"]) - b["below"] + b["lift"]
        pixels = {(x, top - 1 - y) for y, row in enumerate(b["rows"]) for x, c in enumerate(row) if c == "#"}
        advance = (len(b["rows"][0]) if b["rows"] else 0) + b["gap"]
        if advance <= 0:
            fail(path, b["line"], "the advance must be positive")
        glyphs[char] = pixels, advance
    if len({glyphs[d][1] for d in "0123456789"}) != 1:
        fail(path, 1, "digits must share one advance, or changing numbers shift the text after them")
    return head, glyphs


def outline(pixels):
    """Traces the pixels' boundary, ink on the right of every edge: outer
    contours run clockwise and holes counterclockwise, as TrueType fills."""
    edges = {}
    for x, y in pixels:
        for beside, a, b in (((x, y + 1), (x, y + 1), (x + 1, y + 1)), ((x + 1, y), (x + 1, y + 1), (x + 1, y)),
                             ((x, y - 1), (x + 1, y), (x, y)), ((x - 1, y), (x, y), (x, y + 1))):
            if beside not in pixels:
                edges.setdefault(a, []).append(b)
    pen = TTGlyphPen(None)
    while edges:
        start = at = min(edges)
        heading, corners = None, []
        while True:
            ways = edges[at]
            # Two ways lead on where pixels touch by a corner only: turn right
            # and keep them separate contours.
            to = ways[0]
            if len(ways) > 1 and heading:
                right = (at[0] + heading[1], at[1] - heading[0])
                to = right if right in ways else to
            ways.remove(to)
            if not ways:
                del edges[at]
            step = (to[0] - at[0], to[1] - at[1])
            if step != heading:
                corners.append(at)
            at, heading = to, step
            if at == start:
                break
        pen.moveTo((corners[0][0] * UNIT, corners[0][1] * UNIT))
        for x, y in corners[1:]:
            pen.lineTo((x * UNIT, y * UNIT))
        pen.closePath()
    return pen.glyph()


def build(path):
    head, glyphs = load(path)
    rows = [y for pixels, _ in glyphs.values() for _, y in pixels]
    ascent, descent = max(rows) + 1, -min(rows)
    if ascent + descent > EM:
        fail(path, 1, f"glyphs span {ascent + descent} px, a text line is {EM} px")
    names = {c: f"uni{ord(c):04X}" for c in CHARS}
    drawn = {names[c]: outline(glyphs[c][0]) for c in CHARS}
    drawn[".notdef"] = drawn[names["?"]]
    metrics = {names[c]: (glyphs[c][1] * UNIT, min((x for x, _ in glyphs[c][0]), default=0) * UNIT) for c in CHARS}
    metrics[".notdef"] = metrics[names["?"]]

    fb = FontBuilder(EM * UNIT, isTTF=True)
    fb.font.recalcTimestamp = False  # the same grid builds the same bytes
    fb.setupGlyphOrder([".notdef", *names.values()])
    fb.setupCharacterMap({ord(c): name for c, name in names.items()})
    fb.setupGlyf(drawn)
    fb.setupHorizontalMetrics(metrics)
    fb.setupHorizontalHeader(ascent=ascent * UNIT, descent=-descent * UNIT)
    family = head["family"]
    fb.setupNameTable({"familyName": family, "styleName": "Regular", "uniqueFontIdentifier": f"{family} 1.0",
                       "fullName": family, "version": "Version 1.0", "psName": family.replace(" ", ""),
                       "description": "Pixel font drawn for Rays and Magic on a 16 px grid."})
    fb.setupOS2(sTypoAscender=ascent * UNIT, sTypoDescender=-descent * UNIT, usWinAscent=ascent * UNIT,
                usWinDescent=descent * UNIT)
    fb.setupPost()
    fb.updateHead(created=0, modified=0)
    out = ROOT / head["file"]
    out.parent.mkdir(parents=True, exist_ok=True)
    fb.save(out)
    print(f"{head['file']}: {len(CHARS)} glyphs, {ascent}+{descent} px")


if __name__ == "__main__":
    for source in sorted(Path(__file__).resolve().parent.glob("*.txt")):
        build(source)
