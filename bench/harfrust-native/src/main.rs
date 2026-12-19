// The native measurement of harfrust 0.16.2 for the part shaping (devkit README, bench/native.yaml): each text of
// tests/sources/harfbuzz/bundled.json shaped in the Gear's font it names at the font's units per em, direction and
// script guessed, the text's language, and checked against HarfBuzz 15.0.0's glyphs there (index, cluster, advance,
// offsets), timed in process with a counting allocator. Prints `value <ns/value> <cpu-ns/value> <B/value>` per
// sample, `mem <bytes>` when GEARBENCH_MEM=1, and `cases <passed>/<total>`.
use std::alloc::{GlobalAlloc, Layout, System};
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::time::Instant;

use harfrust::{Buffer, Font, Language, ShapeOptions, ShaperFont};

struct Counting;

static ALLOCATED: AtomicU64 = AtomicU64::new(0);
static LIVE: AtomicI64 = AtomicI64::new(0);

unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, l: Layout) -> *mut u8 {
        ALLOCATED.fetch_add(l.size() as u64, Ordering::Relaxed);
        LIVE.fetch_add(l.size() as i64, Ordering::Relaxed);
        unsafe { System.alloc(l) }
    }
    unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
        LIVE.fetch_sub(l.size() as i64, Ordering::Relaxed);
        unsafe { System.dealloc(p, l) }
    }
}

#[global_allocator]
static GLOBAL: Counting = Counting;

fn cpu_ns() -> u64 {
    let mut ru: libc::rusage = unsafe { std::mem::zeroed() };
    unsafe { libc::getrusage(libc::RUSAGE_SELF, &mut ru) };
    let t = |tv: libc::timeval| tv.tv_sec as u64 * 1_000_000_000 + tv.tv_usec as u64 * 1000;
    t(ru.ru_utime) + t(ru.ru_stime)
}

struct Case {
    font: usize,
    text: String,
    language: Language,
    want: Vec<[i64; 5]>,
}

fn shape(font: &ShaperFont, c: &Case, buf: &mut Option<Buffer>) -> Vec<[i64; 5]> {
    let mut b = buf.take().unwrap_or_default();
    b.clear();
    b.push_str(&c.text);
    b.guess_segment_properties();
    b.set_language(Some(c.language.clone()));
    harfrust::shape(font, &mut b, ShapeOptions::default()).unwrap();
    let out = b
        .glyph_infos()
        .iter()
        .zip(b.glyph_positions())
        .map(|(i, p)| [i.glyph_id as i64, i.cluster as i64, p.x_advance as i64, p.x_offset as i64, p.y_offset as i64])
        .collect();
    *buf = Some(b);
    out
}

fn main() {
    let dir = std::env::var("FONTS").expect("FONTS: the directory of the Gear's fonts (run.sh)");
    let refs: serde_json::Value = serde_json::from_str(&std::fs::read_to_string("../../tests/sources/harfbuzz/bundled.json").unwrap()).unwrap();
    let before = LIVE.load(Ordering::Relaxed);
    let mut names: Vec<String> = Vec::new();
    let mut fonts: Vec<Font> = Vec::new();
    let mut cases = Vec::new();
    for e in refs["entries"].as_array().unwrap() {
        let name = e["font"].as_str().unwrap().to_string();
        let font = match names.iter().position(|n| *n == name) {
            Some(i) => i,
            None => {
                fonts.push(Font::new(std::fs::read(format!("{dir}/{name}")).unwrap(), 0).expect("a font"));
                names.push(name);
                fonts.len() - 1
            }
        };
        let want = e["glyphs"].as_array().unwrap().iter().map(|g| {
            let g = g.as_array().unwrap();
            [0, 1, 2, 3, 4].map(|i| g[i].as_i64().unwrap())
        });
        cases.push(Case {
            font,
            text: e["text"].as_str().unwrap().to_string(),
            language: e["language"].as_str().unwrap().parse().unwrap(),
            want: want.collect(),
        });
    }
    let shapers: Vec<ShaperFont> = fonts.iter().map(ShaperFont::new).collect();
    let mut buf = None;
    // harfrust's clusters are UTF-8 byte offsets (Buffer::push_str), HarfBuzz's in the reference code point indices
    // (uharfbuzz 0.57.0 Buffer.add_str): compared after mapping, outside the timing.
    let passed = cases
        .iter()
        .filter(|c| {
            let chars: Vec<usize> = c.text.char_indices().map(|(b, _)| b).collect();
            let mut g = shape(&shapers[c.font], c, &mut buf);
            for x in &mut g {
                x[1] = chars.iter().position(|&b| b as i64 == x[1]).map_or(-1, |i| i as i64);
            }
            g == c.want
        })
        .count();
    let count: usize = std::env::var("GEARBENCH_COUNT").ok().and_then(|v| v.parse().ok()).unwrap_or(5);
    if std::env::var("GEARBENCH_MEM").as_deref() == Ok("1") {
        for _ in 0..3 {
            for c in &cases {
                std::hint::black_box(shape(&shapers[c.font], c, &mut buf));
            }
        }
        println!("mem {}", LIVE.load(Ordering::Relaxed) - before);
    }
    let n = cases.len() as u64;
    let reps: u64 = 200;
    for _ in 0..count {
        let a0 = ALLOCATED.load(Ordering::Relaxed);
        let c0 = cpu_ns();
        let t0 = Instant::now();
        for _ in 0..reps {
            for c in &cases {
                std::hint::black_box(shape(&shapers[c.font], c, &mut buf));
            }
        }
        let ns = t0.elapsed().as_nanos() as u64;
        let cpu = cpu_ns() - c0;
        let b = ALLOCATED.load(Ordering::Relaxed) - a0;
        println!("value {} {} {}", ns / (reps * n), cpu / (reps * n), b / (reps * n));
    }
    println!("cases {}/{}", passed, cases.len());
}
