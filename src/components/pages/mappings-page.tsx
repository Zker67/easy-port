import { useEffect, useMemo, useRef, useState } from "react";
import { Archive, Search, Star, Tags } from "lucide-react";
import {
  AnimatePresence,
  LayoutGroup,
  MotionConfig,
  motion,
  type Transition,
} from "motion/react";

import { CreateTunnelForm } from "@/components/create-tunnel-form";
import { TunnelCard } from "@/components/tunnel-card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Hint } from "@/components/ui/tooltip";
import {
  useAllTags,
  useArchiveInactive,
  useCreateTunnel,
} from "@/hooks/use-tunnels";
import {
  isActive,
  type Tunnel,
  type TunnelMetrics,
} from "@/lib/tunnel-api";
import { Glide } from "@/lib/motion";
import { SEGMENT_GROUP, SEGMENT_PILL, segmentItem } from "@/lib/segmented";
import { cn } from "@/lib/utils";

type Filter = "all" | "favorite" | "running" | "stopped";

/**
 * 卡片动画：与 index.css 的 --spring-pop 同一手感（380ms、轻微回弹，来自 vibe-atlas），
 * 侧栏高亮、筛选药丸、卡片换位因此是一个节奏。
 * 位置变化（在分组间换位、上方卡片被归档后补位）走 layout 动画；
 * 出现与离开互为镜像：从下方 6px 淡入，离开时原路淡出回下方。
 */
const CARD_TRANSITION: Transition = { type: "spring", visualDuration: 0.38, bounce: 0.15 };
const CARD_HIDDEN = { opacity: 0, y: 6 };

type Row =
  | { kind: "header"; id: string; title: string; icon: typeof Star | null; count: number }
  | { kind: "card"; tunnel: Tunnel };

const FILTERS: { id: Filter; label: string }[] = [
  { id: "all", label: "全部" },
  { id: "favorite", label: "收藏" },
  { id: "running", label: "已开启" },
  { id: "stopped", label: "已关闭" },
];

/**
 * 映射页：展示所有**未归档**的条目，按收藏 / 已开启 / 已关闭分区。
 *
 * 已断开的映射刻意留在这里而不是立刻甩进历史：用户往往要马上重连，
 * 让它消失会导致「刚断开就找不到了」。只有主动归档后才移出本页。
 */
