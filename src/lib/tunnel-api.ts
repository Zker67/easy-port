import {
  Cloudflare,
  Tunnels,
  WebConsole,
  type Status as GoTunnelStatus,
  type Tunnel as GoTunnel,
  type View as GoConsoleView,
  type WebStatus as GoWebStatus,
} from "@/mygo";

import { call } from "./ipc";

// 类型定义在 tunnel-types.ts，与 Web 控制台共用一份，避免字段漂移。
// 这里原样转出，调用方 import 路径不变。
export type { SiteInfo, Tunnel, TunnelStatus } from "./tunnel-types";
export { isActive } from "./tunnel-types";

import type { Tunnel, TunnelStatus } from "./tunnel-types";

// 以下类型由 Go 侧结构体生成（src/mygo.ts），这里起回原来的名字，调用方不用改。
export type {
  CloudflareStatus,
  CloudflareRecord as DnsRecord,
  Zone,
  Counts as TunnelCounts,
  EngineStatus,
  Metrics as TunnelMetrics,
  RestoreOutcome,
} from "@/mygo";

/**
 * Go 侧状态是 `{ kind, message? }`，前端用的是判别联合（failed 必带 message）。
 * 在调用层显式转换一次，组件里的 `status.kind === "failed"` 收窄照常可用。
 */
function toStatus<K extends string>(s: { kind: K; message?: string }) {
  return s.kind === "failed"
    ? { kind: "failed" as const, message: s.message ?? "" }
    : { kind: s.kind as Exclude<K, "failed"> };
}

function toTunnel(t: GoTunnel): Tunnel {
  return { ...t, status: toStatus<GoTunnelStatus["kind"]>(t.status) as TunnelStatus };
}

export const tunnelApi = {
  checkEngine: () => call(Tunnels.checkEngine()),

  startupWarning: () => call(Tunnels.startupWarning()),

  /** 建立隧道的最长等待秒数，等待提示引用它以免与 Go 侧硬编码漂移 */
  urlTimeoutSecs: () => call(Tunnels.urlTimeoutSecs()),

  create: (port: number, label?: string, expireMinutes?: number) =>
    call(Tunnels.create(port, label || null, expireMinutes ?? null)).then(toTunnel),

  /** 设定/取消定时关闭；minutes 为 null 表示取消。返回到期时刻 */
  setExpiry: (id: string, minutes: number | null) => call(Tunnels.setExpiry(id, minutes)),

  stop: (id: string) => call(Tunnels.stop(id)),

  remove: (id: string) => call(Tunnels.remove(id)),

  setAutoStart: (id: string, enabled: boolean) => call(Tunnels.setAutoStart(id, enabled)),

  /** 重建标记了自动重连的隧道；拿到的是**新链接**，不是恢复旧链接 */
  restore: () => call(Tunnels.restore()),

  list: () => call(Tunnels.list()).then((items) => items.map(toTunnel)),

  autoStartFlags: () => call(Tunnels.autoStartFlags()),

  /** 修改备注；传 null 或空串即清除。与运行状态无关，随时可改 */
  setLabel: (id: string, label: string | null) => call(Tunnels.setLabel(id, label)),

  /** 覆盖式设置标签；去重与裁空白由 Go 侧完成 */
  setTags: (id: string, tags: string[]) => call(Tunnels.setTags(id, tags)),

  /** 当前用到的全部标签，供筛选栏与输入建议使用 */
  allTags: () => call(Tunnels.allTags()),

  /** 收藏/取消收藏 */
  setFavorite: (id: string, favorite: boolean) => call(Tunnels.setFavorite(id, favorite)),

  /** 归档/取消归档单条；归档只是从映射页隐藏，记录仍在历史页 */
  setArchived: (id: string, archived: boolean) => call(Tunnels.setArchived(id, archived)),

  /** 归档所有已断开/失败的记录，返回归档条数 */
  archiveInactive: () => call(Tunnels.archiveInactive()),

  /** 彻底删除所有已归档的记录，返回删除条数。绑定了自有域名的会先删云端资源 */
  purgeArchived: () => call(Tunnels.purgeArchived()),

  /** 绑定自有域名 sub.<域名>；运行中的会切到新域名重连 */
  bindDomain: (id: string, zoneId: string, sub: string) =>
    call(Tunnels.bindDomain(id, zoneId, sub)).then(toTunnel),

  /** 解绑自有域名并删掉 Cloudflare 上的隧道与 DNS 记录；运行中的改回随机链接 */
  unbindDomain: (id: string) => call(Tunnels.unbindDomain(id)).then(toTunnel),

  counts: () => call(Tunnels.counts()),

  metrics: () => call(Tunnels.metrics()),
};

/**
 * 自有域名的 Cloudflare 账号配置。只在桌面端可用；Token 只进不出。
 */
export const cloudflareApi = {
  status: () => call(Cloudflare.status()),

  /** 校验并加密保存 Token，返回账号下的域名 */
  setToken: (token: string) => call(Cloudflare.setToken(token)),

  /** 移除 Token；仍有绑定时会被拒绝 */
  clearToken: () => call(Cloudflare.clearToken()),

  zones: () => call(Cloudflare.zones()),

  /** 域名下占用主机名的 A / AAAA / CNAME 记录，只读 */
  records: (zoneId: string) => call(Cloudflare.records(zoneId)),
};

/** 与 Go 侧 web.Status 对应 */
export type WebStatus =
  | { kind: "stopped" }
  | { kind: "starting" }
  | { kind: "running" }
  | { kind: "failed"; message: string };

/**
 * 与 Go 侧 web.View 对应。
 *
 * 刻意不含 token 哈希——前端没有任何理由拿到它。
 */
export interface WebConsoleView extends Omit<GoConsoleView, "status"> {
  status: WebStatus;
}

function toView(v: GoConsoleView): WebConsoleView {
  return { ...v, status: toStatus<GoWebStatus["kind"]>(v.status) as WebStatus };
}

/**
 * Web 远程控制台。
 *
 * 这些方法**只在桌面端可用**：Web 端不能改控制台自身的配置，
 * 否则攻破一次即可把 token 改成攻击者的，永久驻留。
 */
export const webApi = {
  status: () => call(WebConsole.status()).then(toView),

  setPort: (port: number) => call(WebConsole.setPort(port)),

  setLabel: (label: string | null) => call(WebConsole.setLabel(label)),

  /** 生成新 token；**明文只在此刻返回一次**，之后只能重新生成 */
  regenerateToken: () => call(WebConsole.regenerateToken()),

  setAutoStart: (enabled: boolean) => call(WebConsole.setAutoStart(enabled)),

  start: () => call(WebConsole.start()).then(toView),

  stop: () => call(WebConsole.stop()),

  /** 启动时按 autoStart 决定是否自动开启，返回是否真的开启了 */
  restore: () => call(WebConsole.restore()),
};
