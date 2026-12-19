// The typesetting engine of the typeset package as a WebAssembly module (wasm32-wasip1): shaping with harfrust 0.16.2
// (the HarfBuzz project's Rust port of HarfBuzz), scripts with icu_properties 2.4.0 and the line breaks of Khmer,
// Lao, Myanmar and Thai with icu_segmenter 2.4.0's dictionaries (ICU4X, Unicode 18.0). A C ABI over
// linear memory: the host writes its input with ts_alloc and reads results from ts_out after each call.
use std::cell::RefCell;

use harfrust::{Buffer, Direction, Feature, Font, Language, Script, ShapeOptions, ShapePlan, ShapePlanKey, ShaperFont, Tag};
use icu_segmenter::options::LineBreakOptions;
use icu_segmenter::LineSegmenter;

struct Loaded {
    font: &'static Font,
    shaper: ShaperFont<'static, 'static>,
    // The shape plans built for the font, one per script, direction, language and features, as HarfBuzz 15.0.0
    // caches them (hb_shape_plan_create_cached): building one took 10 µs of a 18 µs shaping call
    // (bench/results/2026-12-19-fb86b15).
    plans: RefCell<Vec<ShapePlan>>,
}

thread_local! {
    static FONTS: RefCell<Vec<Loaded>> = const { RefCell::new(Vec::new()) };
    static OUT: RefCell<Vec<i32>> = const { RefCell::new(Vec::new()) };
}

#[unsafe(no_mangle)]
pub extern "C" fn ts_alloc(len: usize) -> *mut u8 {
    let mut v = Vec::<u8>::with_capacity(len.max(1));
    let p = v.as_mut_ptr();
    std::mem::forget(v);
    p
}

/// # Safety
/// p and len are a block ts_alloc gave.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn ts_free(p: *mut u8, len: usize) {
    drop(unsafe { Vec::from_raw_parts(p, 0, len.max(1)) });
}

/// The results of the last call, as 32-bit integers.
#[unsafe(no_mangle)]
pub extern "C" fn ts_out() -> *const i32 {
    OUT.with(|o| o.borrow().as_ptr())
}

/// Takes a font file (the block stays the module's) and gives its number, or -1.
///
/// # Safety
/// p and len are a block ts_alloc gave, holding the font (Rust 1.99.1: the caller's contract of an unsafe fn).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn ts_font(p: *mut u8, len: usize) -> i32 {
    let data: Vec<u8> = unsafe { Vec::from_raw_parts(p, len, len.max(1)) };
    let Some(font) = Font::new(data, 0) else { return -1 };
    let font: &'static Font = Box::leak(Box::new(font));
    FONTS.with(|f| {
        let mut f = f.borrow_mut();
        f.push(Loaded { font, shaper: ShaperFont::new(font), plans: RefCell::new(Vec::new()) });
        f.len() as i32 - 1
    })
}

fn codepoints(p: *const u32, n: usize) -> &'static [u32] {
    if n == 0 { &[] } else { unsafe { std::slice::from_raw_parts(p, n) } }
}

