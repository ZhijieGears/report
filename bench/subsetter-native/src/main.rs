// The native measurement of subsetter 0.2.6 (typst's subsetter) for the part subset (devkit README,
// bench/native.yaml): each case of bench/cases subset (the file CASES, run.sh) cut from the Gear's font it names, the
// glyphs renumbered in the order given after .notdef (GlyphRemapper), and checked as bench/adapt/seehuhn
// SubsetMatches checks the Go candidates: every glyph asked for has, where the subset put it, its advance width and
// bounding box of the full font (skrifa 0.42.1, the reader subsetter uses). Timed in process with a counting
// allocator. Prints `value <ns/value> <cpu-ns/value> <B/value>` per sample, `mem <bytes>` when GEARBENCH_MEM=1, and
// `cases <passed>/<total>`.
use std::alloc::{GlobalAlloc, Layout, System};
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::time::Instant;

use skrifa::instance::{LocationRef, Size};
use skrifa::{FontRef, GlyphId, MetadataProvider};
use subsetter::GlyphRemapper;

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
    glyphs: Vec<u16>,
}

fn metrics(data: &[u8], g: u16) -> Option<(Option<f32>, Option<skrifa::metrics::BoundingBox>)> {
    let f = FontRef::new(data).ok()?;
    let m = f.glyph_metrics(Size::unscaled(), LocationRef::default());
    Some((m.advance_width(GlyphId::new(g as u32)), m.bounds(GlyphId::new(g as u32))))
}

fn matches(full: &[u8], c: &Case, sub: &[u8], map: &GlyphRemapper) -> bool {
    c.glyphs.iter().all(|&g| {
        let Some(n) = map.get(g) else { return false };
        let (Some(a), Some(b)) = (metrics(full, g), metrics(sub, n)) else { return false };
        a == b
    })
}

fn main() {
    let dir = std::env::var("FONTS").expect("FONTS: the directory of the Gear's fonts (run.sh)");
    let refs: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(std::env::var("CASES").expect("CASES: the cases (run.sh)")).unwrap()).unwrap();
    let before = LIVE.load(Ordering::Relaxed);
    let mut names: Vec<String> = Vec::new();
    let mut fonts: Vec<Vec<u8>> = Vec::new();
    let mut cases = Vec::new();
    for e in refs.as_array().unwrap() {
        let name = e["font"].as_str().unwrap().to_string();
        let font = match names.iter().position(|n| *n == name) {
            Some(i) => i,
            None => {
                fonts.push(std::fs::read(format!("{dir}/{name}")).unwrap());
                names.push(name);
                fonts.len() - 1
            }
        };
        let glyphs = e["glyphs"].as_array().unwrap().iter().map(|g| g.as_u64().unwrap() as u16).collect();
        cases.push(Case { font, glyphs });
    }
    let run = |c: &Case| {
        let map = GlyphRemapper::new_from_glyphs(&c.glyphs);
        let out = subsetter::subset(&fonts[c.font], 0, &map).ok();
        (out, map)
    };
    let passed = cases
        .iter()
        .filter(|c| {
            let (out, map) = run(c);
            out.is_some_and(|s| matches(&fonts[c.font], c, &s, &map))
        })
        .count();
    let count: usize = std::env::var("GEARBENCH_COUNT").ok().and_then(|v| v.parse().ok()).unwrap_or(5);
    if std::env::var("GEARBENCH_MEM").as_deref() == Ok("1") {
        for _ in 0..3 {
            for c in &cases {
                std::hint::black_box(run(c));
            }
        }
        println!("mem {}", LIVE.load(Ordering::Relaxed) - before);
    }
    let n = cases.len() as u64;
    let reps: u64 = 20;
    for _ in 0..count {
        let a0 = ALLOCATED.load(Ordering::Relaxed);
        let c0 = cpu_ns();
        let t0 = Instant::now();
        for _ in 0..reps {
            for c in &cases {
                std::hint::black_box(run(c));
            }
        }
        let ns = t0.elapsed().as_nanos() as u64;
        let cpu = cpu_ns() - c0;
        let b = ALLOCATED.load(Ordering::Relaxed) - a0;
        println!("value {} {} {}", ns / (reps * n), cpu / (reps * n), b / (reps * n));
    }
    println!("cases {}/{}", passed, cases.len());
}
