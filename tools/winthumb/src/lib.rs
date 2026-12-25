mod bc;
pub mod decode;
mod raw;

use std::ffi::{c_void, OsString};
use std::fs::File;
use std::io::{self, BufReader, Read, Seek, SeekFrom};
use std::os::windows::ffi::OsStringExt;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::PathBuf;
use std::ptr;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Mutex;
use std::thread::ThreadId;

use windows::core::{implement, AgileReference, Error, Interface, GUID, HRESULT, PCWSTR};
use windows::Win32::Foundation::{
    BOOL, CLASS_E_CLASSNOTAVAILABLE, CLASS_E_NOAGGREGATION, E_FAIL, E_INVALIDARG, E_POINTER,
    S_FALSE, S_OK,
};
use windows::Win32::Graphics::Gdi::{
    CreateDIBSection, DeleteObject, BITMAPINFO, BITMAPINFOHEADER, BI_RGB, DIB_RGB_COLORS, HBITMAP,
    HDC,
};
use windows::Win32::System::Com::{
    IClassFactory, IClassFactory_Impl, IStream, STREAM_SEEK_CUR, STREAM_SEEK_END, STREAM_SEEK_SET,
};
use windows::Win32::UI::Shell::PropertiesSystem::{
    IInitializeWithFile, IInitializeWithFile_Impl, IInitializeWithStream,
    IInitializeWithStream_Impl,
};
use windows::Win32::UI::Shell::{
    IThumbnailProvider, IThumbnailProvider_Impl, WTSAT_ARGB, WTSAT_RGB, WTSAT_UNKNOWN,
    WTS_ALPHATYPE,
};

/// {7C4A9D21-6E3B-4A8F-9B12-A1C517000001}
pub const CLSID_AICSIY_THUMB_PROVIDER: GUID = GUID::from_u128(0x7c4a9d21_6e3b_4a8f_9b12_a1c517000001);

static ACTIVE_OBJECTS: AtomicUsize = AtomicUsize::new(0);
static SERVER_LOCKS: AtomicUsize = AtomicUsize::new(0);

/// Holds an `IStream` reference without eagerly copying its contents into RAM.
/// Uses `AgileReference<IStream>` when COM apartment marshaling is available, and
/// falls back to a thread-ID-checked STA reference otherwise.
enum StreamRef {
    Agile(AgileReference<IStream>),
    Sta { stream: IStream, owner_tid: ThreadId },
}

// SAFETY: `AgileReference<IStream>` is already `Send + Sync`. For `Sta`, `resolve()` verifies
// the current `ThreadId == owner_tid` before touching the raw COM pointer, and COM guarantees
// Apartment-threaded (`ThreadingModel = Apartment`) instances are initialized, called, and
// released on their owning STA thread.
unsafe impl Send for StreamRef {}

impl StreamRef {
    fn new(stream: &IStream) -> Self {
        match AgileReference::new(stream) {
            Ok(agile) => Self::Agile(agile),
            Err(_) => Self::Sta {
                stream: stream.clone(),
                owner_tid: std::thread::current().id(),
            },
        }
    }

    fn resolve(&self) -> windows::core::Result<IStream> {
        match self {
            Self::Agile(agile) => agile.resolve(),
            Self::Sta { stream, owner_tid } => {
                if std::thread::current().id() == *owner_tid {
                    Ok(stream.clone())
                } else {
                    Err(Error::from_hresult(E_FAIL))
                }
            }
        }
    }
}

enum ThumbSource {
    File(PathBuf),
    Stream(StreamRef),
}

/// On-demand `Read + Seek` adapter over a COM `IStream` (zero eager full-file buffering).
struct ComStreamReader {
    stream: IStream,
}

impl ComStreamReader {
    fn new(stream: IStream) -> io::Result<Self> {
        let mut new_pos = 0u64;
        unsafe { stream.Seek(0, STREAM_SEEK_SET, Some(&mut new_pos)) }
            .map_err(|e| io::Error::other(e.to_string()))?;
        Ok(Self { stream })
    }
}

impl Read for ComStreamReader {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        let to_read = buf.len().min(u32::MAX as usize) as u32;
        let mut read = 0u32;
        let hr = unsafe {
            self.stream
                .Read(buf.as_mut_ptr() as *mut c_void, to_read, Some(&mut read))
        };
        if hr.is_err() {
            return Err(io::Error::other(format!("IStream::Read failed: 0x{:08X}", hr.0)));
        }
        Ok(read as usize)
    }
}

