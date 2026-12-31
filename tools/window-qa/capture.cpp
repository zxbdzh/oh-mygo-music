// WGC 单次窗口抓帧：只抓 Oh MyGo Music Dev.exe 的可见未最小化无 owner 主窗口，输出 PNG。
// 保留系统边框与隐私指示，不注入、不截全屏、不回退其他截屏方式。
#include <windows.h>
#include <d3d11.h>
#include <dxgi1_2.h>
#include <wincodec.h>
#include <wrl/client.h>
#include <objidl.h>

#include <winrt/base.h>
#include <winrt/Windows.Foundation.h>
#include <winrt/Windows.Graphics.h>
#include <winrt/Windows.Graphics.Capture.h>
#include <winrt/Windows.Graphics.DirectX.h>
#include <winrt/Windows.Graphics.DirectX.Direct3D11.h>
#include <windows.graphics.capture.interop.h>
#include <windows.graphics.directx.direct3d11.interop.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

using Microsoft::WRL::ComPtr;
using winrt::Windows::Graphics::Capture::Direct3D11CaptureFrame;
using winrt::Windows::Graphics::Capture::Direct3D11CaptureFramePool;
using winrt::Windows::Graphics::Capture::GraphicsCaptureItem;
using winrt::Windows::Graphics::Capture::GraphicsCaptureSession;
using winrt::Windows::Graphics::DirectX::DirectXPixelFormat;
using winrt::Windows::Graphics::SizeInt32;

