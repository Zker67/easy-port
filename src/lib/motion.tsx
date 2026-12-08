import { useLayoutEffect, useRef, type RefObject } from "react";

import { cn } from "@/lib/utils";

// 主窗口的动效，照 vibe-atlas 的 src/lib/motion.tsx 搬来，手感一致：
// 选中高亮滑到新选中项、切页时内容淡入。弹簧曲线见 index.css 的 --spring-pop。
// 系统开了「减少动态效果」时都不播。

/** 系统是否要求减少动态效果 */
export function reducedMotion(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

/** el 相对 root（测量基准元素）的位置，不计 transform */
function offsetIn(el: HTMLElement, root: Element | null): { left: number; top: number } {
  let left = 0;
  let top = 0;
  let at: HTMLElement | null = el;
  while (at && at !== root) {
    left += at.offsetLeft;
    top += at.offsetTop;
    at = at.offsetParent as HTMLElement | null;
  }
  return { left, top };
}

/** 默认认作「选中」的标记 */
const PICKED =
  '[data-state="on"], [aria-pressed="true"], [aria-selected="true"], [aria-checked="true"], [data-state="active"], [data-active="true"]';

/**
 * 选中项下方的高亮块，切换时用弹簧滑到新选中项，并跟随它的尺寸和圆角。
 *
 * 用法：作为容器的**第一个子元素**；选项本身 `relative z-10` 盖在它上面；
 * 容器（或更上层）必须是定位元素。没有选中项时淡出。
 * 选中态的底色由这里画，选项自己在选中时不要再铺底色，否则滑动时会看到两块。
 */
export function Glide({ className, selector = PICKED }: { className?: string; selector?: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    const glide = ref.current;
    const parent = glide?.parentElement;
    if (!glide || !parent) return;
    let shown = false;
    const place = () => {
      const picked = [...parent.querySelectorAll<HTMLElement>(selector)].find((el) => el !== glide);
      if (!picked || !picked.offsetParent) {
        glide.style.opacity = "0";
        shown = false;
        return;
      }
      const at = offsetIn(picked, glide.offsetParent);
      // 第一次出现时直接落在选中项上、只淡入，不从左上角滑过来
      if (!shown) glide.style.transitionProperty = "opacity";
      glide.style.transform = `translate(${at.left}px, ${at.top}px)`;
      glide.style.width = `${picked.offsetWidth}px`;
      glide.style.height = `${picked.offsetHeight}px`;
      glide.style.borderRadius = getComputedStyle(picked).borderRadius;
      glide.style.opacity = "1";
      if (!shown) {
        void glide.offsetWidth; // 先让位置生效，再恢复过渡
        glide.style.transitionProperty = "";
        shown = true;
      }
    };
    place();
    // 侧栏拖宽、收起，选项文字变化时都要跟着重新定位
    const sizes = new ResizeObserver(place);
    const watch = () => {
      sizes.disconnect();
      sizes.observe(parent);
      for (const child of parent.children) if (child !== glide) sizes.observe(child);
    };
    watch();
    const changes = new MutationObserver((records) => {
      if (records.some((r) => r.type === "childList")) watch();
      place();
    });
    changes.observe(parent, {
      subtree: true,
      childList: true,
      attributes: true,
      attributeFilter: ["data-state", "aria-pressed", "aria-selected", "aria-checked", "data-active", "class"],
    });
    return () => {
      sizes.disconnect();
      changes.disconnect();
    };
  }, [selector]);
  return (
    <span
      ref={ref}
      aria-hidden
      style={{ opacity: 0 }}
      className={cn(
        "pointer-events-none absolute top-0 left-0",
        "transition-[transform,width,height,opacity,background-color,box-shadow,border-radius]",
        "duration-[var(--spring-pop-duration)] ease-[var(--spring-pop)] motion-reduce:transition-none",
        className,
      )}
    />
  );
}

/** key 变化时让 ref 的元素淡入一次（首次挂载不播），用于切页 */
export function useEntrance(ref: RefObject<HTMLElement | null>, key: string) {
  const last = useRef(key);
  useLayoutEffect(() => {
    if (last.current === key) return;
    last.current = key;
    if (reducedMotion()) return;
    ref.current?.animate(
      [
        { opacity: 0, transform: "translateY(4px)" },
        { opacity: 1, transform: "none" },
      ],
      { duration: 220, easing: "cubic-bezier(0.2, 0.8, 0.2, 1)" },
    );
  }, [ref, key]);
}
