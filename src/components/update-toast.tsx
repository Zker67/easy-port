import { useEffect } from "react";
import { toast } from "sonner";
import {
  initUpdates,
  installUpdate,
  openReleases,
  updateLater,
  useUpdates,
} from "@/lib/updates";

const ID = "update";
const CLASS = "update-toast";

/**
 * 右下角的新版本提示，照搬 vibe-atlas 的 update-toast.tsx：
 * 「去更新」原地下载并显示进度，装好后自动重新打开；「稍后」本次运行内不再提示。
 * 没有单独的更新窗口。
 *
 * easy-port 特有：重新打开会断开所有映射，重建的映射链接会变，有映射在跑时写明这一点。
 */
export function UpdateToast({ activeCount }: { activeCount: number }) {
  const update = useUpdates((s) => s.update);
  const later = useUpdates((s) => s.later);

  useEffect(() => {
    void initUpdates();
  }, []);

  useEffect(() => {
    if (!update) return;
    const v = update.available;
    switch (update.phase) {
      case "checking":
        return; // 再次检查时保持当前提示
      case "available":
        if (v === later) {
          toast.dismiss(ID);
          return;
        }
        toast(`发现新版本 ${v}`, {
          id: ID,
          className: CLASS,
          description:
            activeCount > 0
              ? `当前 ${update.version}，更新后自动重新打开；正在运行的 ${activeCount} 条映射会断开，重连后链接会变`
              : `当前 ${update.version}，更新后自动重新打开`,
          duration: Infinity,
          action: {
            label: "去更新",
            onClick: (e) => {
              e.preventDefault(); // 提示留着，用来显示进度
              installUpdate();
            },
          },
          cancel: { label: "稍后", onClick: updateLater },
          closeButton: false,
          onDismiss: updateLater, // 划走也算稍后
        });
        return;
      case "downloading":
        toast.loading(`正在更新到 ${v}`, {
          id: ID,
          className: CLASS,
          description: <DownloadProgress progress={update.progress} />,
          duration: Infinity,
          action: undefined,
          cancel: undefined,
          closeButton: false,
          onDismiss: undefined,
        });
        return;
      case "restarting":
        toast.loading("马上重新打开", {
          id: ID,
          className: CLASS,
          description: `已更新到 ${v}`,
          duration: Infinity,
          action: undefined,
          cancel: undefined,
          closeButton: false,
          onDismiss: undefined,
        });
        return;
      case "failed":
        if (v === later) {
          toast.dismiss(ID);
          return;
        }
        toast.error("更新失败", {
          id: ID,
          className: CLASS,
          description: update.error,
          duration: Infinity,
          action: {
            label: "重试",
            onClick: (e) => {
              e.preventDefault();
              installUpdate();
            },
          },
          // 去 GitHub 手动下载；× 与「稍后」一样
          cancel: {
            label: "去 GitHub",
            onClick: () => {
              openReleases();
              updateLater();
            },
          },
          closeButton: true,
          onDismiss: updateLater, // 关掉或划走
        });
        return;
      default:
        toast.dismiss(ID);
    }
  }, [update, later, activeCount]);

  return null;
}

/** 下载进度：进度条加百分比 */
function DownloadProgress({ progress }: { progress: number }) {
  const pct = Math.min(100, Math.max(0, Math.floor(progress * 100)));
  return (
    <div className="mt-1.5 flex items-center gap-2">
      <div
        role="progressbar"
        aria-label="下载进度"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted"
      >
        <div
          className="h-full rounded-full bg-primary transition-[width] duration-300 ease-out motion-reduce:transition-none"
          style={{ width: `${pct}%` }}
        />
      </div>
      <span className="w-9 text-right text-xs tabular-nums">{pct}%</span>
    </div>
  );
}
