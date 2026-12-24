<div align="center">

<img src=".github/assets/readme/banner-en.png" width="100%" alt="Oh MyGo Music: Press play. Feel more." />

# Oh MyGo Music

**Press play. Feel more.**

Add a local music folder, play a track and follow the lyrics.<br />
For podcasts, radio or streaming playlists, install a plugin and switch sources.

[简体中文](README.md) · **English**

[Download](https://github.com/zxbdzh/oh-mygo-music/releases/latest) · [Features](#current-experience) · [Quick start](#quick-start) · [Release notes](https://github.com/zxbdzh/oh-mygo-music/releases) · [FAQ](#faq)

[![Release](https://img.shields.io/github/v/release/zxbdzh/oh-mygo-music?style=flat-square&color=ef4452&label=release)](https://github.com/zxbdzh/oh-mygo-music/releases/latest)
[![Windows](https://img.shields.io/badge/Windows-x64%20%7C%20ARM64-242428?style=flat-square)](#download)
[![Go](https://img.shields.io/badge/Go-native%20UI-242428?style=flat-square&logo=go&logoColor=white)](https://github.com/egoist/mygo)
[![License](https://img.shields.io/badge/license-AGPL--3.0-242428?style=flat-square)](LICENSE)
[![GitHub stars](https://img.shields.io/github/stars/zxbdzh/oh-mygo-music?style=flat-square&color=ef4452)](https://github.com/zxbdzh/oh-mygo-music/stargazers)

</div>

> Based on [egoist / MyGo Music](https://github.com/egoist/mygo-music), with ongoing improvements and extensions to the native desktop experience. Thank you to the original project and its contributors.

<img src=".github/assets/readme/now-playing.png" width="100%" alt="Now Playing: album art and playback controls on the left, synchronized lyrics on the right." />

<p align="center"><sub>Interface preview. Songs, artists, and artwork are demo data.</sub></p>

## Current experience

See the [release notes](https://github.com/zxbdzh/oh-mygo-music/releases) or [changelog in Chinese](FORK_CHANGELOG.md).

- **Give your music the stage.** Synchronized lyrics, lyric stages, a cover wall, and cover, vinyl, and cassette player styles.
- **Keep listening while you work.** Windows global shortcuts for playback, track changes, volume, mute, liking a song, and showing or hiding the window. Record your own bindings and see shortcut conflicts.
- **Keep your collection close.** Play local audio with tags, artwork, and `.lrc` lyrics. Browse tracks, albums, and artists, and manage playlists and liked songs.
- **Make it your own.** Plugins add music sources, podcasts, stations, and pages. Install them from GitHub, a local folder, or a ZIP file.
- **Take care of the listening details.** Audio caching, fades on pause and seek, loudness normalization, and session restore.
- **Feel at home on the desktop.** A native interface built with Go and [MyGo](https://github.com/egoist/mygo), with tray support and English and Simplified Chinese interfaces.

## Download

**[Get the latest release on GitHub →](https://github.com/zxbdzh/oh-mygo-music/releases/latest)**

Current releases include **macOS DMGs for Apple Silicon and Intel**, alongside **Windows x64 and ARM64** installers. macOS packages are not notarized by Apple, so the first launch may require confirmation in System Settings. Check the latest release page for available platforms, architectures, and versions.

| Your device | Choose on the release page |
| --- | --- |
| Apple Silicon Mac | A `.dmg` containing `arm64` |
| Intel Mac | A `.dmg` containing `amd64` |
| Most Intel / AMD Windows PCs | An `.exe` installer containing `amd64`, or the matching `.tar.gz` archive |
| Windows on ARM | An `.exe` installer containing `arm64`, or the matching `.tar.gz` archive |

If you are switching from the original project, install Oh MyGo Music manually first. Subsequent updates come from this repository.

## Quick start

1. **Install the player.** Pick the installer for your device above.
2. **Add music.** In the sidebar, open **Plugins → Local Files → Add Folder…**, choose your music folder, let it scan, and return to the main view to play a track. For another music source, install and enable its plugin in **Plugins**, complete any sign-in or configuration, then switch to that source in the main view.
3. **Make playback easier.** Enable global shortcuts in **Settings → Shortcuts**, then customize the bindings to suit you.

Global shortcuts are off by default. Once enabled, they work while the player is running, including when its window is hidden. They stop working when you quit the app.

<details>
<summary><strong>Default shortcuts</strong></summary>

| Action | Default shortcut |
| --- | --- |
| Play / pause | `Ctrl + Alt + P` |
| Previous / next track | `Ctrl + Alt + ←` / `Ctrl + Alt + →` |
| Volume up / down | `Ctrl + Alt + ↑` / `Ctrl + Alt + ↓` |
| Mute / restore volume | `Ctrl + Alt + M` |
| Like / unlike | `Ctrl + Alt + L` |
| Show / hide the window | `Ctrl + Alt + H` |

Disable individual bindings, record new ones, or restore the defaults.

</details>

## The same song, a different way to listen

<img src=".github/assets/readme/player-styles.png" width="100%" alt="Three player styles: album cover, vinyl turntable, and cassette." />

From immersive lyrics to a retro player, give a familiar song a different atmosphere.

<details>
<summary><strong>Explore the playlist view</strong></summary>

<img src=".github/assets/readme/playlist-en.png" width="100%" alt="Light playlist view with navigation, playlist artwork, a track list, and playback controls." />

</details>

## Coding assistants

Open **Settings → Coding Agents** and enable **Let Coding Agents Play Music** to connect a trusted [MCP](https://modelcontextprotocol.io) client. In a new session, ask “What’s playing?” The client can also change the queue, read lyrics, like tracks and create playlists. Turn off the setting to disable access.

For manual setup, use **Other Agents → Copy JSON** and merge the entry into the client’s MCP configuration. It includes the path to your installed player.

## Plugins

Open **Plugins** in the sidebar, select **Installed** and click **+** to install a plugin from GitHub, a local folder, or a ZIP file. Plugins can provide accounts, search, playlists, lyrics, podcasts, stations, and more. Available features depend on each plugin.

The [original project's plugin directory](https://mygo-music.egoist.dev/plugins) is a place to start and is maintained by the original project. Check plugin requirements before installing; see this project's [latest release notes](https://github.com/zxbdzh/oh-mygo-music/releases/latest) for compatibility information.

Building a plugin? Start with the [demo plugin](examples/demo-plugin). The [plugin development reference](PLUGIN_DEVELOPMENT.md) covers APIs, setting controls, translations, permissions, and publishing.

<details>
<summary><strong>Supported audio formats</strong></summary>

MP3, FLAC, Ogg Vorbis, WAV, and supported ALAC, FLAC, or AAC audio in `.m4a` / `.aac`. Local tags, album artwork, and `.lrc` lyrics are supported.

</details>

<details>
<summary><strong>Build from source</strong></summary>

See [go.mod](go.mod) for the required Go version.

```bash
git clone https://github.com/zxbdzh/oh-mygo-music.git
cd oh-mygo-music
go tool mygo dev       # Run in development
go tool mygo build     # Build app packages
go test ./internal/... # Run tests
```

See [development instructions](DEVELOPMENT.md) for more on builds and maintaining the podcast transcription runtime.

</details>

## FAQ

<details>
<summary>Do I need an account to play my files?</summary>

No. Open **Plugins → Local Files**, add a music folder, and wait for it to be scanned. A streaming plugin may require a separate sign-in.

</details>

<details>
<summary>I installed a plugin. Why is its music missing?</summary>

Check that it is enabled and configured, then switch to that source in the player. Search, lyrics and playlists depend on the selected plugin.

</details>

<details>
<summary>Setup, archive or delta?</summary>

For a first install, use the Windows `.exe` or Mac `.dmg` for your CPU. A `.delta` is an update from a specific previous version, not a standalone installer.

</details>

## Make it better together

Issues are disabled here. For fixes, documentation or plugin examples, read [Contributing](CONTRIBUTING.md) and check the [open pull requests](https://github.com/zxbdzh/oh-mygo-music/pulls). Leave out credentials, private playlists and music files.

If it makes your daily listening a little better, consider giving it a **Star** and sharing it with another music lover.

## Credits and license

- [egoist / MyGo Music](https://github.com/egoist/mygo-music) — The original player, interface, and plugin ecosystem.
- [MyGo](https://github.com/egoist/mygo) — The native desktop UI framework.
- [folia-major](https://github.com/chthollyphile/folia-major) — The reference for lyric stage animations.
- [mytv-android / myMusic](https://github.com/mytv-android/myMusic) (AGPL-3.0, the same licence as this project) — The reference for the cover wall and some interactions. These referenced and ported parts are used under that licence:
  - Cover wall: the tiled template layout, the 192-cell zoom reflow table (copied as is), the camera and card spring parameters, the expanded card's layout and button feedback, four cover tint levels (Medium by default), Lights Out, the colour transition on song change, and the two-layer glow background;
  - Cover wall information and controls: the queue position and source capsule, the "play next" toast, the bottom settings sheet, back to Now Playing, and Ctrl+wheel zoom anchored at the pointer;
  - Roam: the weight labels (Normal / More often / Most often) and the "source: error" note format;
  - Updates: the multi-mirror update and the switch on a stalled mirror;
  - Earlier versions: the lyric motion styles were once ported from myMusic; they were reverted and are no longer in the current source.

Licensed under **AGPL-3.0**. See [LICENSE](LICENSE).
