// The native measurement of icu_segmenter 2.4.0 for the part lines (devkit README, bench/native.yaml): the line break
// opportunities of each paragraph of tests/sources/icu/sa.json that has ICU4C 78.3 word boundaries inside its SA
// runs, by ICU4X's line segmenter with its dictionaries (UAX #14, Unicode 18.0), checked as bench/compare/shaping.go
// linesAgree checks the Go candidates: at least 90% of the breaks between two Thai, Lao, Khmer or Myanmar characters
// on either side found by the other. Timed in process with a counting allocator. Prints `value <ns/value>
// <cpu-ns/value> <B/value>` per sample, `mem <bytes>` when GEARBENCH_MEM=1, and `cases <passed>/<total>`.
use std::alloc::{GlobalAlloc, Layout, System};
use std::collections::HashSet;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::time::Instant;

use icu_segmenter::LineSegmenter;
use icu_segmenter::options::LineBreakOptions;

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

/// The letters and marks of Thai, Lao, Khmer and Myanmar (Unicode 18.0), as bench/compare isSA.
fn is_sa(c: char) -> bool {
    use icu_properties::props::{GeneralCategory as G, Script as S};
    use icu_properties::CodePointMapData;
    let sc = CodePointMapData::<S>::new().get(c);
    let gc = CodePointMapData::<G>::new().get(c);
    matches!(sc, S::Thai | S::Lao | S::Khmer | S::Myanmar)
        && matches!(gc, G::UppercaseLetter | G::LowercaseLetter | G::TitlecaseLetter | G::ModifierLetter | G::OtherLetter | G::NonspacingMark | G::SpacingMark | G::EnclosingMark)
}

struct Case {
    text: String,
    chars: Vec<char>,
    want: HashSet<usize>,
}

/// The break opportunities as code point indices.
fn breaks(seg: &icu_segmenter::LineSegmenterBorrowed<'static>, text: &str) -> Vec<usize> {
    let mut out = Vec::new();
    let mut i = 0;
    let mut last = 0;
    for b in seg.segment_str(text) {
        i += text[last..b].chars().count();
        last = b;
        if b != 0 {
            out.push(i);
        }
    }
    out
}

fn agrees(c: &Case, got: &[usize]) -> bool {
    let (mut both, mut found) = (0, 0);
    for &i in got {
        if i > 0 && i < c.chars.len() && is_sa(c.chars[i - 1]) && is_sa(c.chars[i]) {
            found += 1;
            if c.want.contains(&i) {
                both += 1;
            }
        }
    }
    both * 10 >= found * 9 && both * 10 >= c.want.len() * 9
}

fn main() {
    let refs: serde_json::Value = serde_json::from_str(&std::fs::read_to_string("../../tests/sources/icu/sa.json").unwrap()).unwrap();
    let before = LIVE.load(Ordering::Relaxed);
    let cases: Vec<Case> = refs["paragraphs"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|p| !p["breaks"].as_array().unwrap().is_empty())
        .map(|p| {
            let text = p["text"].as_str().unwrap().to_string();
            Case {
                chars: text.chars().collect(),
                want: p["breaks"].as_array().unwrap().iter().map(|b| b.as_u64().unwrap() as usize).collect(),
                text,
            }
        })
        .collect();
    let seg = LineSegmenter::new_dictionary(LineBreakOptions::default());
    let passed = cases.iter().filter(|c| agrees(c, &breaks(&seg, &c.text))).count();
    let count: usize = std::env::var("GEARBENCH_COUNT").ok().and_then(|v| v.parse().ok()).unwrap_or(5);
    if std::env::var("GEARBENCH_MEM").as_deref() == Ok("1") {
        for _ in 0..3 {
            for c in &cases {
                std::hint::black_box(breaks(&seg, &c.text));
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
                std::hint::black_box(breaks(&seg, &c.text));
            }
        }
        let ns = t0.elapsed().as_nanos() as u64;
        let cpu = cpu_ns() - c0;
        let b = ALLOCATED.load(Ordering::Relaxed) - a0;
        println!("value {} {} {}", ns / (reps * n), cpu / (reps * n), b / (reps * n));
    }
    println!("cases {}/{}", passed, cases.len());
}
