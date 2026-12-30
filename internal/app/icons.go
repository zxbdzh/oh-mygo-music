package app

import "github.com/egoist/mygo/ui"

// Icons drawn on a 24-point grid, in the color of the text: transport
// controls filled, the rest in a 1.75-point stroke.

func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

var (
	iconSun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/>`)
	iconHistory = strokeIcon(`<path d="M3 4v5h5M3.6 9A9 9 0 1 1 3 14m9-7v5l3 2"/>`)
	iconPlay    = fillIcon(`<path d="M7 4.6v14.8c0 .8.9 1.3 1.6.9l12-7.4c.6-.4.6-1.3 0-1.7l-12-7.4C7.9 3.3 7 3.8 7 4.6z"/>`)
	iconPause   = fillIcon(`<rect x="5.5" y="4" width="4.5" height="16" rx="1.4"/><rect x="14" y="4" width="4.5" height="16" rx="1.4"/>`)
	iconNext    = fillIcon(`<path d="M5 4.9a1 1 0 0 1 1.6-.8l9 7.1a1 1 0 0 1 0 1.6l-9 7.1a1 1 0 0 1-1.6-.8z"/><rect x="17" y="4" width="2.4" height="16" rx="1"/>`)
	iconAlert   = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7.5v5.5"/><path d="M12 16.3v.1"/>`)
	iconPrev    = fillIcon(`<path d="M19 4.9a1 1 0 0 0-1.6-.8l-9 7.1a1 1 0 0 0 0 1.6l9 7.1a1 1 0 0 0 1.6-.8z"/><rect x="4.6" y="4" width="2.4" height="16" rx="1"/>`)

	iconShuffle   = strokeIcon(`<path d="M2 18h1.4c1.3 0 2.5-.6 3.3-1.7l6.1-8.6c.8-1.1 2-1.7 3.3-1.7H22"/><path d="m18 2 4 4-4 4"/><path d="M2 6h1.9c1.5 0 2.9.9 3.6 2.2"/><path d="M22 18h-5.9c-1.3 0-2.6-.7-3.3-1.8l-.5-.8"/><path d="m18 14 4 4-4 4"/>`)
	iconRepeat    = strokeIcon(`<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/>`)
	iconRepeat1   = strokeIcon(`<path d="M4 12a8 8 0 0 1 13.7-5.6"/><path d="M14 6.4h3.7V2.7"/><path d="M20 12a8 8 0 0 1-13.7 5.6"/><path d="M10 17.6H6.3v3.7"/><path d="M10.5 10.3l1.5-1.3v6"/>`)
	iconVolume    = strokeIcon(`<path d="M11 4.7a.7.7 0 0 0-1.2-.5L6.4 7.6A1.4 1.4 0 0 1 5.4 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.4a1.4 1.4 0 0 1 1 .4l3.4 3.4a.7.7 0 0 0 1.2-.5z"/><path d="M16 9a5 5 0 0 1 0 6"/><path d="M19.4 18.4a9 9 0 0 0 0-12.8"/>`)
	iconVolumeLow = strokeIcon(`<path d="M11 4.7a.7.7 0 0 0-1.2-.5L6.4 7.6A1.4 1.4 0 0 1 5.4 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.4a1.4 1.4 0 0 1 1 .4l3.4 3.4a.7.7 0 0 0 1.2-.5z"/><path d="M16 9a5 5 0 0 1 0 6"/>`)
	iconMute      = strokeIcon(`<path d="M11 4.7a.7.7 0 0 0-1.2-.5L6.4 7.6A1.4 1.4 0 0 1 5.4 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.4a1.4 1.4 0 0 1 1 .4l3.4 3.4a.7.7 0 0 0 1.2-.5z"/><line x1="22" x2="16" y1="9" y2="15"/><line x1="16" x2="22" y1="9" y2="15"/>`)
	iconWaveform  = strokeIcon(`<path d="M2 10v4 M6 6v12 M10 3v18 M14 8v8 M18 5v14 M22 10v4"/>`)
	iconSearch    = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	iconHome      = strokeIcon(`<path d="M12 3 4 9v11a1 1 0 0 0 1 1h4v-6h6v6h4a1 1 0 0 0 1-1V9z"/>`)
	iconCalendar  = strokeIcon(`<rect x="3" y="4.5" width="18" height="16.5" rx="2.5"/><path d="M8 2.5v4"/><path d="M16 2.5v4"/><path d="M3 10h18"/>`)
	iconAlbum     = strokeIcon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="3"/>`)
	iconPlaylist  = strokeIcon(`<path d="M3 6h13"/><path d="M3 12h13"/><path d="M3 18h9"/><path d="M21 9v9"/><circle cx="18.5" cy="18" r="2.5"/>`)
	iconStar      = strokeIcon(`<path d="m12 3 2.7 5.8 6.3.8-4.6 4.3 1.2 6.2L12 17l-5.6 3.1 1.2-6.2L3 9.6l6.3-.8z"/>`)
	iconFolder    = strokeIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V18a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	iconCharts    = strokeIcon(`<path d="M4 20V10"/><path d="M10 20V4"/><path d="M16 20v-7"/><path d="M22 20H2"/>`)
	iconQueue     = strokeIcon(`<path d="M16 5H3"/><path d="M11 12H3"/><path d="M11 19H3"/><path d="M21 16V5"/><circle cx="18" cy="16" r="3"/>`)
	iconWall      = strokeIcon(`<rect x="2.8" y="3.2" width="8.6" height="8.6" rx="1.5"/><rect x="14.5" y="6.2" width="6.7" height="6.7" rx="1.3"/><rect x="6.2" y="14.6" width="6.7" height="6.7" rx="1.3"/>`)
	iconLyrics    = strokeIcon(`<rect x="2" y="4" width="20" height="16" rx="4"/><path d="M 6 10 H 18 M 6 14 H 13"/>`)
	iconVideo     = strokeIcon(`<rect x="3" y="5" width="14" height="14" rx="2"/><path d="m17 10 4-3v10l-4-3z"/>`)
	iconLink      = strokeIcon(`<path d="M10 13a5 5 0 0 0 7.1 0l3-3a5 5 0 0 0-7.1-7.1l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.1 0l-3 3a5 5 0 0 0 7.1 7.1l1.7-1.7"/>`)
	iconCopy      = strokeIcon(`<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 4H5a2 2 0 0 0-2 2v11"/>`)
	iconCopyImage = strokeIcon(`<rect x="7" y="7" width="13" height="13" rx="2"/><path d="M4 16H3V5a2 2 0 0 1 2-2h11v1"/><circle cx="11" cy="11" r="1"/><path d="m8 18 4-4 2 2 2-2 3 3"/>`)
	iconDownload  = strokeIcon(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M4 17v3h16v-3"/>`)
	iconSaveCover = strokeIcon(`<rect x="2.5" y="3.5" width="13" height="12" rx="2.5"/><circle cx="7" cy="8" r="1.4"/><path d="M19 9.5v8.6"/><path d="m16 15.6 3 3 3-3"/>`)
	iconDown      = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	iconUp        = strokeIcon(`<path d="m6 15 6-6 6 6"/>`)
	iconBack      = strokeIcon(`<path d="m15 18-6-6 6-6"/>`)
	iconForward   = strokeIcon(`<path d="m9 18 6-6-6-6"/>`)
	iconNote      = strokeIcon(`<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>`)
	iconHeart     = strokeIcon(`<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>`)
	iconHeartFill = fillIcon(`<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>`)
	iconUser      = strokeIcon(`<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>`)
	iconPodcast   = strokeIcon(`<path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="3" y="14" width="4" height="6" rx="2"/><rect x="17" y="14" width="4" height="6" rx="2"/>`)
	iconRecognize = strokeIcon(`<path d="M4 8V6a2 2 0 0 1 2-2h2"/><path d="M16 4h2a2 2 0 0 1 2 2v2"/><path d="M20 16v2a2 2 0 0 1-2 2h-2"/><path d="M8 20H6a2 2 0 0 1-2-2v-2"/><path d="M9 10v4"/><path d="M12 8v8"/><path d="M15 10v4"/>`)
	iconCaptions  = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M7 11h4M13 11h4M7 15h6"/>`)

	// 插播、追加和查看队列不是切歌；同一操作在菜单、列表和播放页共用同一图形。
	iconPlayNext     = strokeIcon(`<path d="M4 5h10"/><path d="M4 19h10"/><path d="M4 12h3"/><path d="M20 12H10"/><path d="M13 9l-3 3 3 3"/>`)
	iconEnqueue      = strokeIcon(`<path d="M3 5.5h15M3 12h8M3 18.5h5M13 17h8m-4-4v8"/>`)
	iconUpNext       = strokeIcon(`<path d="M4 4h16"/><path d="M4 9h16"/><path d="M4 14h7"/><path d="M13 13l7 3.5-7 3.5z"/>`)
	iconReplaceQueue = strokeIcon(`<path d="M4 9h13"/><path d="M14 6l3 3-3 3"/><path d="M20 15H7"/><path d="M10 12l-3 3 3 3"/>`)
	iconSimilar      = strokeIcon(`<path d="M8.5 17.5a2.85 2.4 0 1 1-5.7 0a2.85 2.4 0 1 1 5.7 0M8.5 17.5V4c1.9.6 3 1.7 3.15 3.8M13.2 11.5c1.4-1.5 2.6-1.5 4 0s2.6 1.5 4 0M13.2 16c1.4-1.5 2.6-1.5 4 0s2.6 1.5 4 0"/>`)

	iconShareCard   = strokeIcon(`<rect x="3" y="9" width="13" height="11" rx="2"/><path d="M6.5 13h6"/><path d="M6.5 16h4"/><path d="M13 5h8"/><path d="M18 3l3 2-3 2"/>`)
	iconExportVideo = strokeIcon(`<path d="M20 10V6a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h6M3 9h17M9 4 6 9m9-5-3 5M14 20l7-7m-6 0h6v6"/>`)
	iconQuickExport = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M3 9h18M9 4 6 9m9-5-3 5M13 11.5l-3.2 3.4h4.4L11 18"/>`)
	iconCopyTitle   = strokeIcon(`<path d="M8 4h10a2 2 0 0 1 2 2v10"/><rect x="4" y="8" width="12" height="12" rx="2"/><path d="M7.5 12h5"/><path d="M7.5 15.5h5"/>`)
	iconCopyArtists = strokeIcon(`<circle cx="8" cy="8" r="3"/><path d="M3 19.5c0-2.8 2.2-4.5 5-4.5s5 1.7 5 4.5"/><path d="M15 8h6"/><path d="M15 12h6"/><path d="M15 16h4"/>`)

	iconSavedLyrics    = strokeIcon(`<path d="M4 4h7v16l-3.5-2.5L4 20z"/><path d="M14 8h6"/><path d="M14 12h6"/><path d="M14 16h4"/>`)
	iconLyricsManager  = strokeIcon(`<path d="M4 6h4"/><circle cx="10.5" cy="6" r="2"/><path d="M12.5 6H20"/><path d="M4 12h10"/><circle cx="16" cy="12" r="2"/><path d="M18 12h2"/><path d="M4 18h2"/><circle cx="8" cy="18" r="2"/><path d="M10 18h10"/>`)
	iconVideoProjects  = strokeIcon(`<path d="M4 4h16v4H4z"/><path d="M4 8v10a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M9 4L7 8"/><path d="M14 4l-2 4"/><path d="M19 4l-2 4"/>`)
	iconAddSource      = strokeIcon(`<path d="M6.5 4v4"/><path d="M9.5 4v4"/><path d="M4 8h8v3a4 4 0 0 1-8 0z"/><path d="M8 15v4"/><path d="M17 11v6"/><path d="M14 14h6"/>`)
	iconListeningStats = strokeIcon(`<path d="M3 20V13m4 7V9m4 11v-5M19.8 13.3V3l-5 1.5"/><circle cx="17" cy="13.5" r="2.8"/>`)
	iconFollowLyrics   = strokeIcon(`<path d="M11 6 H20"/><path d="M11 12 H20"/><path d="M11 18 H20"/><path d="M3 12 H7"/><path d="M5 9.8 L7.5 12 L5 14.2"/>`)
	iconSleepTimer     = strokeIcon(`<path d="M10.1 4.6 A8.55 8.55 0 1 0 19.4 13.9 A7.35 7.35 0 0 1 10.1 4.6Z"/><circle cx="17.9" cy="6.1" r="4.2"/><path d="M17.9 4.1v2l1.55 1"/>`)
	iconRemoveRecord   = strokeIcon(`<circle cx="12" cy="12" r="8.5"/><path d="M8.5 12 H15.5"/>`)
	iconExportReport   = strokeIcon(`<path d="M13 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-6M7 16v-3m4 3V9m4 7v-2M15 9l6-6m-5 0h5v5"/>`)
)

