import { create } from "zustand";

import { events, Updates, type UpdateState } from "@/mygo";

import { call } from "./ipc";
import { openUrl } from "./system";

/**
 * 更新状态，照搬 vibe-atlas 的 src/state/updates.ts。
 *
 * Go 侧经 updateChanged 事件推送每一步（检查、下载进度、重启、失败），
 * 这里跟随它；用 zustand 而不是 TanStack Query，因为数据是推过来的，不是拉的。
 */
interface UpdatesState {
  /** Go 侧的更新状态；加载前为 null */
  update: UpdateState | null;
  /** 用户手动检查失败的原因，没有时为 "" */
  checkError: string;
  /** 用户手动检查的结果是已经最新 */
  upToDate: boolean;
  /** 点了「稍后」的版本，本次运行内不再提示 */
  later: string;
}

export const useUpdates = create<UpdatesState>(() => ({
  update: null,
  checkError: "",
  upToDate: false,
  later: "",
}));

let started = false;

/** 加载更新状态并跟随事件 */
export async function initUpdates() {
  if (started) return;
  started = true;
  events.updateChanged.on((update) => useUpdates.setState({ update }));
  try {
    const update = await call(Updates.state());
    useUpdates.setState({ update });
  } catch {
    // 拿不到时等下一次检查或事件带来
  }
}

/** 用户在设置里手动检查更新 */
export async function checkForUpdates() {
  useUpdates.setState({ checkError: "", upToDate: false, later: "" });
  try {
    const update = await call(Updates.check());
    useUpdates.setState({ update, upToDate: update.phase === "idle" });
  } catch (e) {
    useUpdates.setState({ checkError: String(e) });
  }
}

/** 下载新版本，装好后自动重新打开 */
export function installUpdate() {
  call(Updates.install()).catch((e) =>
    useUpdates.setState({ checkError: String(e) }),
  );
}

/** GitHub 上的所有版本 */
export const RELEASES_URL = "https://github.com/Zker67/easy-port/releases";

/** 打开 GitHub 上的最新版本，手动下载 */
export function openReleases() {
  void openUrl(`${RELEASES_URL}/latest`).catch(() => {});
}

/** 本次运行内不再提示这个版本 */
export function updateLater() {
  useUpdates.setState((s) => ({ later: s.update?.available ?? "" }));
}