namespace {

constexpr int kExitFail = 1;
constexpr int kExitUsage = 2;
constexpr DWORD kFrameTimeoutMs = 5000;
constexpr int kMaxFrames = 5;  // 只计真正取到的帧，空轮询不占额度

int Fail(const wchar_t* what, const std::wstring& detail = {}) {
    fwprintf(stderr, L"capture: %ls%ls%ls\n", what, detail.empty() ? L"" : L": ", detail.c_str());
    return kExitFail;
}

bool IsAbsolute(const std::wstring& p) {
    return p.size() >= 3 && p[1] == L':' && (p[2] == L'\\' || p[2] == L'/');
}

std::wstring FullPath(const std::wstring& p) {
    wchar_t buf[32768];
    DWORD n = GetFullPathNameW(p.c_str(), 32768, buf, nullptr);
    if (n == 0 || n >= 32768) return {};
    return std::wstring(buf, n);
}

// 主窗口标题固定为 devConfig.Name，只认这个标题，避免误抓 Mini Player 或登录窗口。
constexpr const wchar_t* kMainTitle = L"Oh MyGo Music Dev";

struct EnumCtx {
    std::wstring exe;
    std::vector<HWND> hits;
    std::vector<DWORD> pids;  // 与 hits 一一对应，供 CreateForWindow 前复核
};

// 只有目标进程、可见、未最小化、无 owner 的顶层窗口才算候选。
BOOL CALLBACK EnumProc(HWND hwnd, LPARAM param) {
    auto* ctx = reinterpret_cast<EnumCtx*>(param);
    if (!IsWindowVisible(hwnd) || IsIconic(hwnd)) return TRUE;
    if (GetWindow(hwnd, GW_OWNER) != nullptr) return TRUE;
    DWORD pid = 0;
    GetWindowThreadProcessId(hwnd, &pid);
    if (pid == 0) return TRUE;
    HANDLE proc = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
    if (!proc) return TRUE;
    wchar_t path[32768];
    DWORD size = 32768;
    bool match = false;
    if (QueryFullProcessImageNameW(proc, 0, path, &size)) {
        match = _wcsicmp(path, ctx->exe.c_str()) == 0;
    }
    CloseHandle(proc);
    if (!match) return TRUE;

    // 进程路径匹配后才读标题，其他进程的窗口标题一律不读。
    const int titleLen = GetWindowTextLengthW(hwnd);
    if (titleLen <= 0 || titleLen > 256) return TRUE;
    std::wstring title(static_cast<size_t>(titleLen) + 1, L'\0');
    const int copied = GetWindowTextW(hwnd, title.data(), static_cast<int>(title.size()));
    if (copied != titleLen) return TRUE;
    title.resize(static_cast<size_t>(copied));
    if (title != kMainTitle) return TRUE;

    ctx->hits.push_back(hwnd);
    ctx->pids.push_back(pid);
    return TRUE;
}

// 采样点全透明，或全不透明且全黑，都算黑帧。
bool IsBlank(const std::vector<BYTE>& pixels, UINT width, UINT height) {
    const UINT stepX = width / 16 + 1;
    const UINT stepY = height / 16 + 1;
    for (UINT y = 0; y < height; y += stepY) {
        for (UINT x = 0; x < width; x += stepX) {
            const BYTE* p = &pixels[(static_cast<size_t>(y) * width + x) * 4];
            if (p[3] == 0) continue;
            if (p[3] == 255 && p[0] == 0 && p[1] == 0 && p[2] == 0) continue;
            return false;
        }
    }
    return true;
}

// PNG 先编码进内存流，成功后一次性 CREATE_NEW 落盘，重名不覆盖、失败不留半成品。
bool WritePng(const std::wstring& path, const std::vector<BYTE>& pixels, UINT width, UINT height) {
    if (GetFileAttributesW(path.c_str()) != INVALID_FILE_ATTRIBUTES) return false;
    // 像素总量不能超过 32 位字节上限，否则 WIC 写入与缓冲区长度都会溢出。
    const ULONGLONG total = static_cast<ULONGLONG>(width) * height * 4;
    if (width == 0 || height == 0 || total > MAXDWORD || total != pixels.size()) return false;

    ComPtr<IStream> stream;
    if (FAILED(CreateStreamOnHGlobal(nullptr, TRUE, &stream))) return false;

    ComPtr<IWICImagingFactory> factory;
    ComPtr<IWICBitmapEncoder> encoder;
    ComPtr<IWICBitmapFrameEncode> frame;
    ComPtr<IPropertyBag2> options;
    bool ok = false;
    do {
        if (FAILED(CoCreateInstance(CLSID_WICImagingFactory, nullptr, CLSCTX_INPROC_SERVER,
                                    IID_PPV_ARGS(&factory)))) break;
        if (FAILED(factory->CreateEncoder(GUID_ContainerFormatPng, nullptr, &encoder))) break;
        if (FAILED(encoder->Initialize(stream.Get(), WICBitmapEncoderNoCache))) break;
        if (FAILED(encoder->CreateNewFrame(&frame, &options))) break;
        if (FAILED(frame->Initialize(options.Get()))) break;
        if (FAILED(frame->SetSize(width, height))) break;
        WICPixelFormatGUID fmt = GUID_WICPixelFormat32bppBGRA;
        if (FAILED(frame->SetPixelFormat(&fmt))) break;
        // SetPixelFormat 可能改写为其他格式，必须回验，否则像素布局不可信。
        if (fmt != GUID_WICPixelFormat32bppBGRA) break;
        if (FAILED(frame->WritePixels(height, width * 4, static_cast<UINT>(pixels.size()),
                                      const_cast<BYTE*>(pixels.data())))) break;
        if (FAILED(frame->Commit())) break;
        if (FAILED(encoder->Commit())) break;
        ok = true;
    } while (false);
    if (!ok) return false;

    STATSTG stat{};
    if (FAILED(stream->Stat(&stat, STATFLAG_NONAME))) return false;
    std::vector<BYTE> bytes(static_cast<size_t>(stat.cbSize.QuadPart));
    LARGE_INTEGER zero{};
    if (FAILED(stream->Seek(zero, STREAM_SEEK_SET, nullptr))) return false;
    ULONG read = 0;
    if (FAILED(stream->Read(bytes.data(), static_cast<ULONG>(bytes.size()), &read)) ||
        read != bytes.size()) {
        return false;
    }

    HANDLE file = CreateFileW(path.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_NEW,
                              FILE_ATTRIBUTE_NORMAL, nullptr);
    if (file == INVALID_HANDLE_VALUE) return false;
    DWORD written = 0;
    ok = WriteFile(file, bytes.data(), static_cast<DWORD>(bytes.size()), &written, nullptr) &&
         written == bytes.size();
    CloseHandle(file);
    if (!ok) DeleteFileW(path.c_str());
    return ok;
}

// --self-test：合成 BGRA 图走一遍编码与解码核对，不碰任何真实窗口。
int SelfTest(const std::wstring& outPath) {
    if (!IsAbsolute(outPath)) {
        fwprintf(stderr, L"capture: output path must be absolute\n");
        return kExitUsage;
    }
    const UINT width = 64, height = 48;
    std::vector<BYTE> pixels(static_cast<size_t>(width) * height * 4);
    for (UINT y = 0; y < height; ++y) {
        for (UINT x = 0; x < width; ++x) {
            BYTE* p = &pixels[(static_cast<size_t>(y) * width + x) * 4];
            p[0] = static_cast<BYTE>(x * 4);
            p[1] = static_cast<BYTE>(y * 5);
            p[2] = static_cast<BYTE>(x + y);
            p[3] = 255;
        }
    }
    if (IsBlank(pixels, width, height)) return Fail(L"self-test image wrongly judged blank");
    if (!WritePng(outPath, pixels, width, height)) return Fail(L"self-test png write failed", outPath);

    ComPtr<IWICImagingFactory> factory;
    ComPtr<IWICBitmapDecoder> decoder;
    ComPtr<IWICBitmapFrameDecode> decoded;
    ComPtr<IWICFormatConverter> converter;
    if (FAILED(CoCreateInstance(CLSID_WICImagingFactory, nullptr, CLSCTX_INPROC_SERVER,
                                IID_PPV_ARGS(&factory)))) {
        return Fail(L"self-test cannot create WIC factory");
    }
    if (FAILED(factory->CreateDecoderFromFilename(outPath.c_str(), nullptr, GENERIC_READ,
                                                  WICDecodeMetadataCacheOnLoad, &decoder))) {
        return Fail(L"self-test cannot reopen png", outPath);
    }
    if (FAILED(decoder->GetFrame(0, &decoded))) return Fail(L"self-test cannot decode frame");
    WICPixelFormatGUID decodedFormat{};
    if (FAILED(decoded->GetPixelFormat(&decodedFormat)) ||
        (decodedFormat != GUID_WICPixelFormat32bppBGRA &&
         decodedFormat != GUID_WICPixelFormat32bppBGR)) {
        return Fail(L"self-test png pixel format is not 32bppBGRA");
    }
    if (FAILED(factory->CreateFormatConverter(&converter))) return Fail(L"self-test converter failed");
    if (FAILED(converter->Initialize(decoded.Get(), GUID_WICPixelFormat32bppBGRA,
                                     WICBitmapDitherTypeNone, nullptr, 0.0,
                                     WICBitmapPaletteTypeCustom))) {
        return Fail(L"self-test converter init failed");
    }
    UINT w = 0, h = 0;
    if (FAILED(converter->GetSize(&w, &h)) || w != width || h != height) {
        return Fail(L"self-test png size mismatch");
    }
    std::vector<BYTE> back(pixels.size());
    if (FAILED(converter->CopyPixels(nullptr, width * 4, static_cast<UINT>(back.size()), back.data()))) {
        return Fail(L"self-test cannot read decoded pixels");
    }
    for (size_t i = 0; i < pixels.size(); ++i) {
        if (pixels[i] != back[i]) return Fail(L"self-test pixel mismatch");
    }
    fwprintf(stdout, L"capture: self-test ok %ux%u -> %ls\n", width, height, outPath.c_str());
    return 0;
}

}  // namespace

