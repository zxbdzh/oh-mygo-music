const pageSize = 50;
const fields = { v: "1.13.0", c: "OhMyGoMusic", f: "json" };

function fail(code, message) {
  const error = new Error(message);
  error.code = code;
  throw error;
}

function configuration() {
  const server = host.setting("server").replace(/\/+$/, "");
  const user = host.setting("username").trim();
  if (!server.startsWith("https://") || !user) return null;
  // 曲目和收藏跨重启保留，切换服务器或账号不能误播同 ID 的另一首歌。
  return { server, user, scope: host.crypto.md5(JSON.stringify([server, user])) };
}

function session(required = true) {
  const cfg = configuration();
  const raw = cfg && host.credentials.get("login");
  if (raw) {
    const saved = JSON.parse(raw);
    if (saved.server === cfg.server && saved.user === cfg.user) return { ...cfg, key: saved.key };
  }
  if (required) fail("setup", "请在音源设置填写服务器、用户名并保存密码");
  return null;
}

function signature(cfg) {
  const s = host.crypto.randomHex().slice(0, 24);
  return { u: cfg.user, s, t: host.crypto.md5(cfg.key + s) };
}

function endpoint(cfg, method, params) {
  const query = Object.entries({ ...fields, ...params })
    .map(([k, v]) => encodeURIComponent(k) + "=" + encodeURIComponent(v)).join("&");
  return cfg.server + "/rest/" + method + ".view?" + query;
}

async function request(cfg, method, params = {}, signal, optional = false) {
  const url = endpoint(cfg, method, { ...params, ...signature(cfg) });
  const timeout = AbortSignal.timeout(10000);
  let response, data;
  try {
    response = await fetch(url, { redirect: "error", signal: signal ? AbortSignal.any([signal, timeout]) : timeout });
    if (response.ok) data = (await response.json())["subsonic-response"];
  } catch (_) {
    // HTTP 错误可能附带签名地址，服务端也可能在错误消息里回显请求。
    throw new Error(timeout.aborted ? "NAS 请求超时" : "无法读取 NAS 响应，请检查连接、证书和服务器地址");
  }
  const code = Number(data?.error?.code);
  if (response.status === 401 || [40, 41, 42, 43, 44].includes(code)) fail("setup", "NAS 认证失败，请检查账号密码和令牌认证支持");
  if (response.status === 403 || code === 50) fail("unsupported", "NAS 账号无此权限");
  if (optional && ([404, 405, 501].includes(response.status) || [0, 30, 70].includes(code))) return null;
  if (code === 70) fail("unavailable", "NAS 上已找不到该内容");
  if (response.status === 404 || code === 30) fail("unsupported", "NAS 不支持此接口");
  if (!response.ok || data?.status !== "ok") throw new Error("NAS 请求失败，请检查服务状态");
  return data;
}

export async function setCredential({ value, signal }) {
  if (!value) return; // 放弃一次失败的编辑不应清除上次有效凭据。
  const cfg = configuration();
  if (!cfg) fail("setup", "请先填写 HTTPS 服务器地址和用户名");
  await request({ ...cfg, key: value }, "ping", {}, signal);
  if (signal.aborted || configuration()?.scope !== cfg.scope) fail("setup", "连接设置已更改，请重新验证");
  host.credentials.set("login", JSON.stringify({ server: cfg.server, user: cfg.user, key: value }));
}

export async function account() {
  const cfg = session(false);
  if (!cfg) return null;
  await request(cfg, "ping");
  return { id: cfg.scope, name: cfg.user };
}

export async function signIn() {
  return await account() || fail("setup", "请先在音源设置保存密码");
}

export function signOut() { host.credentials.remove("login"); }

function local(cfg, id) {
  return id == null || id === "" ? "" : cfg.scope + ":" + id;
}

function remote(cfg, id) {
  if (!id.startsWith(cfg.scope + ":") || id.length <= cfg.scope.length + 1) fail("unavailable", "此内容不属于当前 NAS 账号");
  return id.slice(cfg.scope.length + 1);
}

function artists(cfg, item) {
  return item.artist ? [{ id: local(cfg, item.artistId), name: item.artist }] : [];
}

function record(cfg, item) {
  return { id: local(cfg, item.id), name: item.name || item.title, artists: artists(cfg, item),
    released: String(item.year || ""), saved: !!item.starred };
}

function songs(cfg, items) {
  return (items || []).filter(s => !s.isVideo && !s.isDir && s.id != null).map(s => ({
    id: local(cfg, s.id), name: s.title, artists: artists(cfg, s),
    album: { id: local(cfg, s.albumId), name: s.album || "" },
    duration: Math.round((s.duration || 0) * 1000), unavailable: !!s.isMissing,
  }));
}

function list(cfg, item) {
  return { id: local(cfg, item.id), name: item.name, owner: item.owner, mine: item.owner === cfg.user,
    fixed: true, description: item.comment, trackCount: item.songCount, tracks: songs(cfg, item.entry) };
}

async function lists(cfg, signal) {
  const data = await request(cfg, "getPlaylists", {}, signal);
  return (data.playlists?.playlist || []).map(p => list(cfg, p));
}

export function playlists() { return lists(session()); }

export async function playlist({ id, signal }) {
  const cfg = session();
  const data = await request(cfg, "getPlaylist", { id: remote(cfg, id) }, signal);
  if (!data.playlist) fail("unavailable", "找不到歌单");
  return list(cfg, data.playlist);
}

