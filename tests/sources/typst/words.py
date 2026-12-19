# Reads pdftotext -bbox output (XHTML) on stdin and writes tests/sources/typst/grouped.json: the reference header and
# every word of every page with its box in points from the top left corner.
import json
import sys
import xml.etree.ElementTree as ET

ns = "{http://www.w3.org/1999/xhtml}"
root = ET.fromstring(sys.stdin.read())
pages = []
for page in root.iter(ns + "page"):
    words = []
    for w in page.iter(ns + "word"):
        words.append({"text": w.text, "box": [round(float(w.get(k)), 2) for k in ("xMin", "yMin", "xMax", "yMax")]})
    pages.append(words)
ref = {"name": "Typst", "version": "0.15.1", "runtime": sys.argv[1], "settings": "typst compile --ignore-system-fonts --font-path (the Gear's fonts) grouped.typ; words read back with " + sys.argv[2]}
body = ",\n".join("[\n" + ",\n".join(json.dumps(w, ensure_ascii=False) for w in p) + "\n]" for p in pages)
print('{"reference": ' + json.dumps(ref) + ', "pages": [\n' + body + "\n]}")
