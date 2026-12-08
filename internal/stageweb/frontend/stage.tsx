import { frameCount, sleepStage, wakeStage } from './frames';
import { snapshotSoftwareBackdrop } from './backdrop';
import 'pixi.js/unsafe-eval';
import React from 'react';
import { createRoot } from 'react-dom/client';
import { motionValue } from 'framer-motion';
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import zh from '../src/i18n/locales/zh-CN';
import en from '../src/i18n/locales/en';
import VisualizerRenderer from '../src/components/visualizer/VisualizerRenderer';
import { PreviewBottomBarOffsetContext } from '../src/components/floating-player/PlayerBottomBarLayoutContext';
import { PLAYER_BOTTOM_BAR_BASE_OFFSET_PX, resolveUnscaledSubtitleBarOffset } from '../src/utils/playerBottomBarLayout';
import { getVisualizerTuning } from '../src/components/visualizer/tuningRegistry';
import { annotateLyricLines } from '../src/utils/lyrics/renderHints';
import { buildTimedWords } from '../src/utils/lyrics/estimatedLineTiming';
import { applyDetectedChorusEffects } from '../src/utils/lyrics/chorusEffects';
import { applyAutoWordSegmentation, loadIcuFolia } from '../src/utils/lyrics/icuFolia';
import { findLatestActiveLineIndex } from '../src/utils/appPlaybackHelpers';
import type { Line, Theme, VisualizerMode, VisualizerBackgroundMode } from '../src/types';
import './stage.css';
import { getVisualizerRegistryEntry } from '../src/components/visualizer/registry';
import { getVisualizerBackgroundRegistryEntry } from '../src/components/visualizer/backgrounds/registry';
import { getBackgroundTunings } from '../src/components/visualizer/tuningRegistry';
import { useVisualizerSettingsStore } from '../src/stores/useVisualizerSettingsStore';
import { useVisualizerAssetStore } from '../src/stores/useVisualizerAssetStore';
import { useAppPreferences } from '../src/hooks/useAppPreferences';

// 只有此文档得到宿主产生的随机令牌，隔离的网页背景无权发送操作。
const token = location.hash.slice(1);
const instance = Number(new URLSearchParams(location.search).get('instance'));
function softwareRenderer() {
  const gl=document.createElement('canvas').getContext('webgl');
  if (!gl) return true;
  const info=gl.getExtension('WEBGL_debug_renderer_info');
  const name=info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : '';
  gl.getExtension('WEBGL_lose_context')?.loseContext();
  return /swiftshader|llvmpipe|software|basic render|warp/i.test(name);
}
const software=softwareRenderer();
Object.assign(globalThis,{mygoSoftwareStage:software});
if (software) document.documentElement.dataset.software='1';
const tell = (action: string, value?: unknown) => token
  ? fetch(`../action/${token}`, { method: 'POST', body: JSON.stringify({ action, value, instance, epoch: scene?.epoch }) }).catch(() => {})
  : Promise.resolve();
await i18n.use(initReactI18next).init({ lng: 'zh-CN', fallbackLng: 'en', resources: { 'zh-CN': { translation: zh }, en: { translation: en } }, interpolation: { escapeValue: false } });
await Promise.all([400,500].map(w=>document.fonts.load(`${w} 24px "Folia Noto Serif SC"`)));
const failure = (error: unknown) => {
  const message = error instanceof Error ? error.message : String(error);
  document.documentElement.dataset.stageError = message;
  void tell('error', message);
};
const root = createRoot(document.getElementById('stage')!, { onUncaughtError: failure });
const currentTime = motionValue(0);
const power = motionValue(0);
const bands = {
  bass: motionValue(0), lowMid: motionValue(0), mid: motionValue(0),
  vocal: motionValue(0), treble: motionValue(0), spectrum: motionValue(new Uint8Array(24)),
};
type Scene = {
  epoch: number; seed: string; mode: VisualizerMode; bg: VisualizerBackgroundMode; url: string;
  title: string; artist: string; album: string; cover: string; lines?: (Line & {sourceWordTiming?:boolean})[]; duration: number;
  theme: Theme; light: boolean; reduced: boolean; lang: string; subtitle: boolean;
  tuning?: Record<string, unknown>; bgTuning?: Record<string, unknown>; fontScale: number; loading: boolean;
  settings?: boolean;
  beatMode?:string; analysisKey?:string; audio?:string; modelsReady?:boolean;
};
type Clock = { epoch: number; pos: number; media?:number; mix?:number; rate: number; playing: boolean; levels?: number[] };
let scene: Scene | null = null;
let clock: Clock | null = null;
let chromeHidden = false;
let subtitleBarOffset = PLAYER_BOTTOM_BAR_BASE_OFFSET_PX;

