import { useEffect, useRef, useState } from "react";
import { openUrl, writeText } from "@/lib/system";
import {
  Activity,
  Archive,
  Copy,
  ExternalLink,
  Globe,
  Loader2,
  PowerOff,
  Repeat,
  RotateCcw,
  Star,
  Timer,
  Trash2,
  X,
} from "lucide-react";
import { toast } from "sonner";

import { DomainBindForm, DomainEditor } from "@/components/domain-editor";
import { LabelEditor } from "@/components/label-editor";
import { PortBadge } from "@/components/port-badge";
import { TagEditor } from "@/components/tag-editor";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Hint } from "@/components/ui/tooltip";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
} from "@/components/ui/select";
import { EXPIRY_OPTIONS } from "@/components/create-tunnel-form";
import {
  useCountdown,
  useRemoveTunnel,
  useSetArchived,
  useSetAutoStart,
  useSetFavorite,
  useSetExpiry,
  useStopTunnel,
  useUrlTimeoutSecs,
  useWaitingHint,
} from "@/hooks/use-tunnels";
import {
  isActive,
  type Tunnel,
  type TunnelMetrics,
  type TunnelStatus,
} from "@/lib/tunnel-api";
import { cn } from "@/lib/utils";

/** 二次确认的等待窗口：超时后按钮复原，避免一直停在确认态 */
const CONFIRM_WINDOW_MS = 3000;

/**
 * 低频操作的显隐：平时透明，悬停卡片或键盘焦点落在卡片内时浮现。
 * 用 opacity 而不是 display，占位不变，悬停时卡片不会跳动。
 */
const REVEAL =
  "opacity-0 transition-opacity group-hover/card:opacity-100 group-focus-within/card:opacity-100";

function statusMeta(status: TunnelStatus) {
  switch (status.kind) {
    case "running":
      // 呼吸光晕很慢很淡；系统开了「减少动态效果」时关掉
      return {
        text: "运行中",
        dot: "bg-status-online animate-breathe motion-reduce:animate-none",
      };
    case "starting":
      return { text: "启动中", dot: "bg-status-pending animate-pulse" };
    case "stopped":
      return { text: "已断开", dot: "bg-muted-foreground" };
    case "failed":
      return { text: status.message, dot: "bg-status-error" };
  }
}

