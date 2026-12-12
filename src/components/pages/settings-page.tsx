import { useEffect } from "react";
import {
  CircleArrowUp,
  Download,
  ExternalLink,
  Info,
  RefreshCw,
  SlidersHorizontal,
  type LucideIcon,
} from "lucide-react";

import { InfoRow, RowNote } from "@/components/info-row";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Hint } from "@/components/ui/tooltip";
import { useAutostart, useSetAutostart } from "@/hooks/use-autostart";
import { useCloseAction, useSetCloseAction } from "@/hooks/use-close-action";
import {
  useSetUpdateSchedule,
  useUpdateSchedule,
} from "@/hooks/use-update-schedule";
import { Glide } from "@/lib/motion";
import { SEGMENT_GROUP, SEGMENT_PILL, segmentItem } from "@/lib/segmented";
import { openUrl, type CloseAction } from "@/lib/system";
import {
  checkForUpdates,
  initUpdates,
  installUpdate,
  RELEASES_URL,
  useUpdates,
} from "@/lib/updates";
import { cn } from "@/lib/utils";
import type { UpdateCheck } from "@/mygo";

/**
 * 设置页：只放应用级选项。
 *
 * 引擎信息已拆到独立的「引擎」页，这里不再重复。
 * 排版与引擎页对齐——开关一张卡、信息一张卡，不写大段说明文字。
 * 分「常规」「更新」两组；更新一组照搬 vibe-atlas 设置里的「更新」。
 */
export function SettingsPage() {
  const autostart = useAutostart();
  const setAutostart = useSetAutostart();
  const closeAction = useCloseAction();
  const setCloseAction = useSetCloseAction();

  return (
    <div className="space-y-4">
      <GroupTitle icon={SlidersHorizontal} title="常规" />
      <Card>
        <CardContent className="divide-y">
          <div className="flex items-center justify-between gap-4 py-4">
            <div className="min-w-0 space-y-0.5">
              <div className="flex items-center gap-1.5">
                <Label
                  htmlFor="autostart"
                  className="cursor-pointer text-sm font-medium"
                >
                  开机自启
                </Label>
                {/* 两个「自动」容易混，这句必须留：它解释的是两个开关的关系。
                    平时用不到，收进悬停提示，不常驻占一段 */}
                <Hint label="只负责拉起应用。要让映射也自动建立，需在对应映射上开启「下次启动时自动映射」">
                  <button
                    type="button"
                    aria-label="开机自启与自动映射的关系"
                    className="rounded-full text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <Info className="size-3.5" />
                  </button>
                </Hint>
              </div>
              <p className="text-xs text-muted-foreground">
                Windows 登录后自动启动 Easy Port
              </p>
            </div>
            <Switch
              id="autostart"
              checked={autostart.data ?? false}
              disabled={autostart.isPending || setAutostart.isPending}
              onCheckedChange={(v) => setAutostart.mutate(v)}
              aria-label="开机自启"
            />
          </div>

          <div className="flex items-center justify-between gap-4 py-4">
            <div className="min-w-0 space-y-0.5">
              <div className="flex items-center gap-1.5">
                <span className="text-sm font-medium">关闭窗口时</span>
                <Hint label="缩到托盘：窗口藏起来，映射继续运行，单击托盘图标回来、右键可退出。退出：断开所有映射">
                  <button
                    type="button"
                    aria-label="关闭窗口时的两种行为"
                    className="rounded-full text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <Info className="size-3.5" />
                  </button>
                </Hint>
              </div>
              <p className="text-xs text-muted-foreground">
                缩到托盘时映射不断开
              </p>
            </div>
            {closeAction.data && (
              <Segmented
                label="关闭窗口时"
                options={CLOSE_ACTIONS}
                value={closeAction.data}
                disabled={setCloseAction.isPending}
                onChange={(action) => setCloseAction.mutate(action)}
              />
            )}
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent className="py-2">
          <dl className="divide-y">
            <InfoRow label="配置">
              <RowNote>
                <span className="font-mono">state.json</span>
                <span className="text-muted-foreground">
                  app data 目录，随机链接不落盘
                </span>
              </RowNote>
            </InfoRow>
          </dl>
        </CardContent>
      </Card>

      <GroupTitle icon={CircleArrowUp} title="更新" className="pt-2" />
      <UpdatesSection />
    </div>
  );
}

function GroupTitle({
  icon: Icon,
  title,
  className,
}: {
  icon: LucideIcon;
  title: string;
  className?: string;
}) {
  return (
    <h2
      className={cn(
        "flex items-center gap-1.5 px-1 text-xs font-medium text-muted-foreground",
        className,
      )}
    >
      <Icon className="size-3.5" />
      {title}
    </h2>
  );
}

const CLOSE_ACTIONS: { value: CloseAction; label: string }[] = [
  { value: "tray", label: "缩到托盘" },
  { value: "quit", label: "退出" },
];

