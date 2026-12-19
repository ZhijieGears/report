# Writes tests/sources/harfbuzz/bundled.json: how HarfBuzz (uharfbuzz) shapes each text of texts.json in the Gear's
# fonts at their units per em, direction and script guessed from the text: per glyph its index, cluster (an index
# into the text's code points), advance and offsets. Run bundled.sh.
import json
import sys

import uharfbuzz as hb

fonts, texts = sys.argv[1], json.load(open(sys.argv[2]))["texts"]
entries = []
for t in texts:
    blob = hb.Blob.from_file_path(fonts + "/" + t["font"])
    font = hb.Font(hb.Face(blob))
    buf = hb.Buffer()
    buf.add_str(t["text"])
    buf.guess_segment_properties()
    buf.language = t["language"]
    hb.shape(font, buf)
    glyphs = [[i.codepoint, i.cluster, p.x_advance, p.x_offset, p.y_offset] for i, p in zip(buf.glyph_infos, buf.glyph_positions)]
    entries.append({**t, "direction": buf.direction, "script": buf.script, "glyphs": glyphs})
ref = {"name": "HarfBuzz", "version": hb.version_string(), "runtime": "uharfbuzz " + hb.__version__ + " (CPython " + sys.version.split()[0] + ")", "settings": "hb_shape with default features, buffer properties guessed, the language of each text"}
lines = ",\n".join(json.dumps(e, ensure_ascii=False) for e in entries)
print('{"reference": ' + json.dumps(ref) + ', "entries": [\n' + lines + "\n]}")