export async function album({ id, signal }) {
  const cfg = session();
  const data = await request(cfg, "getAlbum", { id: remote(cfg, id) }, signal);
  if (!data.album) fail("unavailable", "找不到专辑");
  return { album: record(cfg, data.album), tracks: songs(cfg, data.album.song) };
}

export async function artist({ id, signal }) {
  const cfg = session();
  const data = await request(cfg, "getArtist", { id: remote(cfg, id) }, signal);
  if (!data.artist) fail("unavailable", "找不到歌手");
  return { artist: { id, name: data.artist.name }, albums: (data.artist.album || []).map(a => record(cfg, a)) };
}

export function home() { return browse({ page: "albums:0" }); }

export async function browse({ page, signal }) {
  const cfg = session();
  if (page === "playlists") return { title: "歌单", sections: [{ playlists: await lists(cfg, signal) }] };
  if (!/^albums:\d+$/.test(page)) fail("unsupported", "未知页面");
  const offset = Number(page.slice(7));
  const data = await request(cfg, "getAlbumList2", { type: "alphabeticalByName", size: pageSize + 1, offset }, signal);
  const items = data.albumList2?.album || [];
  const sections = [{ albums: items.slice(0, pageSize).map(a => record(cfg, a)) }];
  if (items.length > pageSize) sections.push({ links: [{ title: "下一页", page: "albums:" + (offset + pageSize) }] });
  return { title: "专辑", sections };
}

export async function search({ query, kind, offset, signal }) {
  const cfg = session();
  if (!query.trim()) return {};
  if (kind === "playlists") {
    const matches = (await lists(cfg, signal)).filter(p => p.name.toLowerCase().includes(query.toLowerCase()));
    return { playlists: matches.slice(offset, offset + pageSize), more: matches.length > offset + pageSize };
  }
  const key = { tracks: "song", artists: "artist", albums: "album" }[kind];
  if (!key) return {};
  const params = { query, artistCount: 0, songCount: 0, albumCount: 0 };
  params[key + "Count"] = pageSize + 1;
  params[key + "Offset"] = offset;
  const data = await request(cfg, "search3", params, signal);
  const rows = data.searchResult3?.[key] || [];
  const items = rows.slice(0, pageSize);
  const result = { more: rows.length > pageSize };
  if (kind === "tracks") result.tracks = songs(cfg, items);
  if (kind === "albums") result.albums = items.map(a => record(cfg, a));
  if (kind === "artists") result.artists = items.map(a => ({ id: local(cfg, a.id), name: a.name }));
  return result;
}

async function starred(cfg, signal) {
  const data = await request(cfg, "getStarred2", {}, signal);
  return data.starred2 || {};
}

export async function liked({ offset, signal }) {
  const cfg = session();
  const tracks = songs(cfg, (await starred(cfg, signal)).song);
  return { tracks: tracks.slice(offset, offset + pageSize), total: tracks.length, more: tracks.length > offset + pageSize };
}

export async function isLiked({ ids, signal }) {
  const cfg = session();
  const saved = new Set(((await starred(cfg, signal)).song || []).map(s => local(cfg, s.id)));
  const result = {};
  for (const id of ids) result[id] = saved.has(id);
  return result;
}

export async function savedAlbums({ offset, signal }) {
  const cfg = session();
  const items = (await starred(cfg, signal)).album || [];
  return { albums: items.slice(offset, offset + pageSize).map(a => record(cfg, a)), more: items.length > offset + pageSize };
}

export async function like({ id, on, signal }) {
  const cfg = session();
  await request(cfg, on ? "star" : "unstar", { id: remote(cfg, id) }, signal);
}

export async function saveAlbum({ id, on, signal }) {
  const cfg = session();
  await request(cfg, on ? "star" : "unstar", { albumId: remote(cfg, id) }, signal);
}

export async function stream({ id, signal }) {
  const cfg = session();
  const params = { id: remote(cfg, id) };
  const { song } = await request(cfg, "getSong", params, signal);
  if (!song || song.isMissing || song.isVideo) fail("unavailable", "此曲目无法播放");
  const suffix = (song.suffix || "").toLowerCase();
  const raw = ["mp3", "flac", "ogg", "wav", "m4a", "aac"].includes(suffix);
  params.format = raw ? "raw" : "mp3";
  return { url: endpoint(cfg, "stream", params), type: raw ? suffix : "mp3", privateQuery: signature(cfg) };
}

export async function lyrics({ id, signal }) {
  const cfg = session();
  const params = { id: remote(cfg, id) };
  const data = await request(cfg, "getLyricsBySongId", params, signal, true);
  const entries = (data?.lyricsList?.structuredLyrics || []).filter(e => e.line?.length);
  const timed = entries.find(e => e.synced && e.line.every(l => Number.isFinite(l.start)));
  if (timed) return { lines: timed.line.map(l => ({ start: Math.max(0, l.start - (timed.offset || 0)), text: l.value })) };
  if (entries.length) return { lrc: entries[0].line.map(l => l.value).join("\n") };
  const { song } = await request(cfg, "getSong", params, signal);
  if (!song?.title || !song.artist) return {};
  const legacy = await request(cfg, "getLyrics", { title: song.title, artist: song.artist }, signal, true);
  return { lrc: legacy?.lyrics?.value || "" };
}