impl Seek for ComStreamReader {
    fn seek(&mut self, pos: SeekFrom) -> io::Result<u64> {
        let (offset, origin) = match pos {
            SeekFrom::Start(n) => {
                let off = i64::try_from(n)
                    .map_err(|_| io::Error::new(io::ErrorKind::InvalidInput, "seek offset overflow"))?;
                (off, STREAM_SEEK_SET)
            }
            SeekFrom::Current(off) => (off, STREAM_SEEK_CUR),
            SeekFrom::End(off) => (off, STREAM_SEEK_END),
        };
        let mut new_pos = 0u64;
        unsafe { self.stream.Seek(offset, origin, Some(&mut new_pos)) }
            .map_err(|e| io::Error::other(e.to_string()))?;
        Ok(new_pos)
    }
}

#[implement(IInitializeWithStream, IInitializeWithFile, IThumbnailProvider)]
struct AicsiyThumbProvider {
    source: Mutex<Option<ThumbSource>>,
}

impl AicsiyThumbProvider {
    fn new() -> Self {
        ACTIVE_OBJECTS.fetch_add(1, Ordering::AcqRel);
        Self {
            source: Mutex::new(None),
        }
    }
}

impl Drop for AicsiyThumbProvider {
    fn drop(&mut self) {
        ACTIVE_OBJECTS.fetch_sub(1, Ordering::AcqRel);
    }
}

impl IInitializeWithStream_Impl for AicsiyThumbProvider_Impl {
    fn Initialize(&self, pstream: Option<&IStream>, _grfmode: u32) -> windows::core::Result<()> {
        let stream = pstream.ok_or_else(|| Error::from_hresult(E_INVALIDARG))?;
        let holder = StreamRef::new(stream);
        let mut guard = self.source.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
        *guard = Some(ThumbSource::Stream(holder));
        Ok(())
    }
}

impl IInitializeWithFile_Impl for AicsiyThumbProvider_Impl {
    fn Initialize(&self, pszfilepath: &PCWSTR, _grfmode: u32) -> windows::core::Result<()> {
        if pszfilepath.is_null() {
            return Err(Error::from_hresult(E_INVALIDARG));
        }
        let wide = unsafe { pszfilepath.as_wide() };
        if wide.is_empty() {
            return Err(Error::from_hresult(E_INVALIDARG));
        }
        let path = PathBuf::from(OsString::from_wide(wide));
        // Validate readability once and drop handle immediately (no file lock & 0 bytes retained).
        let meta = File::open(&path)
            .and_then(|f| f.metadata())
            .map_err(|_| Error::from_hresult(E_FAIL))?;
        if !meta.is_file() {
            return Err(Error::from_hresult(E_FAIL));
        }
        let mut guard = self.source.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
        *guard = Some(ThumbSource::File(path));
        Ok(())
    }
}

impl IThumbnailProvider_Impl for AicsiyThumbProvider_Impl {
    fn GetThumbnail(
        &self,
        cx: u32,
        phbmp: *mut HBITMAP,
        pdwalpha: *mut WTS_ALPHATYPE,
    ) -> windows::core::Result<()> {
        if phbmp.is_null() || pdwalpha.is_null() {
            return Err(Error::from_hresult(E_POINTER));
        }
        unsafe {
            *phbmp = HBITMAP::default();
            *pdwalpha = WTSAT_UNKNOWN;
        }
        let max_side = cx.clamp(16, 1024);

        // Clone only the lightweight source handle (PathBuf or COM IStream ref) and release lock.
        enum ResolvedSource {
            File(PathBuf),
            Stream(IStream),
        }
        let resolved = {
            let guard = self.source.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
            match guard.as_ref() {
                Some(ThumbSource::File(p)) => ResolvedSource::File(p.clone()),
                Some(ThumbSource::Stream(s)) => ResolvedSource::Stream(s.resolve()?),
                None => return Err(Error::from_hresult(E_FAIL)),
            }
        };

        let decoded = catch_unwind(AssertUnwindSafe(move || match resolved {
            ResolvedSource::File(path) => {
                let file = File::open(&path).ok()?;
                decode::decode_thumbnail_file_premul_bgra(file, max_side)
            }
            ResolvedSource::Stream(stream) => {
                let reader = ComStreamReader::new(stream).ok()?;
                let buf_reader = BufReader::with_capacity(64 * 1024, reader);
                decode::decode_thumbnail_reader_premul_bgra(buf_reader, max_side)
            }
        }))
        .map_err(|_| Error::from_hresult(E_FAIL))?
        .ok_or_else(|| Error::from_hresult(E_FAIL))?;

        let (w, h) = (decoded.width, decoded.height);
        if w == 0 || h == 0 || decoded.bgra.len() != (w as usize) * (h as usize) * 4 {
            return Err(Error::from_hresult(E_FAIL));
        }

        let bmi = BITMAPINFO {
            bmiHeader: BITMAPINFOHEADER {
                biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
                biWidth: w as i32,
                biHeight: -(h as i32), // top-down DIB
                biPlanes: 1,
                biBitCount: 32,
                biCompression: BI_RGB.0,
                biSizeImage: 0,
                biXPelsPerMeter: 0,
                biYPelsPerMeter: 0,
                biClrUsed: 0,
                biClrImportant: 0,
            },
            bmiColors: [Default::default()],
        };
        let mut bits: *mut c_void = ptr::null_mut();
        let hbmp = unsafe {
            CreateDIBSection(HDC::default(), &bmi, DIB_RGB_COLORS, &mut bits, None, 0)
        }
        .map_err(|_| Error::from_hresult(E_FAIL))?;
        if bits.is_null() {
            unsafe {
                let _ = DeleteObject(hbmp);
            }
            return Err(Error::from_hresult(E_FAIL));
        }
        unsafe {
            ptr::copy_nonoverlapping(decoded.bgra.as_ptr(), bits as *mut u8, decoded.bgra.len());
            *phbmp = hbmp;
            *pdwalpha = if decoded.opaque { WTSAT_RGB } else { WTSAT_ARGB };
        }
        Ok(())
    }
}

