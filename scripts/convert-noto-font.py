from pathlib import Path
import sys

from fontTools.fontBuilder import FontBuilder
from fontTools.pens.cu2quPen import Cu2QuPen
from fontTools.pens.ttGlyphPen import TTGlyphPen
from fontTools.ttLib import TTFont

src, dst = map(Path, sys.argv[1:])
font = TTFont(src, recalcTimestamp=False)
glyph_set = font.getGlyphSet()
glyphs = {}
for name in font.getGlyphOrder():
    pen = TTGlyphPen(glyph_set)
    glyph_set[name].draw(Cu2QuPen(pen, 1.0, reverse_direction=True))
    glyphs[name] = pen.glyph()
del font["CFF "]
del font["VORG"]
font.sfntVersion = "\0\1\0\0"
builder = FontBuilder(font=font)
builder.isTTF = True
builder.setupGlyf(glyphs)
builder.setupMaxp()
family = {
    1: "PDF Workbench Sans SC",
    3: "PDF Workbench Sans SC Regular 2.004",
    4: "PDF Workbench Sans SC Regular",
    6: "PDFWorkbenchSansSC-Regular",
    16: "PDF Workbench Sans SC",
}
for record in font["name"].names:
    if record.nameID in family:
        record.string = family[record.nameID]
font.save(dst)
