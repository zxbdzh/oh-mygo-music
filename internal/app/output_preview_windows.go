package app

import (
	"runtime"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func outputName(device *wca.IMMDevice) string {
	var props *wca.IPropertyStore
	if device.OpenPropertyStore(wca.STGM_READ, &props) != nil || props == nil {
		return ""
	}
	defer releaseCOM(props)
	var value wca.PROPVARIANT
	if props.GetValue(&wca.PKEY_Device_FriendlyName, &value) != nil || value.VT != ole.VT_LPWSTR || value.Val == 0 {
		return ""
	}
	return value.String() // go-wca 在转换后释放字符串，不能再次转换。
}

// 与 MyGo 的 WASAPI 后端同读 eConsole 播放端点；不打开音频流，也不修改系统默认值。
func systemOutputs() outputList {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if initLoopbackCOM() != nil {
		return outputList{}
	}
	defer ole.CoUninitialize()
	var e *wca.IMMDeviceEnumerator
	if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &e) != nil || e == nil {
		return outputList{}
	}
	defer releaseCOM(e)
	var out outputList
	var primary *wca.IMMDevice
	if e.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &primary) == nil && primary != nil {
		out.current = outputName(primary)
		releaseCOM(primary)
	}
	var list *wca.IMMDeviceCollection
	if e.EnumAudioEndpoints(wca.ERender, wca.DEVICE_STATE_ACTIVE, &list) != nil || list == nil {
		return out
	}
	defer releaseCOM(list)
	var count uint32
	if list.GetCount(&count) != nil {
		return out
	}
	skipped := false
	for i := range count {
		var device *wca.IMMDevice
		if list.Item(i, &device) != nil || device == nil {
			continue
		}
		name := outputName(device)
		releaseCOM(device)
		if name == out.current && !skipped {
			skipped = true
		} else if name != "" {
			out.others = append(out.others, name)
		}
	}
	return out
}