#[implement(IClassFactory)]
struct ThumbClassFactory;

impl ThumbClassFactory {
    fn new() -> Self {
        ACTIVE_OBJECTS.fetch_add(1, Ordering::AcqRel);
        Self
    }
}

impl Drop for ThumbClassFactory {
    fn drop(&mut self) {
        ACTIVE_OBJECTS.fetch_sub(1, Ordering::AcqRel);
    }
}

impl IClassFactory_Impl for ThumbClassFactory_Impl {
    fn CreateInstance(
        &self,
        punkouter: Option<&windows::core::IUnknown>,
        riid: *const GUID,
        ppvobject: *mut *mut c_void,
    ) -> windows::core::Result<()> {
        if ppvobject.is_null() || riid.is_null() {
            return Err(Error::from_hresult(E_POINTER));
        }
        unsafe { *ppvobject = ptr::null_mut() };
        if punkouter.is_some() {
            return Err(Error::from_hresult(CLASS_E_NOAGGREGATION));
        }
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let hr = unsafe { provider.query(riid, ppvobject) };
        if hr.is_ok() {
            Ok(())
        } else {
            Err(Error::from_hresult(hr))
        }
    }

    fn LockServer(&self, flock: BOOL) -> windows::core::Result<()> {
        if flock.as_bool() {
            SERVER_LOCKS.fetch_add(1, Ordering::AcqRel);
        } else {
            let mut cur = SERVER_LOCKS.load(Ordering::Acquire);
            while cur > 0 {
                match SERVER_LOCKS.compare_exchange_weak(
                    cur,
                    cur - 1,
                    Ordering::AcqRel,
                    Ordering::Acquire,
                ) {
                    Ok(_) => break,
                    Err(next) => cur = next,
                }
            }
        }
        Ok(())
    }
}

#[no_mangle]
pub unsafe extern "system" fn DllGetClassObject(
    rclsid: *const GUID,
    riid: *const GUID,
    ppv: *mut *mut c_void,
) -> HRESULT {
    if ppv.is_null() || rclsid.is_null() || riid.is_null() {
        return E_POINTER;
    }
    *ppv = ptr::null_mut();
    if *rclsid != CLSID_AICSIY_THUMB_PROVIDER {
        return CLASS_E_CLASSNOTAVAILABLE;
    }
    let factory: IClassFactory = ThumbClassFactory::new().into();
    factory.query(riid, ppv)
}

