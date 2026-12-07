import { Cable } from "lucide-react";

import { useAppVersion } from "@/hooks/use-app-version";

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
 */
export function Titlebar({ children }: { children?: React.ReactNode }) {
  const version = useAppVersion();

  return (
    <header className="app-titlebar flex shrink-0 select-none items-center justify-between border-b border-border bg-background">
      {/* 左侧标识 */}
      <div className="flex items-center gap-2 text-sm font-semibold">
        <Cable className="size-4 text-primary" />
        Easy Port
        {/* 版本标签：弱化处理，不与应用名争视觉重量。
            取不到版本时整块不渲染，不留一个空壳。 */}
        {version && (
          <span className="rounded bg-muted px-1.5 py-px font-mono text-[10px] font-normal leading-normal text-muted-foreground">
            v{version}
          </span>
        )}
      </div>

      {/* 中间留给计数等状态 */}
      <div className="flex flex-1 items-center justify-end gap-2 px-3">
        {children}
      </div>
    </header>
  );
}
