import { System } from "@/mygo";

import { call } from "./ipc";

/**
 * 系统能力：原来由 Tauri 插件提供，现在由 Go 侧 System 服务提供。
 * 组件只依赖这里，不直接依赖生成的 src/mygo.ts。
 */

/** 用默认浏览器打开链接（Go 侧只放行 http / https） */
export const openUrl = (url: string) => call(System.openExternal(url));

/** 写入剪贴板 */
export const writeText = (text: string) => call(System.copyText(text));

/** 应用版本号，取自 mygo.config.ts */
export const getVersion = () => call(System.version());

/** 是否已设置开机自启 */
export const isAutostartEnabled = () => call(System.openAtLogin());

/** 开启 / 关闭开机自启；开发版会被 Go 侧拒绝 */
export const setAutostart = (on: boolean) => call(System.setOpenAtLogin(on));

/** 外观：跟随系统 / 浅色 / 深色 */
export type ThemeSource = "system" | "light" | "dark";

/** 当前外观 */
export const getTheme = () => call(System.theme()) as Promise<ThemeSource>;

/** 切换外观；页面经 prefers-color-scheme 跟随，见 index.html */
export const setTheme = (theme: ThemeSource) => call(System.setTheme(theme));

/** 关闭主窗口时：缩到托盘（映射继续运行）/ 退出 */
export type CloseAction = "tray" | "quit";

/** 当前的关闭行为，未设置过时为退出 */
export const getCloseAction = () => call(System.closeAction()) as Promise<CloseAction>;

/** 设置关闭行为，下次关窗即生效 */
export const setCloseAction = (action: CloseAction) => call(System.setCloseAction(action));
