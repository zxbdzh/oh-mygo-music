// 导航与标签页共用小尺寸字形，避免重复维护一套路径。
export function AppIcon(props: { size?: number; class?: string }) {
  return <img src="/favicon.svg" alt="" class={props.class} width={props.size ?? 32} height={props.size ?? 32} />
}
