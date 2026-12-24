package resources

import _ "embed"

// Icon 与安装包共用同一份原图，避免界面维护另一套近似标识。
//
//go:embed icon.png
var Icon []byte

// SmallIcon 使用加粗字形，供托盘、侧栏和分享卡缩放。
//
//go:embed icon-small.png
var SmallIcon []byte

// Apple Music https://apps.apple.com/cn/app/id1108187390
//
//go:embed apple-music.png
var AppleMusicIcon []byte

// 番茄小说 https://apps.apple.com/cn/app/id1468454200
//
//go:embed fanqie-novel.png
var FanqieNovelIcon []byte

//go:embed SourceHanSerifCN-SemiBold.otf
var TitleFont []byte

//go:embed SourceHanSerif-LICENSE.txt
var TitleFontLicense string
