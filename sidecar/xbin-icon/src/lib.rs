//! xbin-icon — xbind's tile icon renderer (D368).
//!
//! A tile's `icon.svg` is written by whoever can write the tile: a coding
//! agent, a git import. xbind draws it with resvg compiled to WebAssembly
//! (`wasm32-unknown-unknown`) and run inside xbind by wazero, so a bug in
//! the parser or the rasteriser can only corrupt this module's own linear
//! memory, which xbind throws away after every render.
//!
//! The module imports nothing: no WASI, no clock, no filesystem, no
//! network, no environment. resvg is built without its `text`,
//! `system-fonts`, `raster-images` and `svgz` features, and the parser's
//! image resolvers answer "nothing" for every `<image>` — a data: URI, a
//! path, a URL alike — so nothing outside the SVG's own bytes can be read.
//! `<text>` draws nothing (there are no fonts); a gzip'd file is refused.
//!
//! The ABI (xbind's internal/tileicon is the one caller):
//!
//! - `xbin_icon_alloc(len) -> ptr`: a buffer of `len` bytes for the SVG.
//! - `xbin_icon_render(ptr, len, size) -> (out_ptr << 32) | out_len`: draws
//!   the SVG in that buffer, fitted into a `size`×`size` square (1–1024)
//!   and centred. The answer's first byte is 0 followed by `size*size*4`
//!   bytes of premultiplied RGBA, or 1 followed by an error in UTF-8.
//! - After a trap (Rust aborts on a failed allocation and on a panic):
//!   `xbin_icon_oom() -> 0|1`, whether an allocation failed — the memory
//!   cap was reached — and `xbin_icon_panic() -> (ptr << 32) | len`, the
//!   panic's message (empty when there was none).
//!
//! Pixels, not a PNG: the answer's length is fixed by `size`, so xbind
//! checks it exactly and encodes the PNG itself — a client only ever gets
//! a PNG that xbind's own encoder wrote.

use resvg::{tiny_skia, usvg};
use std::alloc::{GlobalAlloc, Layout, System};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;

/// Set when an allocation failed. Rust then aborts — the module traps —
/// and xbind asks `xbin_icon_oom` whether that was the memory cap.
static OOM: AtomicBool = AtomicBool::new(false);

/// The last panic's message, for `xbin_icon_panic`.
static PANIC: Mutex<String> = Mutex::new(String::new());

/// The system allocator, watched for failures.
struct Watched;

fn noted(p: *mut u8) -> *mut u8 {
    if p.is_null() {
        OOM.store(true, Ordering::Relaxed);
    }
    p
}

// SAFETY: every call is System's own; a null answer is only recorded.
unsafe impl GlobalAlloc for Watched {
    unsafe fn alloc(&self, l: Layout) -> *mut u8 {
        noted(unsafe { System.alloc(l) })
    }
    unsafe fn alloc_zeroed(&self, l: Layout) -> *mut u8 {
        noted(unsafe { System.alloc_zeroed(l) })
    }
    unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
        unsafe { System.dealloc(p, l) }
    }
    unsafe fn realloc(&self, p: *mut u8, l: Layout, n: usize) -> *mut u8 {
        noted(unsafe { System.realloc(p, l, n) })
    }
}

#[global_allocator]
static ALLOC: Watched = Watched;

/// The largest square the renderer draws (xbind asks for at most 512).
pub const MAX_SIZE: u32 = 1024;

/// How deep the SVG's elements may nest. xbind's own check refuses far
/// less (internal/tileicon, the safety profile); this is the parser's own
/// bound, so a deep file can't exhaust the module's stack either way.
pub const MAX_DEPTH: u32 = 256;

/// Draws `svg` into a `size`×`size` premultiplied RGBA buffer: the SVG's
/// own size fitted into the square (aspect kept, centred). No external
/// resource is ever resolved.
pub fn render(svg: &[u8], size: u32) -> Result<Vec<u8>, String> {
    if size == 0 || size > MAX_SIZE {
        return Err(format!("size {size} is outside 1-{MAX_SIZE}"));
    }
    if svg.starts_with(&[0x1f, 0x8b]) {
        return Err("the file is gzip-compressed (an .svgz): save it as plain SVG text".into());
    }
    let text = std::str::from_utf8(svg).map_err(|_| "the file is not UTF-8 text".to_string())?;
    let opt = usvg::Options {
        resources_dir: None,
        max_depth: MAX_DEPTH,
        ..usvg::Options::default()
    };
    let resolvers = usvg::Resolvers {
        image_href: usvg::ImageHrefResolver {
            resolve_data: Box::new(|_, _, _, _| None),
            resolve_string: Box::new(|_, _, _| None),
        },
    };
    let tree = usvg::Tree::from_str(text, &opt, &resolvers).map_err(|e| e.to_string())?;
    let mut pixmap = tiny_skia::Pixmap::new(size, size).ok_or("no memory for the picture")?;
    let ts = tree.size();
    let side = size as f32;
    let scale = (side / ts.width()).min(side / ts.height());
    let (dx, dy) = (
        (side - ts.width() * scale) / 2.0,
        (side - ts.height() * scale) / 2.0,
    );
    let transform = tiny_skia::Transform::from_row(scale, 0.0, 0.0, scale, dx, dy);
    resvg::render(&tree, transform, &mut pixmap.as_mut());
    Ok(pixmap.take())
}

/// A buffer of `len` bytes the caller fills with the SVG. Never freed: the
/// module instance lives for one render.
#[no_mangle]
pub extern "C" fn xbin_icon_alloc(len: u32) -> *mut u8 {
    let b = vec![0u8; len as usize].into_boxed_slice();
    Box::into_raw(b) as *mut u8
}