function seekLyric(seconds: number) {
  if (token) void tell('seek', seconds);
  else if (window.parent !== window) {
    // 分享播放器只监听当前同源舞台的文档，回听时间无需经过服务端。
    document.dispatchEvent(new CustomEvent('oh-stage-seek', { detail: seconds }));
  }
}

function setPlayerChrome(hidden: boolean, height: number) {
  // 分享播放条可因换行、安全区或错误提示增高，按实测高度在其上方留 8px。
  const offset = resolveUnscaledSubtitleBarOffset(1, 0, height + 8);
  if (chromeHidden === hidden && subtitleBarOffset === offset) return;
  chromeHidden = hidden;
  subtitleBarOffset = offset;
  if (clock) { wakeStage(clock.playing); paint(); }
}

let lines: Line[] = [];
let origin = 0;
let frame = 0;
let shown = -2;
let revision = 0;
let backgroundKey='';
let backdrop:Awaited<ReturnType<typeof snapshotSoftwareBackdrop>>;
let workspace: 'style' | 'background' = 'style';
function AssetSources() {
  // 复用上游从 IndexedDB 恢复用户选图、建立和释放 blob URL 的生命周期。
  useAppPreferences();
  React.useEffect(()=>useVisualizerAssetStore.subscribe((a,b)=>{
    if(a.monetBackgroundImage!==b.monetBackgroundImage || a.monetPortraitImage!==b.monetPortraitImage ||
       a.cappellaCustomEmojiImages!==b.cappellaCustomEmojiImages || a.cappellaCustomAvatarImages!==b.cappellaCustomAvatarImages) paint();
  }),[]);
  return null;
}
let beats:typeof import('./beats')|undefined;
let outgoing:{scene:Scene;lines:Line[];pos:number;at:number}|undefined;
const outgoingTime=motionValue(0),mixProgress=motionValue(0);