var (
	iconRadio          = strokeIcon(`<circle cx="12" cy="12" r="2"/><path d="M16.24 7.76a6 6 0 0 1 0 8.49"/><path d="M7.76 16.24a6 6 0 0 1 0-8.49"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/><path d="M4.93 19.07a10 10 0 0 1 0-14.14"/>`)
	iconTrash          = strokeIcon(`<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`)
	iconThumb          = strokeIcon(`<path d="M7 10v12"/><path d="M15 5.88 14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22H4a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2h2.76a2 2 0 0 0 1.79-1.11L12 2a3.13 3.13 0 0 1 3 3.88Z"/>`)
	iconComment        = strokeIcon(`<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>`)
	iconPlus           = strokeIcon(`<path d="M12 5v14"/><path d="M5 12h14"/>`)
	iconCheck          = strokeIcon(`<path d="m5 12 4 4L19 6"/>`)
	iconX              = strokeIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	iconMore           = fillIcon(`<circle cx="5" cy="12" r="1.9"/><circle cx="12" cy="12" r="1.9"/><circle cx="19" cy="12" r="1.9"/>`)
	iconFullScreen     = strokeIcon(`<path d="M8 3H3v5M16 3h5v5M3 16v5h5M21 16v5h-5"/>`)
	iconExitFullScreen = strokeIcon(`<path d="M3 8h5V3M16 3v5h5M8 21v-5H3M21 16h-5v5"/>`)
)

