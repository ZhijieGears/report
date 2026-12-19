// Writes tests/sources/icu/numbers.json: what ICU's number formatter (Node.js Intl.NumberFormat) writes for each
// locale, value and option of the cases below (grouping true is the locale's own, useGrouping "auto"); run with node tests/sources/icu/numbers.mjs > tests/sources/icu/numbers.json.
const locales = ["en", "en-US", "en-GB", "en-IN", "de", "de-CH", "de-AT", "fr", "fr-CH", "es", "es-MX", "it", "pt", "pt-BR", "nl", "sv", "nb", "fi", "da", "pl", "cs", "ru", "uk", "tr", "el", "he", "ar", "ar-EG", "ar-SA", "fa", "ur", "hi", "bn", "mr", "th", "zh", "zh-Hant", "ja", "ko", "vi", "id", "ms", "sw", "am", "my", "ne", "ta"];
const values = ["0", "1", "-1", "12", "1234", "1234.5", "-1234.5", "12345.678", "1234567.891", "-9876543.21", "0.005", "0.125", "1000000", "999.995"];
const options = [
  {style: "number", decimals: null, grouping: true},
  {style: "number", decimals: 2, grouping: true},
  {style: "number", decimals: 0, grouping: false},
  {style: "percent", decimals: 1, grouping: true},
  {style: "currency", currency: "USD", decimals: null, grouping: true},
  {style: "currency", currency: "EUR", decimals: null, grouping: true},
  {style: "currency", currency: "JPY", decimals: null, grouping: true},
  {style: "currency", currency: "CNY", decimals: null, grouping: true},
  {style: "currency", currency: "BHD", decimals: null, grouping: true},
];
const decimalsOf = (v) => (v.includes(".") ? v.split(".")[1].length : 0);
const entries = [];
for (const locale of locales) {
  for (const o of options) {
    for (const value of values) {
      const opts = {style: o.style === "number" ? "decimal" : o.style, useGrouping: o.grouping ? "auto" : false, roundingMode: "halfEven"};
      if (o.currency) opts.currency = o.currency;
      let d = o.decimals;
      if (d === null && o.style === "number") d = decimalsOf(value);
      if (d !== null) {
        opts.minimumFractionDigits = d;
        opts.maximumFractionDigits = d;
      }
      entries.push({locale, value, ...o, text: new Intl.NumberFormat(locale, opts).format(value)});
    }
  }
}
const out = {reference: {name: "ICU", version: process.versions.icu, runtime: `Node.js ${process.versions.node}`, settings: `Intl.NumberFormat, roundingMode halfEven, CLDR ${process.versions.cldr}`}, entries};
console.log(`{"reference": ${JSON.stringify(out.reference)}, "entries": [\n${entries.map((e) => JSON.stringify(e)).join(",\n")}\n]}`);
