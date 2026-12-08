import { cn } from "@/lib/utils";

/**
 * 分段选择（映射页筛选、设置页选项）共用的一套样式：极淡的灰底座，
 * 选中项是一颗「抬起」的药丸（卡片底 + 细描边 + 轻阴影），由 `Glide` 画并在切换时滑过去。
 * 两处必须长得一样，所以样式只在这里定义。
 */
export const SEGMENT_GROUP = "relative flex items-center gap-1 rounded-lg bg-foreground/4 p-0.5";

/** 传给 `<Glide className>` 的药丸样式 */
export const SEGMENT_PILL = "bg-card shadow-xs ring-1 ring-foreground/8";

/** 单个选项；选中时不铺底色（底色是滑动的药丸），只把文字提亮 */
export function segmentItem(on: boolean): string {
  return cn(
    "relative z-10 whitespace-nowrap rounded-md px-2.5 py-1 text-xs outline-none",
    "transition-[color,background-color] duration-150",
    "focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60",
    on ? "text-foreground" : "text-muted-foreground hover:bg-foreground/5 hover:text-foreground",
  );
}
