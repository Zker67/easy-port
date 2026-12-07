import { useEffect } from "react";
import {
  Cable,
  Monitor,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Sun,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Hint } from "@/components/ui/tooltip";
import { useAppVersion } from "@/hooks/use-app-version";
import { useSetTheme, useTheme } from "@/hooks/use-theme";
import type { ThemeSource } from "@/lib/system";
import {
  SIDEBAR_COLLAPSED_WIDTH,
  SIDEBAR_WIDTH,
  useUiStore,
} from "@/lib/ui-store";
import { cn } from "@/lib/utils";

/**
 * 自建标题栏内容区（不变量 8）。
 *
 * 窗口用 MyGo 的隐藏标题栏（`TitleBarStyle: TitleBarHidden`，高 40）：
 * 系统标题栏不再绘制，但最小化 / 最大化 / 关闭三个按钮仍由 Windows 自己画在右上角，
 * 贴靠布局、顶边缩放、双击最大化与窗口阴影都由系统处理。
 *
 * 本组件只负责两件事：
 * 1. 整条标题栏是拖拽区（`.app-titlebar` 里的 `--app-region: drag`）。
 *    里面的按钮、链接、输入框照常可点，不必单独标 no-drag。
 * 2. 右侧留出系统按钮的宽度（`--mygo-titlebar-inset-right`），不让内容被盖住。
 *
 * 布局照 vibe-atlas：左段与侧栏同宽、随侧栏一起伸缩，
 * 收起侧栏的按钮紧跟在这一段右边，也就是侧栏边线的正上方。
 */
export function Titlebar() {
  const version = useAppVersion();
  const collapsed = useUiStore((s) => s.sidebarCollapsed);

  return (
    <header className="app-titlebar flex shrink-0 select-none items-center border-b border-border bg-background">
      {/* 左段：应用标识，宽度跟侧栏走。收起后只剩图标，与侧栏图标对齐 */}
      <div
        className={cn(
          "flex shrink-0 items-center gap-2 self-stretch overflow-hidden whitespace-nowrap text-sm font-semibold",
          "transition-[width,padding] duration-150 ease-out motion-reduce:transition-none",
          // 展开时 20px 左距：与侧栏导航图标（p-2 + px-3）对齐
          collapsed ? "justify-center px-0" : "pl-5",
        )}
        style={{ width: collapsed ? SIDEBAR_COLLAPSED_WIDTH : SIDEBAR_WIDTH }}
      >
        <Cable className="size-4 shrink-0 text-primary" />
        {!collapsed && (
          <>
            Easy Port
            {/* 版本标签：弱化处理，不与应用名争视觉重量。
                取不到版本时整块不渲染，不留一个空壳。 */}
            {version && (
              <span className="rounded bg-muted px-1.5 py-px font-mono text-[10px] font-normal leading-normal text-muted-foreground">
                v{version}
              </span>
            )}
          </>
        )}
      </div>

      <div className="flex min-w-0 flex-1 items-center justify-between px-2">
        <SidebarButton />
        {/* 右侧工具，紧挨系统窗口按钮 */}
        <ThemeButton />
      </div>
    </header>
  );
}

/** 收起 / 展开侧栏，快捷键 Ctrl+\，与 vibe-atlas 一致 */
function SidebarButton() {
  const collapsed = useUiStore((s) => s.sidebarCollapsed);
  const toggle = useUiStore((s) => s.toggleSidebar);
  const label = collapsed ? "展开侧栏" : "收起侧栏";

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.ctrlKey || e.metaKey) && e.key === "\\") {
        e.preventDefault();
        toggle();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [toggle]);

  return (
    <Hint side="bottom" label={`${label}（Ctrl+\\）`}>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={label}
        aria-expanded={!collapsed}
        onClick={toggle}
        className="text-muted-foreground hover:text-foreground"
      >
        {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
      </Button>
    </Hint>
  );
}

const THEME_CYCLE: Record<
  ThemeSource,
  { next: ThemeSource; label: string; icon: typeof Sun }
> = {
  system: { next: "light", label: "外观：跟随系统", icon: Monitor },
  light: { next: "dark", label: "外观：浅色", icon: Sun },
  dark: { next: "system", label: "外观：深色", icon: Moon },
};

/** 外观切换：跟随系统 → 浅色 → 深色，与 vibe-atlas 一致 */
function ThemeButton() {
  const theme = useTheme();
  const setTheme = useSetTheme();
  // 还没读到时不渲染，避免先显示一个错的图标再跳
  if (!theme.data) return null;
  const at = THEME_CYCLE[theme.data] ?? THEME_CYCLE.system;
  const Icon = at.icon;

  return (
    <Hint side="bottom" label={at.label}>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={at.label}
        onClick={() => setTheme.mutate(at.next)}
        disabled={setTheme.isPending}
        className="text-muted-foreground hover:text-foreground"
      >
        {/* key 随外观变，每次切换都重播一次入场 */}
        <Icon
          key={theme.data}
          className="animate-in fade-in-0 spin-in-45 zoom-in-75 duration-200"
        />
      </Button>
    </Hint>
  );
}
