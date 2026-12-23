pub mod decode;

use std::ffi::{c_void, OsString};
use std::fs::File;
use std::io::Read;
use std::os::windows::ffi::OsStringExt;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::PathBuf;
use std::ptr;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use windows::core::{implement, Error, Interface, GUID, HRESULT, PCWSTR};
use windows::Win32::Foundation::{BOOL, CLASS_E_CLASSNOTAVAILABLE, CLASS_E_NOAGGREGATION, E_FAIL, E_INVALIDARG, E_POINTER, S_FALSE, S_OK};
use windows::Win32::Graphics::Gdi::{CreateDIBSection, DeleteObject, BITMAPINFO, BITMAPINFOHEADER, BI_RGB, DIB_RGB_COLORS, HBITMAP, HDC};
use windows::Win32::System::Com::{IClassFactory, IClassFactory_Impl, IStream, STATFLAG_NONAME, STATSTG};
use windows::Win32::UI::Shell::PropertiesSystem::{
    IInitializeWithFile, IInitializeWithFile_Impl, IInitializeWithStream, IInitializeWithStream_Impl,
};
use windows::Win32::UI::Shell::{IThumbnailProvider, IThumbnailProvider_Impl, WTSAT_ARGB, WTS_ALPHATYPE};

/// {7C4A9D21-6E3B-4A8F-9B12-A1C517000001}
pub const CLSID_AICSIY_THUMB_PROVIDER: GUID = GUID::from_u128(0x7c4a9d21_6e3b_4a8f_9b12_a1c517000001);

const MAX_STREAM_BYTES: usize = 64 * 1024 * 1024;
const CHUNK_SIZE: usize = 64 * 1024;

static ACTIVE_OBJECTS: AtomicUsize = AtomicUsize::new(0);
static SERVER_LOCKS: AtomicUsize = AtomicUsize::new(0);

#[implement(IInitializeWithStream, IInitializeWithFile, IThumbnailProvider)]
struct AicsiyThumbProvider {
    data: Mutex<Option<Arc<[u8]>>>,
}