function paint() {
  if (!scene || !clock) return;
  const t = scene.theme;
  const url = scene.url && /^https:\/\//i.test(scene.url) ? scene.url : '';
  document.body.style.backgroundColor = t.backgroundColor;
  document.documentElement.style.setProperty('--stage-fg',t.primaryColor);
  document.documentElement.style.setProperty('--stage-mat',t.backgroundColor);
  const tuning = getVisualizerTuning(scene.mode);
  const values = tuning && scene.tuning ? tuning.storage.read(scene.tuning) : tuning?.defaults;
  const b = getBackgroundTunings().find(b => b.mode === scene!.bg);
  const bgTuning = b && scene.bgTuning ? b.storage.read(scene.bgTuning) : b?.defaults;
  const assets=useVisualizerAssetStore.getState();
  const background = { mode: scene.bg, transparent:!!backdrop, customImage: assets.monetBackgroundImage, common: { useCoverColorBg: true }, ...(b ? { [b.mode]:{tuning:bgTuning} } : {}), url: {
    selectedId: url ? 'custom' : null, items: url ? [{ id: 'custom', url, note: '' }] : [],
  }};
  const persist = (target: string, patch: object) => {
    if (!scene) return;
    const isBG = target.startsWith('bg:');
    const adapter = isBG ? b : tuning;
    if (!adapter) return;
    const key = isBG ? 'bgTuning' : 'tuning';
    const held = scene[key] ? adapter.storage.read(scene[key]) : adapter.defaults;
    scene[key] = adapter.storage.merge(held, patch);
    void tell('tuning', { target, value: scene[key] });
    paint();
  };
  const settingsProps = { t: i18n.t.bind(i18n), isDaylight: scene.light, theme:t,
    controlCardBg: scene.light ? 'bg-black/5' : 'bg-white/5', rangeInputClass: 'w-full', settings:useVisualizerSettingsStore.getState() };
  const cn = scene.lang.startsWith('zh');
  const old=outgoing;
  const handoff=old && clock.mix!==undefined ? { progress:mixProgress, seed:scene.seed, songTitle:scene.title,songArtist:scene.artist,songAlbum:scene.album,coverUrl:scene.cover,theme:t,lines,currentTime,currentLineIndex:shown } : undefined;
  const withBackdrop=backdrop && !['still','metaphor','machi'].includes(scene.mode);
  root.render(<>{withBackdrop && <div className="frozen-background">{backdrop!.map((s,i)=>s&&<img key={i} src={s.src} style={{opacity:s.opacity,mixBlendMode:s.mix as React.CSSProperties['mixBlendMode']}} />)}</div>}
    <PreviewBottomBarOffsetContext.Provider value={subtitleBarOffset}>
    <VisualizerRenderer mode={scene.mode} currentTime={handoff?outgoingTime:currentTime} currentLineIndex={handoff?findLatestActiveLineIndex(old!.lines,outgoingTime.get()):shown}
    duration={scene.duration} lines={handoff?old!.lines:lines} theme={handoff?old!.scene.theme:t} subtitleTheme={t} audioPower={power} audioBands={bands}
    seed={handoff?old!.scene.seed:scene.seed} songTitle={handoff?old!.scene.title:scene.title} songArtist={handoff?old!.scene.artist:scene.artist} songAlbum={scene.album} songHandoff={handoff}
    coverUrl={scene.cover || undefined} isDaylight={scene.light} paused={!clock.playing}
    staticMode={scene.reduced} backgroundStaticMode={scene.reduced || software} animateStyleSwitch={!software}
    showText subtitleContentMode={scene.subtitle ? 'translation' : 'none'} hideTranslationSubtitle={!scene.subtitle}
    showSubtitleTranslation={scene.subtitle} showHarmonySubtitle isPlayerChromeHidden={chromeHidden}
    lyricsFontScale={scene.fontScale || 1} visualizerTunings={values ? { [scene.mode]: values } : {}}
    background={background} onVisualizerTuningChange={patch => persist(scene!.mode,patch)}
    monetPortraitImage={assets.monetPortraitImage} cappellaCustomEmojiImages={assets.cappellaCustomEmojiImages}
    cappellaCustomAvatarImages={assets.cappellaCustomAvatarImages}
    onLyricLineSeek={seekLyric} />
    </PreviewBottomBarOffsetContext.Provider>
    {!lines.length && <div className="empty">{scene.loading ? (cn?'正在载入歌词…':'Loading lyrics…') : (cn?'暂无歌词，欣赏音乐吧':'No lyrics. Enjoy the music.')}</div>}
    {scene.settings && <aside className="options" aria-label={cn?'样式设置':'Style settings'}>
      <nav>
        <button onClick={()=>{workspace='style';paint();}}>{cn?'歌词样式':'Lyrics'}</button>
        <button onClick={()=>{workspace='background';paint();}}>{cn?'背景':'Background'}</button>
        <button onClick={()=>void tell('settings-close')}>{cn?'完成':'Done'}</button>
      </nav>
      <React.Suspense fallback={null}>
      {workspace === 'style' ? getVisualizerRegistryEntry(scene.mode).renderSettingsPanel?.({
        ...settingsProps,tuning:values,onTuningChange:p=>persist(scene!.mode,p),
      }) : getVisualizerBackgroundRegistryEntry(scene.bg).renderSettingsPanel?.({
        ...settingsProps,config:background,actions:{customImage:{
          onUpload: settingsProps.settings.handleUploadMonetBackgroundImage, onClear:settingsProps.settings.handleClearMonetBackgroundImage,
          isLoading:assets.isLoadingMonetBackgroundImage,
        },[scene.bg]:{onTuningChange:(p:object)=>persist('bg:'+scene!.bg,p)}},
      })}
      </React.Suspense>
    </aside>}<AssetSources /></>);
}