const UPDATE_CHECKS: { value: UpdateCheck; label: string }[] = [
  { value: "off", label: "不自动检查" },
  { value: "launch", label: "启动时检查" },
  { value: "interval", label: "定时检查" },
];

const UPDATE_INTERVALS: { value: number; label: string }[] = [
  { value: 1, label: "每小时" },
  { value: 6, label: "每 6 小时" },
  { value: 24, label: "每天" },
];

/** 更新：照搬 vibe-atlas 设置里的「更新」——版本、检查 / 去更新、所有版本、自动检查方式 */
function UpdatesSection() {
  const update = useUpdates((s) => s.update);
  const checkError = useUpdates((s) => s.checkError);
  const upToDate = useUpdates((s) => s.upToDate);
  const schedule = useUpdateSchedule();
  const setSchedule = useSetUpdateSchedule();

  // 提示组件也会初始化；这里再调一次（幂等），保证设置页先打开也有状态
  useEffect(() => {
    void initUpdates();
  }, []);

  const phase = update?.phase;
  const busy =
    phase === "checking" || phase === "downloading" || phase === "restarting";
  const found = phase === "available" || phase === "failed";

  let status = "";
  if (update && !update.enabled)
    status = "这个版本不能自动更新：开发版本，或者程序所在的文件夹不能写入。";
  else if (phase === "checking") status = "正在检查…";
  else if (phase === "downloading")
    status = `正在更新到 ${update?.available}，已下载 ${Math.floor((update?.progress ?? 0) * 100)}%`;
  else if (phase === "restarting") status = "已更新，马上重新打开";
  else if (phase === "failed") status = update?.error ?? "";
  else if (found)
    status = `发现新版本 ${update?.available}，更新后自动重新打开。`;
  else if (checkError) status = checkError;
  else if (upToDate) status = "已经是最新版本。";

  const sched = schedule.data;

  return (
    <Card>
      <CardContent className="space-y-4 py-4">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0 space-y-0.5">
            <p className="text-sm font-medium">
              Easy Port{" "}
              <span className="font-mono font-normal text-muted-foreground">
                {update?.version ? `v${update.version}` : ""}
              </span>
            </p>
            {status && (
              <p
                className={cn(
                  "text-xs",
                  phase === "failed" || (checkError && !found)
                    ? "text-destructive"
                    : "text-muted-foreground",
                )}
                role="status"
                aria-live="polite"
              >
                {status}
              </p>
            )}
          </div>
          <div className="flex shrink-0 gap-2">
            {found ? (
              <Button size="sm" onClick={installUpdate}>
                <Download />
                {phase === "failed" ? "重试" : "去更新"}
              </Button>
            ) : (
              <Button
                variant="outline"
                size="sm"
                disabled={busy || !update?.enabled}
                onClick={() => void checkForUpdates()}
              >
                <RefreshCw
                  className={cn(phase === "checking" && "animate-spin")}
                />
                检查更新
              </Button>
            )}
            <Button
              variant="ghost"
              size="sm"
              onClick={() => void openUrl(RELEASES_URL).catch(() => {})}
            >
              <ExternalLink />
              所有版本
            </Button>
          </div>
        </div>

        <div className="space-y-2 border-t pt-4">
          <div className="flex items-center gap-1.5">
            <span className="text-sm font-medium">自动检查更新</span>
            <Hint label="发现新版本时右下角提示，点「去更新」才下载；更新包校验签名后替换，完成后自动重新打开">
              <button
                type="button"
                aria-label="自动检查更新说明"
                className="rounded-full text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <Info className="size-3.5" />
              </button>
            </Hint>
          </div>
          {sched && (
            <div className="flex flex-wrap items-center gap-3">
              <Segmented
                label="自动检查更新"
                options={UPDATE_CHECKS}
                value={sched.check}
                disabled={setSchedule.isPending}
                onChange={(check) =>
                  setSchedule.mutate({ check, hours: sched.interval })
                }
              />
              {sched.check === "interval" && (
                <Segmented
                  label="检查间隔"
                  options={UPDATE_INTERVALS}
                  value={sched.interval}
                  disabled={setSchedule.isPending}
                  onChange={(hours) =>
                    setSchedule.mutate({ check: "interval", hours })
                  }
                />
              )}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

/** 分段选择，样式与映射页的筛选一致（不变量 7：不用原生控件） */
function Segmented<T extends string | number>({
  label,
  options,
  value,
  disabled,
  onChange,
}: {
  label: string;
  options: { value: T; label: string }[];
  value: T;
  disabled?: boolean;
  onChange: (value: T) => void;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={label}
      className={SEGMENT_GROUP}
    >
      <Glide className={SEGMENT_PILL} />
      {options.map((o) => {
        const on = o.value === value;
        return (
          <button
            key={String(o.value)}
            type="button"
            role="radio"
            aria-checked={on}
            disabled={disabled}
            onClick={() => !on && onChange(o.value)}
            className={segmentItem(on)}
          >
            {o.label}
          </button>
        );
      })}
    </div>
  );
}