/// Renders the SVG at `ptr` (`len` bytes, from `xbin_icon_alloc`) at
/// `size`; see the crate's documentation for the answer's layout.
///
/// # Safety
///
/// `ptr` and `len` must be what one `xbin_icon_alloc(len)` returned.
#[no_mangle]
pub unsafe extern "C" fn xbin_icon_render(ptr: *mut u8, len: u32, size: u32) -> u64 {
    std::panic::set_hook(Box::new(|info| {
        let msg = info.payload_as_str().unwrap_or("a panic");
        let at = info
            .location()
            .map(|l| {
                let f: Vec<&str> = l.file().rsplitn(4, '/').collect();
                let short: Vec<&str> = f.iter().take(3).rev().copied().collect();
                format!(" at {}:{}", short.join("/"), l.line())
            })
            .unwrap_or_default();
        if let Ok(mut p) = PANIC.lock() {
            *p = format!("{msg}{at}");
        }
    }));
    // SAFETY: the caller hands back exactly what xbin_icon_alloc(len) made.
    let input: Box<[u8]> =
        unsafe { Box::from_raw(std::ptr::slice_from_raw_parts_mut(ptr, len as usize)) };
    let out = match render(&input, size) {
        Ok(px) => {
            let mut o = Vec::with_capacity(px.len() + 1);
            o.push(0u8);
            o.extend_from_slice(&px);
            o
        }
        Err(e) => {
            let mut o = Vec::with_capacity(e.len() + 1);
            o.push(1u8);
            o.extend_from_slice(e.as_bytes());
            o
        }
    };
    drop(input);
    leak(out)
}

/// 1 when an allocation failed in this instance.
#[no_mangle]
pub extern "C" fn xbin_icon_oom() -> u32 {
    OOM.load(Ordering::Relaxed) as u32
}

/// The last panic's message, as `(ptr << 32) | len` (empty: none).
#[no_mangle]
pub extern "C" fn xbin_icon_panic() -> u64 {
    let msg = PANIC.lock().map(|p| p.clone()).unwrap_or_default();
    leak(msg.into_bytes())
}

/// Hands a buffer to the caller as `(ptr << 32) | len`; the instance's end
/// frees it.
fn leak(v: Vec<u8>) -> u64 {
    let b = v.into_boxed_slice();
    let n = b.len() as u64;
    let p = Box::into_raw(b) as *mut u8 as usize as u64;
    (p << 32) | n
}

#[cfg(test)]
mod tests {
    use super::*;

    fn px(buf: &[u8], size: u32, x: u32, y: u32) -> [u8; 4] {
        let i = ((y * size + x) * 4) as usize;
        [buf[i], buf[i + 1], buf[i + 2], buf[i + 3]]
    }

    #[test]
    fn draws_a_square() {
        let svg = br##"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect x="0" y="0" width="5" height="10" fill="#ff0000"/></svg>"##;
        let out = render(svg, 16).unwrap();
        assert_eq!(out.len(), 16 * 16 * 4);
        assert_eq!(px(&out, 16, 2, 8), [255, 0, 0, 255]);
        assert_eq!(px(&out, 16, 12, 8), [0, 0, 0, 0]);
    }

    #[test]
    fn loads_no_image() {
        // A real PNG beside the test, by path and as a data: URI: neither is drawn.
        let dir = std::env::temp_dir().join(format!("xbin-icon-test-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let red = tiny_skia::Pixmap::from_vec(
            [255u8, 0, 0, 255].repeat(4),
            tiny_skia::IntSize::from_wh(2, 2).unwrap(),
        )
        .unwrap()
        .encode_png()
        .unwrap();
        let file = dir.join("red.png");
        std::fs::write(&file, &red).unwrap();
        let b64 = base64(&red);
        for href in [
            file.to_string_lossy().into_owned(),
            format!("file://{}", file.display()),
            format!("data:image/png;base64,{b64}"),
            "http://127.0.0.1:9/x.png".to_string(),
        ] {
            let svg = format!(
                r#"<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 2 2"><image width="2" height="2" href="{href}"/><image width="2" height="2" xlink:href="{href}"/></svg>"#
            );
            let out = render(svg.as_bytes(), 8).unwrap();
            assert!(out.iter().all(|&b| b == 0), "{href} was drawn");
        }
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn refuses_what_is_not_svg_text() {
        assert!(render(&[0x1f, 0x8b, 8, 0], 16)
            .unwrap_err()
            .contains("gzip"));
        assert!(render(b"<svg \xff>", 16).unwrap_err().contains("UTF-8"));
        assert!(render(b"PNG", 16).is_err());
        assert!(render(b"<svg xmlns='http://www.w3.org/2000/svg'/>", 0).is_err());
        assert!(render(b"<svg xmlns='http://www.w3.org/2000/svg'/>", MAX_SIZE + 1).is_err());
    }

    #[test]
    fn text_draws_nothing() {
        let svg = br#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><text x="0" y="9" font-size="10">W</text></svg>"#;
        assert!(render(svg, 32).unwrap().iter().all(|&b| b == 0));
    }

    fn base64(b: &[u8]) -> String {
        const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
        let mut s = String::new();
        for c in b.chunks(3) {
            let n = (c[0] as u32) << 16
                | (*c.get(1).unwrap_or(&0) as u32) << 8
                | *c.get(2).unwrap_or(&0) as u32;
            for i in 0..4 {
                if i <= c.len() {
                    s.push(T[(n >> (18 - 6 * i) & 63) as usize] as char);
                } else {
                    s.push('=');
                }
            }
        }
        s
    }
}
