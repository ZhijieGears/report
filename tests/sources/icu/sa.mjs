// Writes tests/sources/icu/sa.json: the word boundaries ICU4C's dictionary break iterator (Node.js Intl.Segmenter,
// granularity word) finds inside runs of Thai, Lao, Khmer and Myanmar letters and marks (UAX #14 class SA, whose
// line breaks are its word boundaries) in the Universal Declaration of Human Rights in those languages
// (tests/sources/icu/udhr, the "UDHR in XML" project's plain texts, http://efele.net/udhr); run with
// node tests/sources/icu/sa.mjs > tests/sources/icu/sa.json.
import {readFileSync} from "node:fs";
import {gunzipSync} from "node:zlib";

const sa = /[\p{sc=Thai}\p{sc=Lao}\p{sc=Khmer}\p{sc=Myanmar}]/u;
const isSA = (c) => sa.test(c) && /[\p{L}\p{M}]/u.test(c);
const out = {icu: process.versions.icu, unicode: process.versions.unicode, paragraphs: []};
for (const [lang, file] of [["th", "tha"], ["lo", "lao"], ["km", "khm"], ["my", "mya"]]) {
  const text = gunzipSync(readFileSync(new URL(`udhr/udhr_${file}.txt.gz`, import.meta.url))).toString("utf8");
  const body = text.split("-----")[1];
  const seg = new Intl.Segmenter(lang, {granularity: "word"});
  for (const line of body.split("\n")) {
    const p = line.trim();
    if (![...p].some(isSA)) continue;
    const cps = [...p];
    // Code point index of each UTF-16 offset (ECMAScript 2025 strings are UTF-16).
    const at = new Map();
    let u = 0;
    cps.forEach((c, i) => {
      at.set(u, i);
      u += c.length;
    });
    const breaks = [];
    for (const s of seg.segment(p)) {
      const i = at.get(s.index);
      if (i > 0 && isSA(cps[i - 1]) && isSA(cps[i])) breaks.push(i);
    }
    out.paragraphs.push({lang, text: p, breaks});
  }
}
console.log(JSON.stringify(out, null, 1));