export function MappingsPage({
  tunnels,
  autoStartFlags,
  metrics,
}: {
  tunnels: Tunnel[];
  autoStartFlags: Record<string, boolean>;
  /** 各条映射的访问统计，键为隧道 id；抓不到的条目缺席 */
  metrics: Record<string, TunnelMetrics>;
}) {
  const create = useCreateTunnel();
  const archiveInactive = useArchiveInactive();
  const allTags = useAllTags();
  const [filter, setFilter] = useState<Filter>("all");
  const [keyword, setKeyword] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  // 选中的标签，空集表示不按标签过滤
  const [activeTags, setActiveTags] = useState<string[]>([]);

  const tagOptions = allTags.data ?? [];

  // 标签被删光后要把它从选中集合里摘掉，否则会出现「选了一个不存在的标签
  // 导致列表恒为空」且用户看不到那个标签按钮、无从取消
  useEffect(() => {
    if (activeTags.length === 0) return;
    const alive = activeTags.filter((t) => tagOptions.includes(t));
    if (alive.length !== activeTags.length) setActiveTags(alive);
  }, [tagOptions, activeTags]);

  const visible = useMemo(() => {
    const kw = keyword.trim().toLowerCase();
    return tunnels
      .filter((t) => !t.archived)
      .filter((t) => {
        // 标签取并集：选中多个时，命中任一即显示。
        // 交集在标签少的时候几乎选不出东西，不符合「点几个标签看看这几类」的直觉。
        if (activeTags.length === 0) return true;
        return t.tags.some((tag) => activeTags.includes(tag));
      })
      .filter((t) => {
        if (!kw) return true;
        // 端口、备注、站点标题、标签都可搜
        return (
          String(t.port).includes(kw) ||
          (t.label ?? "").toLowerCase().includes(kw) ||
          (t.site?.title ?? "").toLowerCase().includes(kw) ||
          t.tags.some((tag) => tag.toLowerCase().includes(kw))
        );
      });
  }, [tunnels, keyword, activeTags]);

  // 收藏优先于运行状态：收藏的即使已断开也留在收藏区，避免它在两处跳来跳去
  const favorites = visible.filter((t) => t.favorite);
  const running = visible.filter((t) => !t.favorite && isActive(t.status));
  const stopped = visible.filter((t) => !t.favorite && !isActive(t.status));

  const sections = [
    { id: "favorite" as const, title: "收藏", icon: Star, items: favorites },
    { id: "running" as const, title: "已开启", icon: null, items: running },
    { id: "stopped" as const, title: "已关闭", icon: null, items: stopped },
  ].filter((s) => filter === "all" || filter === s.id);

  // 分组标题与卡片拍平成一个列表交给 AnimatePresence：
  // 卡片换分组时 key 不变、不会重新挂载，layout 动画就能把它平滑地移到新位置，
  // 而不是在旧分组消失、再在新分组凭空出现
  const rows: Row[] = sections.flatMap((s) =>
    s.items.length === 0
      ? []
      : [
          { kind: "header" as const, id: s.id, title: s.title, icon: s.icon, count: s.items.length },
          ...s.items.map((t) => ({ kind: "card" as const, tunnel: t })),
        ],
  );

  // 「/」跳到搜索框：桌面工具的通行快捷键。正在别的输入框里打字时不抢，
  // 端口框例外（它只收数字，「/」在那里永远无效，见 data-slash-search）
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      const editable =
        target !== null &&
        (target.isContentEditable ||
          target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA");
      if (editable && !target.hasAttribute("data-slash-search")) return;
      e.preventDefault();
      searchRef.current?.focus();
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const inactiveCount = visible.filter(
    (t) => !isActive(t.status) && !t.favorite,
  ).length;
  const hasAny = visible.length > 0;

  function renderCard(t: Tunnel) {
    return (
      <TunnelCard
        key={t.id}
        tunnel={t}
        autoStart={autoStartFlags[t.id] ?? false}
        metrics={metrics[t.id]}
        onReconnect={() =>
          create.mutate({ port: t.port, label: t.label ?? undefined })
        }
        isReconnecting={create.isPending}
      />
    );
  }

  return (
    <div className="space-y-4">
      <CreateTunnelForm />

      {/* 筛选与搜索 */}
      <div className="flex items-center gap-2">
        {/* 这一行是辅助信息，视觉重量要低于上面的命令栏：
            分段控件去掉描边只留极淡的底（选中药丸会滑动），搜索框平时无边框，聚焦才显形 */}
        <div className={SEGMENT_GROUP}>
          <Glide className={SEGMENT_PILL} />
          {FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              aria-pressed={filter === f.id}
              onClick={() => setFilter(f.id)}
              className={segmentItem(filter === f.id)}
            >
              {f.label}
            </button>
          ))}
        </div>

        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            ref={searchRef}
            placeholder="搜索端口、备注或网页标题"
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onKeyDown={(e) => {
              // Esc：有内容先清空，再按一次离开搜索框
              if (e.key !== "Escape") return;
              e.preventDefault();
              if (keyword) setKeyword("");
              else e.currentTarget.blur();
            }}
            className={cn(
              "peer selectable border-transparent bg-transparent pr-8 pl-8 dark:bg-transparent",
              "hover:bg-foreground/4",
              "focus-visible:border-border focus-visible:bg-card focus-visible:ring-0",
            )}
            aria-label="搜索映射（快捷键 /）"
          />
          {!keyword && (
            <kbd
              aria-hidden
              className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded border border-border px-1.5 font-sans text-[10px] leading-4 text-muted-foreground peer-focus-visible:hidden"
            >
              /
            </kbd>
          )}
        </div>

        {inactiveCount > 0 && (
          <Hint label="把已断开的映射移入历史，本页只留运行中的（收藏的不受影响）">
            <Button
              variant="ghost"
              size="sm"
              onClick={() => archiveInactive.mutate()}
              disabled={archiveInactive.isPending}
            >
              <Archive />
              归档已关闭
            </Button>
          </Hint>
        )}
      </div>

      {/* 标签筛选：只在确实有标签时出现，没标签的用户看不到多余控件 */}
      {tagOptions.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <Tags className="size-3.5 shrink-0 text-muted-foreground" />
          {tagOptions.map((tag) => {
            const on = activeTags.includes(tag);
            return (
              <button
                key={tag}
                type="button"
                aria-pressed={on}
                onClick={() =>
                  setActiveTags((prev) =>
                    on ? prev.filter((t) => t !== tag) : [...prev, tag],
                  )
                }
                className={cn(
                  "rounded border px-1.5 py-0.5 text-[11px] leading-none transition-colors outline-none",
                  "focus-visible:ring-2 focus-visible:ring-ring",
                  on
                    ? "border-foreground/30 bg-foreground/8 text-foreground"
                    : "border-dashed border-border text-muted-foreground hover:border-solid hover:text-foreground",
                )}
              >
                {tag}
              </button>
            );
          })}
          {activeTags.length > 0 && (
            <Hint label="清除标签筛选">
              <button
                type="button"
                onClick={() => setActiveTags([])}
                className="rounded px-1.5 py-0.5 text-[11px] text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                清除
              </button>
            </Hint>
          )}
        </div>
      )}

      {!hasAny ? (
        <div className="space-y-2 rounded-lg border border-dashed px-6 py-16 text-center">
          {keyword || activeTags.length > 0 ? (
            // 筛选条件要如实回报，否则用户会以为映射丢了
            <p className="text-sm text-muted-foreground">
              没有匹配
              {keyword && `「${keyword}」`}
              {keyword && activeTags.length > 0 && "、"}
              {activeTags.length > 0 && `标签「${activeTags.join("、")}」`}
              的映射。
            </p>
          ) : (
            <>
              <p className="text-sm text-muted-foreground">还没有映射</p>
              {/* 给一个能直接照做的起点，而不是让用户自己想「填哪个端口」 */}
              <p className="text-xs text-muted-foreground">
                在上方填入已启动服务的端口，如{" "}
                <span className="font-mono">3000</span>、
                <span className="font-mono">5173</span>、
                <span className="font-mono">8080</span>
              </p>
            </>
          )}
        </div>
      ) : (
        // reducedMotion="user"：系统开了「减少动态效果」时只保留淡入淡出
        <MotionConfig reducedMotion="user">
          <LayoutGroup>
            {/* popLayout 会把离场元素改成绝对定位，父级必须是定位容器 */}
            <div className="relative flex flex-col gap-2">
              {/* initial={false}：切页回来不让整列卡片重放一遍入场 */}
              <AnimatePresence mode="popLayout" initial={false}>
                {rows.map((row, i) =>
                  row.kind === "header" ? (
                    <motion.h2
                      key={`header-${row.id}`}
                      layout="position"
                      initial={{ opacity: 0 }}
                      animate={{ opacity: 1 }}
                      exit={{ opacity: 0 }}
                      transition={CARD_TRANSITION}
                      className={cn(
                        "flex items-center gap-1.5 text-xs font-medium text-muted-foreground",
                        // 分组之间的间距由标题自己带，第一个标题不留
                        i > 0 && "pt-3",
                      )}
                    >
                      {row.icon && <row.icon className="size-3.5" />}
                      {row.title}
                      <span className="tabular-nums">({row.count})</span>
                    </motion.h2>
                  ) : (
                    <motion.div
                      key={row.tunnel.id}
                      // 只动位置不动尺寸：卡片高度变化（如展开绑定表单）时
                      // 用 scale 补间会把文字拉伸变形
                      layout="position"
                      initial={CARD_HIDDEN}
                      animate={{ opacity: 1, y: 0 }}
                      exit={CARD_HIDDEN}
                      transition={CARD_TRANSITION}
                    >
                      {renderCard(row.tunnel)}
                    </motion.div>
                  ),
                )}
              </AnimatePresence>
            </div>
          </LayoutGroup>
        </MotionConfig>
      )}
    </div>
  );
}
