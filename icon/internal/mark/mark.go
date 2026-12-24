// Package mark keeps the two optical sizes of the Oh MyGo Music mark together.
package mark

import (
	"image"
	"image/draw"

	"github.com/egoist/mygo/ui"
)

// 桌面与网页使用瓷白圆角底；Icon Composer 自己裁切，底色铺满画布。
const (
	Porcelain = `<rect width="640" height="640" fill="#FDFDFE"/>`
	Tile      = `<rect width="640" height="640" rx="142" fill="#FDFDFE"/>`
	Letters   = `<path transform="translate(62 85)" fill="#101419" fill-rule="evenodd" d="M 33 261 C 33 169 101 98 194 98 C 236 98 273 114 292 144 C 292 83 291 67 260 62 C 284 59 307 51 333 40 C 319 62 321 88 321 248 C 338 220 358 204 389 204 C 420 204 437 222 437 253 C 437 283 434 314 434 349 C 434 392 447 417 474 403 C 462 421 423 419 405 386 C 392 361 372 343 346 343 C 292 343 247 402 167 402 C 86 402 33 346 33 261 Z
       M 81 244 C 81 332 126 393 184 393 C 239 393 285 326 285 248 C 285 166 240 107 181 107 C 123 107 81 168 81 244 Z
       M 254 373 C 312 334 357 318 399 351 L 400 267 C 400 238 390 225 368 225 C 342 225 325 247 318 275 C 307 316 288 348 254 373 Z"/>`
	Dot = `<path transform="translate(62 85)" fill="#59C3FA" d="M 485 390 L 508 390 L 504 412 L 481 412 Z"/>`

	// 标准稿的细线和句点在 16–32 像素会消失，小图单独加粗并扩大句点。
	Small = `<path transform="translate(49 94)" fill="#101419" fill-rule="evenodd" d="M 20 258 C 20 154 98 82 188 82 C 224 82 251 92 274 110 C 274 80 265 67 237 60 L 237 52 C 271 48 305 36 346 20 C 336 54 336 77 336 207 C 352 192 371 185 393 185 C 433 185 453 211 453 252 L 451 355 C 451 390 463 396 477 392 L 478 410 C 451 430 415 419 394 388 C 378 368 364 360 345 360 C 295 360 251 417 165 417 C 77 417 20 347 20 258 Z
       M 86 241 C 86 329 126 384 181 384 C 230 384 275 327 275 251 C 275 176 235 116 182 116 C 126 116 86 167 86 241 Z
       M 291 341 C 330 321 361 318 393 330 L 394 267 C 394 240 383 229 367 229 C 350 229 337 246 330 271 C 323 297 311 318 291 341 Z"/>
<path transform="translate(49 94)" fill="#59C3FA" d="M 500 362 L 557 362 L 548 420 L 491 420 Z"/>`
)

func SVG(body string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 640">` + "\n" + body + "\n</svg>\n")
}

// Template 仅保留字形和句点的透明度，菜单栏由 macOS 统一着色。
func Template(size int) *image.NRGBA {
	mask := ui.MustParseSVG(SVG(Small)).Image(size, size, nil)
	icon := image.NewNRGBA(mask.Bounds())
	draw.DrawMask(icon, icon.Bounds(), image.Black, image.Point{}, mask, image.Point{}, draw.Src)
	return icon
}
