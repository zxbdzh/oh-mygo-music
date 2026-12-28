package app

// 设置侧栏图标：每项一个独立轮廓，缩小到约 17px 时靠外形而非细节区分。
var (
	iconPrefsCommon     = strokeIcon(`<path d="M10.68 5.53L10.68 2.59L13.32 2.59L13.32 5.53A6.6 6.6 0 0 1 15.64 6.50 L15.64 6.50L17.72 4.41L19.59 6.28L17.50 8.36A6.6 6.6 0 0 1 18.47 10.68 L18.47 10.68L21.41 10.68L21.41 13.32L18.47 13.32A6.6 6.6 0 0 1 17.50 15.64 L17.50 15.64L19.59 17.72L17.72 19.59L15.64 17.50A6.6 6.6 0 0 1 13.32 18.47 L13.32 18.47L13.32 21.41L10.68 21.41L10.68 18.47A6.6 6.6 0 0 1 8.36 17.50 L8.36 17.50L6.28 19.59L4.41 17.72L6.50 15.64A6.6 6.6 0 0 1 5.53 13.32 L5.53 13.32L2.59 13.32L2.59 10.68L5.53 10.68A6.6 6.6 0 0 1 6.50 8.36 L6.50 8.36L4.41 6.28L6.28 4.41L8.36 6.50A6.6 6.6 0 0 1 10.68 5.53 Z"/><circle cx="12" cy="12" r="2.75"/>`)
	iconPrefsAppearance = strokeIcon(`<path d="M12 3a9 9 0 1 0 0 18c1.1 0 1.8-.8 1.8-1.7 0-.5-.2-.9-.5-1.2-.3-.3-.5-.7-.5-1.2 0-1 .8-1.7 1.8-1.7H16a5 5 0 0 0 5-5c0-4-4-7.2-9-7.2z"/><path d="M7.5 12v.1M10.3 7.8v.1M14.6 7.8v.1"/>`)
	iconPrefsLayout     = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9 4v16M9 11.5h12"/>`)
	iconPrefsPlayback   = strokeIcon(`<path d="M6 4v5m0 4v7M12 4v9m0 4v3M18 4v3m0 4v9"/><circle cx="6" cy="11" r="2"/><circle cx="12" cy="15" r="2"/><circle cx="18" cy="9" r="2"/>`)
	iconPrefsLyrics     = strokeIcon(`<path d="M3 7h9M3 12h6.5M3 17h8"/><circle cx="16.5" cy="17.5" r="2"/><path d="M18.5 17.5V5.5c1.3 1.4 2.6 2.2 3.5 4.5"/>`)
	iconPrefsMV         = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M10 9.3v5.4l4.6-2.7z"/>`)
	iconPrefsDownloads  = strokeIcon(`<path d="M12 3.5V14m0 0l-4-4m4 4l4-4"/><path d="M4 16v2.5a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V16"/>`)
	iconPrefsBackup     = strokeIcon(`<rect x="3" y="4" width="18" height="5" rx="1.5"/><path d="M5 9v9a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V9M10 13h4"/>`)
	iconPrefsSync       = strokeIcon(`<path d="M4 8h15.5L16 4.5M19.5 8L16 11.5M20 16H4.5L8 12.5M4.5 16L8 19.5"/>`)
	iconPrefsAgents     = strokeIcon(`<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M7.5 9.5l3 2.5-3 2.5M13 14.5h4"/>`)
	iconPrefsPlugins    = strokeIcon(`<path d="M5 5.5H8.5a2.5 2.5 0 1 1 5 0H17A1.5 1.5 0 0 1 18.5 7V10a2.5 2.5 0 1 1 0 5V18A1.5 1.5 0 0 1 17 19.5H5A1.5 1.5 0 0 1 3.5 18V7A1.5 1.5 0 0 1 5 5.5Z"/>`)
	iconPrefsAI         = strokeIcon(`<path d="M10 5.5l1.9 5.6 5.6 1.9-5.6 1.9L10 20.5l-1.9-5.6L2.5 13l5.6-1.9z"/><path d="M18 2.5l.9 2.6 2.6.9-2.6.9-.9 2.6-.9-2.6-2.6-.9 2.6-.9z"/>`)
	iconPrefsUpload     = strokeIcon(`<path d="M20.5 3.5L3.5 10.5l6.7 2.3 2.3 6.7z"/><path d="M10.2 12.8l10.3-9.3"/>`)
	iconPrefsShortcuts  = strokeIcon(`<rect x="2.5" y="6" width="19" height="12" rx="2.5"/><path d="M6.5 10.2v.1M10 10.2v.1M13.5 10.2v.1M17 10.2v.1M8 14.3h8"/>`)
	iconPrefsPrivacy    = strokeIcon(`<path d="M12 3.5l7 2.5v5.3c0 4.3-2.8 7.6-7 9.2-4.2-1.6-7-4.9-7-9.2V6z"/><path d="M9.2 12l2.1 2.1 3.6-3.9"/>`)
	iconPrefsUpdates    = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 16V8.2M12 8.2L8.6 11.6M12 8.2l3.4 3.4"/>`)
	iconPrefsChangelog  = strokeIcon(`<path d="M14 3.5H7a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8.5z"/><path d="M14 3.5v5h5M8.5 13.2h7M8.5 16.8h4.5"/>`)
)