#[no_mangle]
pub extern "system" fn DllCanUnloadNow() -> HRESULT {
    if ACTIVE_OBJECTS.load(Ordering::Acquire) == 0 && SERVER_LOCKS.load(Ordering::Acquire) == 0 {
        S_OK
    } else {
        S_FALSE
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;
    use std::os::windows::ffi::OsStrExt;
    use std::path::Path;
    use windows::Win32::Foundation::HGLOBAL;
    use windows::Win32::System::Com::StructuredStorage::CreateStreamOnHGlobal;

    fn wide_null(p: &Path) -> Vec<u16> {
        p.as_os_str().encode_wide().chain(std::iter::once(0)).collect()
    }

    fn make_mem_istream(bytes: &[u8]) -> IStream {
        let stream = unsafe { CreateStreamOnHGlobal(HGLOBAL::default(), true) }
            .expect("CreateStreamOnHGlobal failed");
        let mut written = 0u32;
        let hr = unsafe {
            stream.Write(
                bytes.as_ptr() as *const c_void,
                bytes.len() as u32,
                Some(&mut written),
            )
        };
        assert!(hr.is_ok() && written as usize == bytes.len());
        unsafe { stream.Seek(0, STREAM_SEEK_SET, None) }.unwrap();
        stream
    }

    fn test_init_with_file_sample(rel: &str, expect_opaque: Option<bool>) {
        let sample = Path::new(env!("CARGO_MANIFEST_DIR")).join(rel);
        assert!(sample.exists(), "sample missing: {}", sample.display());
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithFile = provider.cast().expect("IInitializeWithFile QI failed");
        let w = wide_null(&sample);
        unsafe { init.Initialize(PCWSTR(w.as_ptr()), 0) }
            .expect("IInitializeWithFile::Initialize failed");
        let mut hbmp = HBITMAP::default();
        let mut alpha = WTSAT_UNKNOWN;
        unsafe { provider.GetThumbnail(256, &mut hbmp, &mut alpha) }.expect("GetThumbnail failed");
        assert!(!hbmp.is_invalid(), "expected valid HBITMAP for {}", rel);
        if let Some(exp) = expect_opaque {
            assert_eq!(
                alpha,
                if exp { WTSAT_RGB } else { WTSAT_ARGB },
                "unexpected WTS_ALPHATYPE for {}",
                rel
            );
        }
        unsafe {
            let _ = DeleteObject(hbmp);
        }
    }

    #[test]
    fn init_with_file_opaque_and_transparent_alpha_types() {
        // Opaque DDS & JXL & RAW & PSD-with-JPEG-preview -> WTSAT_RGB
        test_init_with_file_sample("../../testdata/samples/14_beach_mountain.dds", Some(true));
        test_init_with_file_sample("../../testdata/samples/12_forest_clearing_aerial.jxl", Some(true));
        test_init_with_file_sample("../../testdata/samples/20_canon_eos_1000d.cr2", Some(true));
        test_init_with_file_sample("../../testdata/compat/01_layered_rgba.psd", Some(true));
        // Transparent SVG -> WTSAT_ARGB
        test_init_with_file_sample("../../testdata/samples/06_bird_wing_skeleton.svg", Some(false));

        // Transparent QOI via IInitializeWithStream -> WTSAT_ARGB
        let mut rgba = image::RgbaImage::new(16, 16);
        for (x, _y, px) in rgba.enumerate_pixels_mut() {
            *px = if x < 8 { image::Rgba([255, 0, 0, 255]) } else { image::Rgba([0, 0, 0, 0]) };
        }
        let mut qoi_buf = std::io::Cursor::new(Vec::new());
        rgba.write_to(&mut qoi_buf, image::ImageFormat::Qoi).unwrap();
        let stream = make_mem_istream(&qoi_buf.into_inner());
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithStream = provider.cast().expect("IInitializeWithStream QI failed");
        unsafe { init.Initialize(&stream, 0) }.unwrap();
        let mut hbmp = HBITMAP::default();
        let mut alpha = WTSAT_UNKNOWN;
        unsafe { provider.GetThumbnail(128, &mut hbmp, &mut alpha) }.unwrap();
        assert!(!hbmp.is_invalid());
        assert_eq!(alpha, WTSAT_ARGB);
        unsafe {
            let _ = DeleteObject(hbmp);
        }
    }

    #[test]
    fn init_with_stream_supports_repeat_get_thumbnail() {
        let sample = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../testdata/samples/14_beach_mountain.dds");
        let bytes = std::fs::read(&sample).unwrap();
        let stream = make_mem_istream(&bytes);

        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithStream = provider.cast().expect("IInitializeWithStream QI failed");
        unsafe { init.Initialize(&stream, 0) }.expect("IInitializeWithStream::Initialize failed");

        for size in [128u32, 256u32] {
            let mut hbmp = HBITMAP::default();
            let mut alpha = WTSAT_UNKNOWN;
            unsafe { provider.GetThumbnail(size, &mut hbmp, &mut alpha) }
                .expect("GetThumbnail via IStream failed");
            assert!(!hbmp.is_invalid());
            assert_eq!(alpha, WTSAT_RGB);
            unsafe {
                let _ = DeleteObject(hbmp);
            }
        }
    }

    #[test]
    fn init_with_file_handles_missing_and_over_64mib_files() {
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithFile = provider.cast().expect("IInitializeWithFile QI failed");
        let empty = [0u16];
        assert!(unsafe { init.Initialize(PCWSTR(empty.as_ptr()), 0) }.is_err());
        let missing = wide_null(Path::new(r"Z:\__aicsiy_missing_thumb_test__.dds"));
        assert!(unsafe { init.Initialize(PCWSTR(missing.as_ptr()), 0) }.is_err());

        // > 64 MiB garbage file must NOT OOM and must fail cleanly in GetThumbnail
        let big_bin = std::env::temp_dir().join(format!("aicsiy_oversize_{}.bin", std::process::id()));
        let f = File::create(&big_bin).expect("create temp oversize");
        let ok_len = f.set_len(70 * 1024 * 1024);
        drop(f);
        if ok_len.is_ok() {
            let bw = wide_null(&big_bin);
            unsafe { init.Initialize(PCWSTR(bw.as_ptr()), 0) }
                .expect("Initialize should not reject >64MiB files eagerly");
            let mut hbmp = HBITMAP::default();
            let mut alpha = WTSAT_UNKNOWN;
            let res = unsafe { provider.GetThumbnail(256, &mut hbmp, &mut alpha) };
            let _ = std::fs::remove_file(&big_bin);
            assert!(res.is_err(), "expected invalid >64MiB garbage file to fail in GetThumbnail");
        } else {
            let _ = std::fs::remove_file(&big_bin);
        }

        // > 64 MiB valid PSD with 8BIM 1036 JPEG preview MUST succeed via IInitializeWithFile!
        let mut img = image::RgbImage::new(32, 32);
        for px in img.pixels_mut() {
            *px = image::Rgb([40, 180, 220]);
        }
        let mut jpg = std::io::Cursor::new(Vec::new());
        img.write_to(&mut jpg, image::ImageFormat::Jpeg).unwrap();
        let jpg = jpg.into_inner();

        let big_psd = std::env::temp_dir().join(format!("aicsiy_oversize_{}.psd", std::process::id()));
        let mut f = File::create(&big_psd).expect("create temp big psd");
        let mut psd_hdr = Vec::new();
        psd_hdr.extend_from_slice(b"8BPS");
        psd_hdr.extend_from_slice(&1u16.to_be_bytes());
        psd_hdr.extend_from_slice(&[0u8; 6]);
        psd_hdr.extend_from_slice(&3u16.to_be_bytes());
        psd_hdr.extend_from_slice(&4096u32.to_be_bytes());
        psd_hdr.extend_from_slice(&4096u32.to_be_bytes());
        psd_hdr.extend_from_slice(&8u16.to_be_bytes());
        psd_hdr.extend_from_slice(&3u16.to_be_bytes());
        psd_hdr.extend_from_slice(&0u32.to_be_bytes());
        let mut res_block = Vec::new();
        res_block.extend_from_slice(b"8BIM");
        res_block.extend_from_slice(&1036u16.to_be_bytes());
        res_block.extend_from_slice(&[0u8, 0u8]);
        let plen = 28 + jpg.len();
        res_block.extend_from_slice(&(plen as u32).to_be_bytes());
        res_block.extend_from_slice(&1u32.to_be_bytes());
        res_block.extend_from_slice(&[0u8; 24]);
        res_block.extend_from_slice(&jpg);
        if plen & 1 != 0 {
            res_block.push(0);
        }
        psd_hdr.extend_from_slice(&(res_block.len() as u32).to_be_bytes());
        psd_hdr.extend_from_slice(&res_block);
        f.write_all(&psd_hdr).unwrap();
        let ok_psd_len = f.set_len(80 * 1024 * 1024);
        drop(f);
        if ok_psd_len.is_ok() {
            let pw = wide_null(&big_psd);
            unsafe { init.Initialize(PCWSTR(pw.as_ptr()), 0) }.expect("init big psd");
            let mut hbmp = HBITMAP::default();
            let mut alpha = WTSAT_UNKNOWN;
            let res = unsafe { provider.GetThumbnail(256, &mut hbmp, &mut alpha) };
            let _ = std::fs::remove_file(&big_psd);
            res.expect("80 MiB PSD thumbnail must succeed");
            assert!(!hbmp.is_invalid());
            assert_eq!(alpha, WTSAT_RGB);
            unsafe {
                let _ = DeleteObject(hbmp);
            }
        } else {
            let _ = std::fs::remove_file(&big_psd);
        }
    }
}