/// Shapes text[from..to] of a paragraph's code points in a font, the rest of the paragraph as context. dir: 1
/// left to right, 2 right to left, 0 guessed; script an ISO 15924 tag (0 guessed); lang a BCP 47 tag; features
/// HarfBuzz's feature strings, comma-separated; scale 0 for units per em. Gives the number of glyphs, written to
/// ts_out five integers each: glyph, cluster (an index into text), x advance, x offset, y offset; -1 on error.
///
/// # Safety
/// The pointers are blocks ts_alloc gave with the lengths given (Rust 1.99.1: the caller's contract of an unsafe fn).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn ts_shape(
    font: i32, text: *const u32, n: usize, from: usize, to: usize, dir: i32, script: u32,
    lang: *const u8, lang_len: usize, feats: *const u8, feats_len: usize, scale: i32, flags: u32,
) -> i32 {
    let text = codepoints(text, n);
    if from > to || to > text.len() {
        return -1;
    }
    let lang = if lang_len == 0 { "" } else { std::str::from_utf8(unsafe { std::slice::from_raw_parts(lang, lang_len) }).unwrap_or("") };
    let feats = if feats_len == 0 { "" } else { std::str::from_utf8(unsafe { std::slice::from_raw_parts(feats, feats_len) }).unwrap_or("") };
    let features: Vec<Feature> = feats.split(',').filter(|s| !s.is_empty()).filter_map(|s| s.parse().ok()).collect();
    FONTS.with(|fonts| {
        let fonts = fonts.borrow();
        let Some(loaded) = fonts.get(font as usize) else { return -1 };
        let mut buf = Buffer::new();
        let mut pre: Vec<u32> = text[..from].iter().rev().take(5).copied().collect();
        pre.reverse();
        buf.set_pre_context_codepoints(&pre);
        buf.push_codepoints(&text[from..to]);
        buf.set_post_context_codepoints(&text[to..(to + 5).min(text.len())]);
        match dir {
            1 => buf.set_direction(Direction::LeftToRight),
            2 => buf.set_direction(Direction::RightToLeft),
            _ => {}
        }
        if script != 0 {
            buf.set_script(Script::from_iso15924_tag(Tag::from_u32(script)));
        }
        if !lang.is_empty() {
            buf.set_language(lang.parse::<Language>().ok());
        }
        if flags & 1 != 0 {
            buf.set_flags(harfrust::BufferFlags::REMOVE_DEFAULT_IGNORABLES);
        }
        buf.guess_segment_properties();
        // A scale other than units per em needs a copy of the shaper (harfrust 0.16.2 ShaperFont::set_scale); the usual
        // call shapes with the font's own.
        let scaled;
        let shaper = if scale > 0 {
            let mut s = loaded.shaper.clone();
            s.set_scale(scale);
            scaled = s;
            &scaled
        } else {
            &loaded.shaper
        };
        let key = ShapePlanKey::new(loaded.font, buf.script(), buf.direction()).language(buf.language()).features(&features);
        let mut plans = loaded.plans.borrow_mut();
        let i = match plans.iter().position(|p| key.matches(p)) {
            Some(i) => i,
            None => {
                plans.push(ShapePlan::new(loaded.font, buf.direction(), buf.script(), buf.language(), &features));
                plans.len() - 1
            }
        };
        let ok = harfrust::shape(shaper, &mut buf, ShapeOptions::default().features(&features).plan(Some(&plans[i]))).is_ok();
        let n = OUT.with(|o| {
            let mut o = o.borrow_mut();
            o.clear();
            for (i, p) in buf.glyph_infos().iter().zip(buf.glyph_positions()) {
                o.extend_from_slice(&[i.glyph_id as i32, i.cluster as i32 + from as i32, p.x_advance, p.x_offset, p.y_offset]);
            }
            (o.len() / 5) as i32
        });
        if ok { n } else { -1 }
    })
}

/// The line break opportunities of a text by ICU4X's rules and, in runs of Khmer, Lao, Myanmar or Thai (UAX 14 class
/// SA, Unicode 18.0), its dictionaries, as indices of the code points a line may start at, written to ts_out; their number.
///
/// # Safety
/// text is a block ts_alloc gave with n code points (Rust 1.99.1: the caller's contract of an unsafe fn).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn ts_breaks(text: *const u32, n: usize) -> i32 {
    let text = codepoints(text, n);
    let s: String = text.iter().map(|&c| char::from_u32(c).unwrap_or('\u{FFFD}')).collect();
    let starts: Vec<usize> = s.char_indices().map(|(b, _)| b).collect();
    let index = |b: usize| starts.partition_point(|&x| x < b);
    let seg = LineSegmenter::new_dictionary(LineBreakOptions::default());
    OUT.with(|o| {
        let mut o = o.borrow_mut();
        o.clear();
        for b in seg.segment_str(&s) {
            if b != 0 {
                o.push(index(b) as i32);
            }
        }
        o.len() as i32
    })
}

/// The script of each code point of text (UAX 24, Unicode 18.0) as its ISO 15924 tag (four ASCII letters, big
/// endian), written to ts_out: Common, Inherited and Unknown take the script before them, or at the start the one
/// after them, as HarfBuzz's itemization expects runs of one script.
///
/// # Safety
/// text is a block ts_alloc gave with n code points (Rust 1.99.1: the caller's contract of an unsafe fn).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn ts_scripts(text: *const u32, n: usize) -> i32 {
    use icu_properties::props::Script as S;
    use icu_properties::{CodePointMapData, PropertyNamesShort};
    let text = codepoints(text, n);
    let map = CodePointMapData::<S>::new();
    let names = PropertyNamesShort::<S>::new();
    let tag = |s: S| -> u32 {
        let name = names.get(s).unwrap_or("Zzzz").as_bytes();
        if name.len() != 4 { return u32::from_be_bytes(*b"Zzzz") }
        u32::from_be_bytes([name[0], name[1], name[2], name[3]])
    };
    OUT.with(|o| {
        let mut o = o.borrow_mut();
        o.clear();
        let mut last: Option<u32> = None;
        for &c in text {
            let s = map.get32(c);
            let weak = s == S::Common || s == S::Inherited || s == S::Unknown;
            if weak {
                o.push(last.map_or(0, |t| t as i32));
            } else {
                let t = tag(s);
                last = Some(t);
                o.push(t as i32);
            }
        }
        let mut next = u32::from_be_bytes(*b"Zyyy") as i32;
        for v in o.iter_mut().rev() {
            if *v == 0 { *v = next } else { next = *v }
        }
        o.len() as i32
    })
}
