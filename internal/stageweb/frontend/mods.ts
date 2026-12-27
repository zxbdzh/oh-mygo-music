// 舞台的内置模组：目录名即模组 id，client.mjs 导出 activate(folium)。
// 模组以静态文件随舞台包发布，运行时才逐个载入，不参与打包——这样模组自己
// 引用的相对资源（vendor 库、字体、内嵌页）保持原样可用。市场、签名校验和
// 模组管理面板依赖 Electron，不在这里。
import { visualizersRegistry } from '../src/mods/folium/registries/visualizers';
import { FOLIUM_LYRICS_HELPERS, FOLIUM_THEME_HELPERS } from '../src/mods/folium/sharedHelpers';
import { FOLIUM_ONE_VERSION } from '../src/mods/folium/shared';
import type { FoliumVisualizerDef } from '../src/mods/folium/contract';
import { loadPixi } from '../src/components/visualizer/pixi/loadPixi';

const base = new URL('./mods/', document.baseURI);

// 模组按 Folium 1 的接口写，读到的版本就是它保持不变的 1.x。
const noop = () => {};

// 模组调用 register 时只带一个定义，宿主补上它自己的 id，和上游的 modid:name 命名一致。
// 只填视觉器、主题与歌词这些纯函数，以及少数模组在激活时会读的版本号和日志；
// 存储、弹窗这类要宿主窗口的能力留空，模组都是可选链调用。
const modApi = (modId: string) => ({
	host: { folium: { major: FOLIUM_ONE_VERSION.major, minor: FOLIUM_ONE_VERSION.minor }, folia: null },
	env: { context: 'renderer' },
	log: { debug: noop, info: noop, warn: console.warn, error: console.error },
	loadPixi,
	registries: {
		visualizers: {
			register: (def: FoliumVisualizerDef) => visualizersRegistry.register(modId, {
				...def,
				mount(container, ctx) {
					// Folium 1 的旧名字仍要走宿主的订阅，切换样式时才能一并释放。
					const currentTime = Object.freeze({
						get: ctx.lyricTime.get,
						on: (_event: 'change', listener: (seconds: number) => void) => ctx.onLyricTime(listener),
					});
					return def.mount(container, Object.freeze({ ...ctx, currentTime, subscribe: ctx.onChange }));
				},
			}),
			unregister: (name: string) => visualizersRegistry.unregister(`${modId}:${name}`),
		},
	},
	theme: FOLIUM_THEME_HELPERS,
	lyrics: FOLIUM_LYRICS_HELPERS,
});

// 清单由构建时按目录生成；某个模组写坏了只跳过它，不带掉别的样式。
export async function activateMods() {
	const ids: string[] = await fetch(new URL('manifest.json', base))
		.then(response => response.json())
		.catch(() => []);
	// 本地协议每次请求都要跨进程。并行读取，但仍按清单顺序注册，避免改变样式顺序。
	const clients = await Promise.allSettled(ids.map(id => import(/* @vite-ignore */ new URL(`${id}/client.mjs`, base).href)));
	for (const [index, client] of clients.entries()) {
		const id = ids[index];
		try {
			if (client.status === 'rejected') throw client.reason;
			client.value.default?.(modApi(id));
		} catch (error) {
			console.warn(`[mod] ${id} failed to activate`, error);
		}
	}
}