int wmain(int argc, wchar_t** argv) {
    // 两条路径共用同一个 MTA 初始化：先 STA 再 init_apartment(MTA) 必然 RPC_E_CHANGED_MODE。
    if (argc == 3 && _wcsicmp(argv[1], L"--self-test") == 0) {
        try {
            winrt::init_apartment(winrt::apartment_type::multi_threaded);
            if (!GraphicsCaptureSession::IsSupported()) {
                return Fail(L"Windows Graphics Capture is not supported on this system");
            }
            return SelfTest(argv[2]);
        } catch (const winrt::hresult_error& e) {
            return Fail(L"winrt error", e.message().c_str());
        }
    }
    if (argc != 3) {
        fwprintf(stderr, L"usage: capture.exe <absolute project root> <absolute output png path>\n");
        return kExitUsage;
    }
    const std::wstring root = argv[1];
    const std::wstring outPath = argv[2];
    if (!IsAbsolute(root) || !IsAbsolute(outPath)) {
        fwprintf(stderr, L"capture: both arguments must be absolute paths\n");
        return kExitUsage;
    }

    const std::wstring exe = FullPath(root + L"\\.mygo\\dev\\windows-amd64\\Oh MyGo Music Dev.exe");
    if (exe.empty() || GetFileAttributesW(exe.c_str()) == INVALID_FILE_ATTRIBUTES) {
        return Fail(L"dev executable not found", exe);
    }
    if (GetFileAttributesW(outPath.c_str()) != INVALID_FILE_ATTRIBUTES) {
        return Fail(L"output already exists, not overwriting", outPath);
    }

    SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);

    EnumCtx ctx;
    ctx.exe = exe;
    EnumWindows(EnumProc, reinterpret_cast<LPARAM>(&ctx));
    if (ctx.hits.empty()) {
        return Fail(L"no visible, non-minimized, ownerless main window of the dev app; start it and retry");
    }
    if (ctx.hits.size() > 1) {
        return Fail(L"main window is not unique; stop the extra instances and retry");
    }
    HWND hwnd = ctx.hits[0];
    DWORD pid = ctx.pids[0];
    int result = kExitFail;
    try {
        winrt::init_apartment(winrt::apartment_type::multi_threaded);
        ComPtr<ID3D11Device> d3d;
        ComPtr<ID3D11DeviceContext> d3dCtx;
        const D3D_FEATURE_LEVEL levels[] = {D3D_FEATURE_LEVEL_11_1, D3D_FEATURE_LEVEL_11_0};
        if (FAILED(D3D11CreateDevice(nullptr, D3D_DRIVER_TYPE_HARDWARE, nullptr,
                                     D3D11_CREATE_DEVICE_BGRA_SUPPORT, levels, 2, D3D11_SDK_VERSION,
                                     &d3d, nullptr, &d3dCtx))) {
            return Fail(L"cannot create D3D11 device");
        }
        ComPtr<IDXGIDevice> dxgi;
        if (FAILED(d3d.As(&dxgi))) return Fail(L"cannot query DXGI device");
        winrt::Windows::Graphics::DirectX::Direct3D11::IDirect3DDevice device{nullptr};
        if (FAILED(CreateDirect3D11DeviceFromDXGIDevice(
                dxgi.Get(), reinterpret_cast<IInspectable**>(winrt::put_abi(device))))) {
            return Fail(L"cannot wrap D3D11 device for WGC");
        }

        // CreateForWindow 之前再枚举一次：窗口可能已被替换、隐藏或出现第二个实例。
        EnumCtx recheck;
        recheck.exe = exe;
        EnumWindows(EnumProc, reinterpret_cast<LPARAM>(&recheck));
        if (recheck.hits.size() != 1 || recheck.hits[0] != hwnd || recheck.pids[0] != pid) {
            return Fail(L"target window changed before capture; restart the check and retry");
        }

        auto interop = winrt::get_activation_factory<GraphicsCaptureItem, IGraphicsCaptureItemInterop>();
        GraphicsCaptureItem item{nullptr};
        if (FAILED(interop->CreateForWindow(hwnd, winrt::guid_of<GraphicsCaptureItem>(),
                                            reinterpret_cast<void**>(winrt::put_abi(item))))) {
            return Fail(L"CreateForWindow failed; the window may be minimized, hidden or not capturable");
        }


        // item.Size() 必须有效，之后帧与纹理尺寸都以它为基准。
        const SizeInt32 base = item.Size();
        if (base.Width <= 0 || base.Height <= 0) {
            return Fail(L"capture item reports no size");
        }
        auto pool = Direct3D11CaptureFramePool::CreateFreeThreaded(
            device, DirectXPixelFormat::B8G8R8A8UIntNormalized, 1, item.Size());
        auto session = pool.CreateCaptureSession(item);
        session.StartCapture();

        const ULONGLONG deadline = GetTickCount64() + kFrameTimeoutMs;
        int frames = 0;
        while (GetTickCount64() < deadline) {
            Direct3D11CaptureFrame frame = pool.TryGetNextFrame();
            if (!frame) {
                Sleep(50);
                continue;
            }
            ++frames;

            // 帧内容尺寸必须等于 item.Size() 初始值，变了就说明窗口被改动。
            const SizeInt32 got = frame.ContentSize();
            if (got.Width != base.Width || got.Height != base.Height) {
                result = Fail(L"window size changed during capture");
                break;
            }

            ComPtr<ID3D11Texture2D> surface;
            auto access = frame.Surface().as<
                Windows::Graphics::DirectX::Direct3D11::IDirect3DDxgiInterfaceAccess>();
            if (FAILED(access->GetInterface(IID_PPV_ARGS(&surface)))) {
                result = Fail(L"cannot read captured surface");
                break;
            }
            D3D11_TEXTURE2D_DESC desc{};
            surface->GetDesc(&desc);
            if (static_cast<INT32>(desc.Width) != base.Width ||
                static_cast<INT32>(desc.Height) != base.Height) {
                result = Fail(L"captured texture size does not match the capture item");
                break;
            }
            desc.Usage = D3D11_USAGE_STAGING;
            desc.BindFlags = 0;
            desc.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
            desc.MiscFlags = 0;
            ComPtr<ID3D11Texture2D> staging;
            if (FAILED(d3d->CreateTexture2D(&desc, nullptr, &staging))) {
                result = Fail(L"cannot create staging texture");
                break;
            }
            d3dCtx->CopyResource(staging.Get(), surface.Get());

            D3D11_MAPPED_SUBRESOURCE mapped{};
            if (FAILED(d3dCtx->Map(staging.Get(), 0, D3D11_MAP_READ, 0, &mapped))) {
                result = Fail(L"cannot map staging texture");
                break;
            }
            std::vector<BYTE> pixels(static_cast<size_t>(desc.Width) * desc.Height * 4);
            for (UINT y = 0; y < desc.Height; ++y) {
                memcpy(pixels.data() + static_cast<size_t>(y) * desc.Width * 4,
                       static_cast<BYTE*>(mapped.pData) + static_cast<size_t>(y) * mapped.RowPitch,
                       static_cast<size_t>(desc.Width) * 4);
            }
            d3dCtx->Unmap(staging.Get(), 0);

            // 写盘前重核窗口仍是同一进程、仍可见未最小化。
            DWORD nowPid = 0;
            GetWindowThreadProcessId(hwnd, &nowPid);
            if (nowPid != pid || !IsWindowVisible(hwnd) || IsIconic(hwnd)) {
                result = Fail(L"target window changed or disappeared during capture");
                break;
            }

            if (IsBlank(pixels, desc.Width, desc.Height)) {
                result = Fail(L"captured frame is blank");
                if (frames >= kMaxFrames) break;
                continue;  // 首帧可能尚未绘制，取后续帧再判
            }
            if (!WritePng(outPath, pixels, desc.Width, desc.Height)) {
                result = Fail(L"cannot write png", outPath);
                break;
            }
            result = 0;
            break;
        }

        session.Close();
        pool.Close();
    } catch (const winrt::hresult_error& e) {
        return Fail(L"winrt error", e.message().c_str());
    }

    if (result != 0) {
        // 超时与黑帧都落到这里，统一非零退出且不留半成品。
        fwprintf(stderr, L"capture: no usable frame\n");
        return kExitFail;
    }
    return 0;
}