function sample(force = false) {
  if (!scene || !clock) return;
  const pos = clock.pos + (clock.playing ? (performance.now() - origin) * clock.rate / 1000 : 0);
  currentTime.set(pos);
  if(outgoing) outgoingTime.set(outgoing.pos + (clock.playing?(performance.now()-outgoing.at)*clock.rate/1000:0));
  beats?.clockBeatStage(pos-clock.pos+(clock.media??clock.pos),clock.playing);
  const index = findLatestActiveLineIndex(lines, pos);
  if (index !== shown || force) {
    shown = index;
    paint();
  }
}
function tick() {
  frame = 0;
  sample();
  if (clock?.playing && !document.hidden) frame = requestAnimationFrame(tick);
}
function setClock(next: Clock, force = false) {
  if (!scene || next.epoch !== scene.epoch) return;
  const toggled = clock?.playing !== next.playing;
  const repositioned = !clock || Math.abs(currentTime.get()-next.pos) > 0.12;
  if (toggled || force || repositioned) wakeStage(next.playing);
  clock = next;
  origin = performance.now();
  const s = next.levels || [];
  const avg = (lo: number, hi: number) => {
    let v = 0;
    for (let i = lo; i < hi; i++) v += s[i] || 0;
    return v * 255 / (hi - lo);
  };
  bands.bass.set(avg(0, 5)); bands.lowMid.set(avg(5, 9)); bands.mid.set(avg(9, 14));
  bands.vocal.set(avg(13, 18)); bands.treble.set(avg(18, 24)); power.set(avg(0, 24));
  bands.spectrum.set(Uint8Array.from(s, n => Math.round(n * 255)));
  if (!next.playing && repositioned && scene) scene={...scene,theme:{...scene.theme}};
  sample(force || toggled || (!next.playing && repositioned));
  if (next.playing && !frame && !document.hidden) frame = requestAnimationFrame(tick);
  if (!next.playing && frame) { cancelAnimationFrame(frame); frame = 0; }
}
function update(next: Scene | null, anchor: Clock) {
  const finished=outgoing && anchor.mix===undefined;
  if(finished)outgoing=undefined;
  if(anchor.mix!==undefined)mixProgress.set(anchor.mix);
  if (next) {
    if(scene && next.epoch!==scene.epoch && next.mode==='monet' && anchor.mix!==undefined){
      outgoing={scene,lines,pos:currentTime.get(),at:performance.now()};outgoingTime.set(currentTime.get());
    }
    scene = next;
    const bgKey=JSON.stringify([next.epoch,next.cover,next.bg,next.theme.backgroundColor,next.theme.accentColor,next.bgTuning,next.light]);
    if(bgKey!==backgroundKey){
      backgroundKey=bgKey;backdrop=undefined;
      if(software && next.bg==='latent')void snapshotSoftwareBackdrop(document.getElementById('stage')!,()=>backgroundKey===bgKey).then(img=>{
        if(img && backgroundKey===bgKey){backdrop=img;paint();}
      });
    }
    if(!next.beatMode && beats)beats.clearBeatStage();
    scene.theme={...scene.theme,fontFamilyStack:['獅尾四季春加糖SC','Folia Noto Serif SC']};
    if (next.beatMode || beats) void import('./beats').then(module=>{
      if(scene!==next)return;beats=module;return module.updateBeatStage(next,tell);
    }).catch(error=>{if(error?.name!=='AbortError' && scene===next)void tell('analysis-unavailable');});
    if (next.lines !== undefined) {
      const id = ++revision;
      const lyric = { lines: annotateLyricLines(next.lines.map(l=>l.sourceWordTiming===false
        ? {...l,words:buildTimedWords(l.fullText,l.startTime,l.endTime)} : l)) };
      const lrc = lyric.lines.map(l => `[00:00.00]${l.fullText}`).join('\n');
      const tagged = applyDetectedChorusEffects(lyric, lrc, () => 0.5);
      lines = tagged.lines;
      void loadIcuFolia().then(ready => {
        if (ready && revision === id) { lines = applyAutoWordSegmentation(tagged)?.lines || tagged.lines; sample(true); }
      });
    }
    if (i18n.language !== next.lang) void i18n.changeLanguage(next.lang);
  }
  setClock(anchor, !!next || !!finished);
  return true;
}
function hide() {
  revision++;
  backgroundKey='';backdrop=undefined;
  beats?.clearBeatStage();outgoing=undefined;
  scene = null; clock = null; lines = []; shown = -2;
  if (frame) cancelAnimationFrame(frame);
  frame = 0; root.render(null); sleepStage();
}
document.addEventListener('visibilitychange', () => {
  if (document.hidden && frame) { cancelAnimationFrame(frame); frame = 0; }
  if (!document.hidden && clock?.playing && !frame) tick();
});
window.addEventListener('error', e => { if(e.error) failure(e.error); });
window.addEventListener('keydown', e => {
  if (e.target instanceof HTMLInputElement || e.repeat) return;
  if (e.code === 'Space' || e.key === 'Escape') {
    e.preventDefault(); e.stopPropagation(); void tell(e.code === 'Space' ? 'toggle' : 'back');
  }
});
Object.assign(window, { ohStage: { update, hide, setPlayerChrome, frames: frameCount, position: () => currentTime.get(), index: () => shown } });
void tell('ready');