export function TunnelCard({
  tunnel,
  autoStart,
  metrics,
  variant = "mapping",
  onReconnect,
  isReconnecting,
}: {
  tunnel: Tunnel;
  autoStart: boolean;
  /** 访问统计，抓不到时为 undefined（不影响卡片其余部分） */
  metrics?: TunnelMetrics;
  /**
   * 卡片所在页面，决定露出哪些操作：
   * - `mapping`：完整操作（断开 / 定时 / 自动重建开关 / 归档）
   * - `history`：只读回顾 + 恢复到映射页 + 删除记录。
   *   历史页**不显示**「下次启动时自动映射」——那是映射面板的属性，
   *   在历史里设它会让人误以为归档的记录也会被自动拉起。
   */
  variant?: "mapping" | "history";
  /** 历史页的「恢复」动作，由页面注入 */
  onReconnect?: () => void;
  isReconnecting?: boolean;
}) {
  const stop = useStopTunnel();
  const remove = useRemoveTunnel();
  const setAutoStart = useSetAutoStart();
  const setArchived = useSetArchived();
  const setFavorite = useSetFavorite();
  const setExpiry = useSetExpiry();
  const isHistory = variant === "history";
  const meta = statusMeta(tunnel.status);
  const active = isActive(tunnel.status);
  // 建立中：占住了端口、还没拿到链接。此时能做的只有等或取消
  const starting = tunnel.status.kind === "starting";
  const waitingHint = useWaitingHint(starting, useUrlTimeoutSecs());
  const urlRef = useRef<HTMLParagraphElement>(null);
  const countdown = useCountdown(active ? tunnel.expiresAt : null);
  // 自有域名重连后链接不变；随机链接断开即作废。多处提示文案据此区分
  const fixedUrl = tunnel.hostname !== null;

  // 断开会让别人正在访问的链接立即失效，且新链接无法恢复为旧的，
  // 因此需要二次确认；用原地改变按钮的轻量方式，不引入 Dialog 依赖。
  const [confirmingStop, setConfirmingStop] = useState(false);
  // 自有域名绑定表单是否展开（表单在链接行下方另起一行）
  const [bindingDomain, setBindingDomain] = useState(false);

  useEffect(() => {
    if (!confirmingStop) return;
    const timer = setTimeout(() => setConfirmingStop(false), CONFIRM_WINDOW_MS);
    return () => clearTimeout(timer);
  }, [confirmingStop]);

  async function copyUrl() {
    if (!tunnel.publicUrl) return;
    try {
      await writeText(tunnel.publicUrl);
      toast.success("链接已复制");
    } catch {
      // 不谎报成功：复制失败时指向可手选的链接文本作为退路。
      toast.error("复制失败，可双击下方链接手动选中复制");
    }
  }

  async function openInBrowser() {
    if (!tunnel.publicUrl) return;
    try {
      await openUrl(tunnel.publicUrl);
    } catch {
      // 打开失败时把链接放进剪贴板兜底，而不是静默无反应。
      try {
        await writeText(tunnel.publicUrl);
        toast.error("打开浏览器失败，链接已复制到剪贴板");
      } catch {
        toast.error("打开浏览器失败，可双击下方链接手动复制");
      }
    }
  }

  /** 双击选中整条链接：链接是 truncate 显示的，手动拖选很别扭 */
  function selectUrlText() {
    const node = urlRef.current;
    if (!node) return;
    const range = document.createRange();
    range.selectNodeContents(node);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
  }

  function handleStopClick() {
    if (!confirmingStop) {
      setConfirmingStop(true);
      return;
    }
    setConfirmingStop(false);
    stop.mutate({ id: tunnel.id, port: tunnel.port });
  }

  // 已断开的卡片整体降权，让运行中的一眼跳出来；悬停或键盘聚焦时恢复。
  // 只降「已断开」：出错的卡片带着错误信息，需要被看见。
  const dimmed = tunnel.status.kind === "stopped";

  return (
    <Card
      size="sm"
      className={cn(
        "transition-[opacity,background-color,border-color] focus-within:border-ring",
        // 顶边一道极淡的内高光 + 悬停时底色微微提亮：让卡片像一块有厚度的面板，
        // 而不是只靠一圈描边从背景里抠出来。浅色主题下高光与白底同色，自然不可见
        "shadow-[inset_0_1px_0_0_color-mix(in_oklab,var(--foreground)_6%,transparent)]",
        "hover:bg-[color-mix(in_oklab,var(--card),var(--foreground)_3%)]",
        dimmed && "opacity-65 hover:opacity-100 focus-within:opacity-100",
      )}
    >
      {/* 两行布局：第一行认出「这是谁」，第二行拿到「它的链接」。
          低频操作（备注 / 标签 / 域名入口、收藏、归档等）平时隐形，悬停卡片才浮现；
          已有内容的备注与标签照常显示——那是信息，不是操作。 */}
      <CardContent className="flex items-center gap-4">
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex items-center gap-2">
            {/* 运行 / 断开只靠圆点表达，文字收进悬停提示；
                启动中与出错仍在右侧写出来，那是需要用户留意的状态 */}
            <Hint label={meta.text}>
              <span
                role="img"
                aria-label={meta.text}
                className={cn("size-2 shrink-0 rounded-full", meta.dot)}
              />
            </Hint>
            {/* 端口是这条映射的主体单位，排在最前面并做专门渲染 */}
            <PortBadge port={tunnel.port} active={active} />
            {/* 探测到的站点图标：让用户一眼认出这是哪个服务 */}
            {tunnel.site?.icon && (
              <img
                src={tunnel.site.icon}
                alt=""
                className="size-4 shrink-0 rounded-sm"
                onError={(e) => {
                  // 图标损坏时静默隐藏，不要在卡片上留一个破图标
                  e.currentTarget.style.display = "none";
                }}
              />
            )}
            {tunnel.site?.title ? (
              // 标题是 truncate 的，tooltip 用来看全称
              <Hint label={tunnel.site.title}>
                <span className="max-w-48 truncate text-sm font-medium">
                  {tunnel.site.title}
                </span>
              </Hint>
            ) : null}
            {/* 暴露状态应在视线内，但每张运行中的卡片都挂一个带字的黄框太吵：
                收成一个小地球图标，说明放进悬停提示 */}
            {active && (
              <Hint label="公开链接：无需密码，任何人拿到即可访问。请勿映射数据库、管理后台等敏感服务">
                <span
                  role="img"
                  aria-label="公开链接，任何人拿到即可访问"
                  className="inline-flex shrink-0"
                >
                  <Globe className="size-3.5 text-status-pending/80" />
                </span>
              </Hint>
            )}
            {/* 定时关闭倒计时：让「还剩多久」一眼可见 */}
            {countdown && (
              <Hint
                label={`将于 ${new Date(tunnel.expiresAt!).toLocaleString()} 自动断开`}
              >
                <Badge
                  variant="outline"
                  className="gap-1 font-mono tabular-nums"
                >
                  <Timer className="size-3" />
                  {countdown}
                </Badge>
              </Hint>
            )}
            {/* 建立中的进度写在下面的链接行，这里只写出错原因 */}
            {tunnel.status.kind === "failed" && (
              <span className="truncate text-xs text-destructive">
                {meta.text}
              </span>
            )}

            {/* 访问计数：只在运行中且真的有人访问过时出现。
                0 次不显示——每张卡片挂一个「0」既占地方又没信息量。
                数字来自 cloudflared 进程内计数，重连即归零，
                因此 tooltip 里必须写明是「本次连接以来」，不能让人当成历史总量。 */}
            {active && metrics && metrics.totalRequests > 0 && (
              <Hint
                label={
                  `本次连接以来被访问 ${metrics.totalRequests} 次` +
                  (metrics.requestErrors > 0
                    ? `，其中 ${metrics.requestErrors} 次出错`
                    : "") +
                  "。重新连接后重新计数"
                }
              >
                <span className="flex shrink-0 items-center gap-1 text-xs text-muted-foreground tabular-nums">
                  <Activity className="size-3" />
                  {metrics.totalRequests}
                  {metrics.requestErrors > 0 && (
                    <span className="text-destructive">
                      /{metrics.requestErrors}
                    </span>
                  )}
                </span>
              </Hint>
            )}
          </div>

          {/* 第二行：公网链接在前，是这张卡片的产出物，位置固定；
              未运行时也占着这一行说明「还没有链接」，避免卡片高度跳动。
              备注、标签、域名入口跟在链接后面，空的入口悬停才出现。 */}
          <div className="flex min-w-0 items-center gap-3 text-xs">
            {tunnel.publicUrl ? (
              <p
                ref={urlRef}
                onDoubleClick={selectUrlText}
                className="min-w-0 truncate"
              >
                {/* 单击直接在浏览器打开；双击仍可选中文本手动复制 */}
                <Hint label="点击在浏览器打开；双击可选中链接">
                  <button
                    type="button"
                    onClick={() => void openInBrowser()}
                    className="selectable cursor-pointer truncate font-mono text-muted-foreground underline-offset-2 outline-none hover:text-foreground hover:underline focus-visible:text-foreground focus-visible:underline"
                  >
                    {tunnel.publicUrl}
                  </button>
                </Hint>
              </p>
            ) : starting ? (
              // 递进的等待文案：最长要等 30 秒，只写「启动中」会让人以为卡死了
              <p
                className="min-w-0 truncate text-muted-foreground"
                role="status"
                aria-live="polite"
              >
                {waitingHint}
              </p>
            ) : (
              <p className="min-w-0 truncate font-mono text-muted-foreground/60">
                {active
                  ? "正在获取链接…"
                  : fixedUrl
                    ? `https://${tunnel.hostname} · 未运行`
                    : "未运行，无公网链接"}
              </p>
            )}

            {/* 备注与标签：历史页只读展示已有内容，不提供编辑——分类是工作台的事 */}
            {isHistory ? (
              <>
                {tunnel.label && (
                  <span className="max-w-48 shrink-0 truncate text-muted-foreground">
                    {tunnel.label}
                  </span>
                )}
                {tunnel.tags.length > 0 && (
                  <div className="flex shrink-0 items-center gap-1">
                    {tunnel.tags.map((tag) => (
                      <span
                        key={tag}
                        className="rounded-full bg-foreground/8 px-2 py-0.5 text-[11px] leading-none font-medium text-foreground/85"
                      >
                        {tag}
                      </span>
                    ))}
                  </div>
                )}
              </>
            ) : (
              <>
                <LabelEditor
                  id={tunnel.id}
                  label={tunnel.label}
                  className={cn("max-w-48 shrink-0", !tunnel.label && REVEAL)}
                />
                <TagEditor
                  id={tunnel.id}
                  tags={tunnel.tags}
                  className="shrink-0 flex-nowrap"
                  addButtonClassName={REVEAL}
                />
                <DomainEditor
                  tunnel={tunnel}
                  onStartBind={() => setBindingDomain(true)}
                  revealClassName={REVEAL}
                />
              </>
            )}
          </div>

          {/* 绑定自有域名的表单另起一行就地展开，不挤占链接行 */}
          {!isHistory && bindingDomain && !tunnel.hostname && (
            <DomainBindForm
              tunnel={tunnel}
              onDone={() => setBindingDomain(false)}
            />
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1">
          {/* 按钮分两组：左边是悬停才浮现的低频操作，右边是常驻的主操作。
              常驻组贴右，没悬停时可见按钮之间不会留出空洞。
              低频组：删除 / 归档 → 断开 → 定时 → 收藏（→ 自动映射）；
              常驻组：重连 / 恢复，或复制 → 浏览器打开。
              下拉菜单展开时焦点进了浮层，用 aria-expanded 让整组保持可见。 */}
          <div
            className={cn(
              "flex items-center gap-1",
              REVEAL,
              "has-[[aria-expanded=true]]:opacity-100",
            )}
          >
            {/* 收尾的破坏性 / 收纳操作，排在离主操作最远的位置 */}
            {isHistory && (
              <Hint
                label={
                  fixedUrl
                    ? "彻底删除该记录，并删掉 Cloudflare 上的隧道与 DNS 记录，不可撤销"
                    : "彻底删除该记录，不可撤销"
                }
              >
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() =>
                    remove.mutate({ id: tunnel.id, port: tunnel.port })
                  }
                  disabled={remove.isPending}
                  aria-label="彻底删除该记录"
                >
                  <Trash2 />
                </Button>
              </Hint>
            )}

            {!isHistory && !active && (
              <Hint label="归档：从映射列表移走，记录仍保留在历史中">
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() =>
                    setArchived.mutate({ id: tunnel.id, archived: true })
                  }
                  disabled={setArchived.isPending}
                  aria-label="归档"
                >
                  <Archive />
                </Button>
              </Hint>
            )}

            {/* 断开：二次确认避免误点，因为链接会立即失效且无法恢复为同一条。
                建立中还没有链接可失效，用常驻的「取消」代替 */}
            {!isHistory && tunnel.status.kind === "running" && (
              <Hint
                label={
                  confirmingStop
                    ? "再次点击确认断开"
                    : fixedUrl
                      ? "断开映射。链接会立即失效，重连后仍是这个域名"
                      : "断开映射。链接会立即失效，且无法恢复为同一条"
                }
              >
                <Button
                  variant="destructive"
                  size={confirmingStop ? "sm" : "icon-sm"}
                  onClick={handleStopClick}
                  onBlur={() => setConfirmingStop(false)}
                  disabled={stop.isPending}
                  aria-label={confirmingStop ? "确认断开映射" : "断开映射"}
                >
                  {/* 与自动映射开关的图标区分：断开用 PowerOff，
                      否则同一张卡片上两个相似图标表达不同含义 */}
                  {confirmingStop ? "确认断开?" : <PowerOff />}
                </Button>
              </Hint>
            )}

            {/* 定时关闭：只对运行中的映射可设，已断开的设了没有意义。
                value 恒为空串——当前时长无法从 expiresAt 反推回预设档，
                这里只作为「选一个新时长」的入口，当前状态由左侧倒计时徽章表达。 */}
            {active && !isHistory && (
              <Select
                value=""
                onValueChange={(v) =>
                  setExpiry.mutate({
                    id: tunnel.id,
                    minutes: v === "0" ? null : Number(v),
                  })
                }
                disabled={setExpiry.isPending}
              >
                <Hint
                  label={
                    tunnel.expiresAt
                      ? "更改或取消定时关闭"
                      : "设定定时关闭，到点自动断开"
                  }
                >
                  <SelectTrigger
                    size="sm"
                    className="w-9 justify-center px-0 [&>svg:last-child]:hidden"
                    aria-label="定时关闭"
                  >
                    <Timer
                      className={cn(
                        "size-4",
                        tunnel.expiresAt
                          ? "text-foreground"
                          : "text-muted-foreground",
                      )}
                    />
                  </SelectTrigger>
                </Hint>
                {/* 触发器只有 36px 宽，面板需自己撑开到能放下「取消定时」 */}
                <SelectContent align="end" className="min-w-28">
                  {EXPIRY_OPTIONS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.value === "0" ? "取消定时" : o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}

            {/* 收藏：映射页据此置顶分区；历史页只读展示，不提供切换 */}
            {!isHistory && (
              <Hint
                label={tunnel.favorite ? "取消收藏" : "收藏，置顶到收藏分区"}
              >
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() =>
                    setFavorite.mutate({
                      id: tunnel.id,
                      favorite: !tunnel.favorite,
                    })
                  }
                  disabled={setFavorite.isPending}
                  aria-pressed={tunnel.favorite}
                  aria-label={tunnel.favorite ? "取消收藏" : "收藏"}
                >
                  <Star
                    className={cn(
                      tunnel.favorite && "fill-status-pending text-status-pending",
                    )}
                  />
                </Button>
              </Hint>
            )}
          </div>

          {/* 开机自动映射开关。只属于映射面板：
              历史里的记录是回顾，不该能配置自动拉起。

              它是低频操作，但「已开启」本身是一种状态，因此开启时常驻显示、
              关闭时才跟着低频组悬停浮现。放在两组交界处，常驻时紧挨主操作，不留空洞。

              图标用 Repeat 而非 Power——后者太像「启动/断开」，与断开按钮撞语义；
              也不用日历/闹钟类图标，那会和定时关闭撞。
              Repeat 表达的是「每次启动都重来一遍」，正是这个开关的含义。

              语义完全由 tooltip 与 aria-label 承载，因此两者都必须
              写全「开 / 关」当前态，不能只写动作。 */}
          {!isHistory && (
            <Hint
              label={
                autoStart
                  ? fixedUrl
                    ? "已开启：下次启动 Easy Port 时自动映射此端口，仍用绑定的域名。点击关闭。"
                    : "已开启：下次启动 Easy Port 时自动映射此端口。会分配一条新链接，旧链接无法恢复。点击关闭。"
                  : "已关闭：下次启动 Easy Port 时不会自动映射此端口。点击开启。"
              }
            >
              <Button
                variant={autoStart ? "secondary" : "ghost"}
                size="icon-sm"
                onClick={() =>
                  setAutoStart.mutate({ id: tunnel.id, enabled: !autoStart })
                }
                disabled={setAutoStart.isPending}
                aria-pressed={autoStart}
                aria-label={
                  autoStart
                    ? "已开启下次启动时自动映射，点击关闭"
                    : "已关闭下次启动时自动映射，点击开启"
                }
                className={cn(!autoStart && REVEAL)}
              >
                <Repeat className={cn(autoStart && "text-foreground")} />
              </Button>
            </Hint>
          )}

          {/* 建立中唯一能做的事是取消，常驻；不用二次确认——还没有链接，取消不会让谁断线 */}
          {starting && !isHistory && (
            <Hint label="不再等待，取消建立这条映射">
              <Button
                variant="outline"
                size="sm"
                onClick={() =>
                  stop.mutate({ id: tunnel.id, port: tunnel.port, cancel: true })
                }
                disabled={stop.isPending}
              >
                <X />
                取消
              </Button>
            </Hint>
          )}

          {/* 未运行时，重连 / 恢复是此时最常点的按钮，常驻 */}
          {!active && (
            <Hint
              label={
                isHistory
                  ? fixedUrl
                    ? "重新建立该端口的映射，并回到映射页（链接不变）"
                    : "重新建立该端口的映射，并回到映射页（会分配新链接）"
                  : fixedUrl
                    ? "重新建立映射（链接不变）"
                    : "重新建立映射（会分配新链接）"
              }
            >
              <Button
                variant="outline"
                size="sm"
                onClick={onReconnect}
                disabled={isReconnecting}
              >
                {isReconnecting ? (
                  <Loader2 className="animate-spin" />
                ) : (
                  <RotateCcw />
                )}
                {isHistory ? "恢复" : "重连"}
              </Button>
            </Hint>
          )}

          {/* 复制与浏览器打开：对「链接」的操作，运行中最常用，常驻 */}
          {tunnel.publicUrl && (
            <>
              <Hint label="复制链接到剪贴板">
                <Button
                  variant="outline"
                  size="icon-sm"
                  onClick={() => void copyUrl()}
                  aria-label="复制链接"
                >
                  <Copy />
                </Button>
              </Hint>
              <Hint label="在默认浏览器中打开">
                <Button
                  variant="outline"
                  size="icon-sm"
                  onClick={() => void openInBrowser()}
                  aria-label="在浏览器打开"
                >
                  <ExternalLink />
                </Button>
              </Hint>
            </>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