// iconThumbFill is iconThumb filled, its cuff and hand apart as the outline
// draws them.
var iconThumbFill = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" stroke-width="1.75" stroke-linejoin="round"><path d="M2.9 10.9h2.3v10.2H2.9z"/><path d="M9 10.4 12 2a3.13 3.13 0 0 1 3 3.88L14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22H9z"/></svg>`))

// navIcon is the icon a source names for an entry of the sidebar.
func navIcon(name string) *ui.SVG {
	switch name {
	case "home":
		return iconHome
	case "album":
		return iconAlbum
	case "artist":
		return iconUser
	case "playlist":
		return iconPlaylist
	case "radio":
		return iconRadio
	case "podcast":
		return iconPodcast
	case "chart":
		return iconCharts
	case "calendar":
		return iconCalendar
	case "heart":
		return iconHeart
	case "search":
		return iconSearch
	case "star":
		return iconStar
	}
	return iconNote
}

var (
	iconUpDown   = strokeIcon(`<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>`)
	iconPlug     = strokeIcon(`<path d="M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z"/>`)
	iconLaptop   = strokeIcon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M2 20h20M9 4v1.5a1.5 1.5 0 0 0 1.5 1.5h3A1.5 1.5 0 0 0 15 5.5V4"/>`)
	iconKeyboard = strokeIcon(`<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 9h.1M10 9h.1M14 9h.1M18 9h.1M6 13h.1M10 13h.1M14 13h.1M18 13h.1M8 16h8"/>`)
	iconDatabase = strokeIcon(`<ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5v14a9 3 0 0 0 18 0V5M3 12a9 3 0 0 0 18 0"/>`)
	iconFlask    = strokeIcon(`<path d="M9 3h6M10 3v6.5L4.6 18.2A2 2 0 0 0 6.3 21h11.4a2 2 0 0 0 1.7-2.8L14 9.5V3M7.5 15h9"/>`)
	iconRefresh  = strokeIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36L21 8M21 3v5h-5"/>`)
	iconSettings = strokeIcon(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`)
	// 准星：回到正在播放的封面。
	iconTarget = strokeIcon(`<circle cx="12" cy="12" r="7"/><circle cx="12" cy="12" r="2.2"/><path d="M12 2v3.2"/><path d="M12 18.8V22"/><path d="M2 12h3.2"/><path d="M18.8 12H22"/>`)
	// 四角星加两颗小星，是各家 AI 功能通用的标识，和放射状光芒区分开。
	iconSparkles = strokeIcon(`<path d="M12 3l2 5.9a2 2 0 0 0 1.1 1.1L21 12l-5.9 2a2 2 0 0 0-1.1 1.1L12 21l-2-5.9a2 2 0 0 0-1.1-1.1L3 12l5.9-2a2 2 0 0 0 1.1-1.1z"/><path d="M19 3v4"/><path d="M21 5h-4"/><path d="M5 17v2"/><path d="M6 18H4"/>`)
	iconSleep    = strokeIcon(`<path d="M20.354 15.354A9 9 0 0 1 8.646 3.646 9.003 9.003 0 0 0 12 21a9.003 9.003 0 0 0 8.354-5.646z"/>`)
	iconGlobe    = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18a14 14 0 0 1 0-18z"/>`)
	iconTerminal = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="m7.5 9.5 3 2.5-3 2.5"/><path d="M13 15h3.5"/>`)
	iconSignOut  = strokeIcon(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`)
)