impl AicsiyThumbProvider {
    fn new() -> Self {
        ACTIVE_OBJECTS.fetch_add(1, Ordering::AcqRel);
        Self {
            data: Mutex::new(None),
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
        let mut cap = 0usize;
        let mut stat = STATSTG::default();
        if unsafe { stream.Stat(&mut stat, STATFLAG_NONAME) }.is_ok() {
            if stat.cbSize > MAX_STREAM_BYTES as u64 {
                return Err(Error::from_hresult(E_FAIL));
            }
            cap = stat.cbSize as usize;
        }
        let mut buf = Vec::with_capacity(cap);
        let mut chunk = vec![0u8; CHUNK_SIZE];
        loop {
            let mut read = 0u32;
            let hr = unsafe { stream.Read(chunk.as_mut_ptr() as *mut c_void, chunk.len() as u32, Some(&mut read)) };
            if hr.is_err() {
                return Err(Error::from_hresult(E_FAIL));
            }
            if read == 0 {
                break;
            }
            let n = read as usize;
            if buf.len().saturating_add(n) > MAX_STREAM_BYTES {
                return Err(Error::from_hresult(E_FAIL));
            }
            buf.extend_from_slice(&chunk[..n]);
            if hr == S_FALSE {
                break;
            }
        }
        let mut guard = self.data.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
        *guard = Some(Arc::from(buf.into_boxed_slice()));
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
        let file = File::open(&path).map_err(|_| Error::from_hresult(E_FAIL))?;
        if file.metadata().map(|m| m.len()).unwrap_or(0) > MAX_STREAM_BYTES as u64 {
            return Err(Error::from_hresult(E_FAIL));
        }
        let mut buf = Vec::new();
        file.take((MAX_STREAM_BYTES + 1) as u64)
            .read_to_end(&mut buf)
            .map_err(|_| Error::from_hresult(E_FAIL))?;
        if buf.len() > MAX_STREAM_BYTES {
            return Err(Error::from_hresult(E_FAIL));
        }
        let mut guard = self.data.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
        *guard = Some(Arc::from(buf.into_boxed_slice()));
        Ok(())
    }
}

impl IThumbnailProvider_Impl for AicsiyThumbProvider_Impl {
    fn GetThumbnail(&self, cx: u32, phbmp: *mut HBITMAP, pdwalpha: *mut WTS_ALPHATYPE) -> windows::core::Result<()> {
        if phbmp.is_null() || pdwalpha.is_null() {
            return Err(Error::from_hresult(E_POINTER));
        }
        unsafe {
            *phbmp = HBITMAP::default();
            *pdwalpha = WTSAT_ARGB;
        }
        let max_side = cx.clamp(16, 1024);
        let bytes = {
            let guard = self.data.lock().map_err(|_| Error::from_hresult(E_FAIL))?;
            match guard.as_ref() {
                Some(v) if !v.is_empty() => Arc::clone(v),
                _ => return Err(Error::from_hresult(E_FAIL)),
            }
        };

        let decoded = catch_unwind(AssertUnwindSafe(|| decode::decode_thumbnail_premul_bgra(&bytes, max_side)))
            .map_err(|_| Error::from_hresult(E_FAIL))?
            .ok_or_else(|| Error::from_hresult(E_FAIL))?;

        let (w, h, bgra) = decoded;
        if w == 0 || h == 0 || bgra.len() != (w as usize) * (h as usize) * 4 {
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
        let hbmp = unsafe { CreateDIBSection(HDC::default(), &bmi, DIB_RGB_COLORS, &mut bits, None, 0) }
            .map_err(|_| Error::from_hresult(E_FAIL))?;
        if bits.is_null() {
            unsafe {
                let _ = DeleteObject(hbmp);
            }
            return Err(Error::from_hresult(E_FAIL));
        }
        unsafe {
            ptr::copy_nonoverlapping(bgra.as_ptr(), bits as *mut u8, bgra.len());
            *phbmp = hbmp;
            *pdwalpha = WTSAT_ARGB;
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
    use std::os::windows::ffi::OsStrExt;
    use std::path::Path;

    fn wide_null(p: &Path) -> Vec<u16> {
        p.as_os_str().encode_wide().chain(std::iter::once(0)).collect()
    }

    fn test_init_with_file_sample(rel: &str) {
        let sample = Path::new(env!("CARGO_MANIFEST_DIR")).join(rel);
        assert!(sample.exists(), "sample missing: {}", sample.display());
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithFile = provider.cast().expect("IInitializeWithFile QI failed");
        let w = wide_null(&sample);
        unsafe { init.Initialize(PCWSTR(w.as_ptr()), 0) }.expect("IInitializeWithFile::Initialize failed");
        let mut hbmp = HBITMAP::default();
        let mut alpha = WTSAT_ARGB;
        unsafe { provider.GetThumbnail(256, &mut hbmp, &mut alpha) }.expect("GetThumbnail failed");
        assert!(!hbmp.is_invalid(), "expected valid HBITMAP for {}", rel);
        unsafe {
            let _ = DeleteObject(hbmp);
        }
    }

    #[test]
    fn init_with_file_dds_and_jxl() {
        test_init_with_file_sample("../../testdata/samples/14_beach_mountain.dds");
        test_init_with_file_sample("../../testdata/samples/12_forest_clearing_aerial.jxl");
    }

    #[test]
    fn init_with_file_rejects_missing_and_oversized() {
        let provider: IThumbnailProvider = AicsiyThumbProvider::new().into();
        let init: IInitializeWithFile = provider.cast().expect("IInitializeWithFile QI failed");
        let empty = [0u16];
        assert!(unsafe { init.Initialize(PCWSTR(empty.as_ptr()), 0) }.is_err());
        let missing = wide_null(Path::new(r"Z:\__aicsiy_missing_thumb_test__.dds"));
        assert!(unsafe { init.Initialize(PCWSTR(missing.as_ptr()), 0) }.is_err());

        let big_path = std::env::temp_dir().join(format!("aicsiy_oversize_{}.bin", std::process::id()));
        let f = File::create(&big_path).expect("create temp oversize");
        let ok_len = f.set_len((MAX_STREAM_BYTES as u64) + 1);
        drop(f);
        if ok_len.is_ok() {
            let bw = wide_null(&big_path);
            let res = unsafe { init.Initialize(PCWSTR(bw.as_ptr()), 0) };
            let _ = std::fs::remove_file(&big_path);
            assert!(res.is_err(), "expected oversized file to be rejected");
        } else {
            let _ = std::fs::remove_file(&big_path);
        }
    }
}
