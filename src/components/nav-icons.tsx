import type { CSSProperties, ReactNode } from "react";

import { cn } from "@/lib/utils";
import "./nav-icons.css";

/**
 * 侧栏导航的自绘图标（24 格，线稿 + 淡色填充，颜色跟随 currentColor）。
 *
 * 动画见 nav-icons.css，做法照 lol-material-tool 的 icons.css：
 *   h-*  所在按钮悬停时播放一次的动作，终点就是静止状态；
 *   l-*  所在项选中（aria-selected="true"）时的循环动作，首尾无缝。
 * 两种动作挂在不同部件（或嵌套的 <g>）上，选中项被悬停时循环不中断。
 * 动作都顺着图形的意象：连线描出、指针倒拨、链环分合、手机滑入、闪电落下、齿轮转动。
 */
export interface NavIconProps {
  className?: string;
}

/** 淡色填充层：给线稿一点体积 */
const soft = { fill: "currentColor", stroke: "none", opacity: 0.14 } as const;
/** 细线：次要结构 */
const thin = { strokeWidth: 1.2, opacity: 0.6 } as const;
/** 悬停时描出的线：pathLength=1 + dasharray 1，静止时完整显示 */
const drawn = { pathLength: 1, strokeDasharray: "1 1" } as const;
/** 绕表盘中心（12,12）转，而不是绕部件自己的中心 */
const aroundCenter: CSSProperties = { transformBox: "view-box", transformOrigin: "12px 12px" };
const delay = (s: number): CSSProperties => ({ animationDelay: `${s}s` });

function Svg({ className, children }: NavIconProps & { children: ReactNode }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.6}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn("nav-ic", className)}
    >
      {children}
    </svg>
  );
}

/** 映射：本机端口方块经一条连线通到远端地球。悬停时连线从本机描到远端、地球弹一下；选中时一段光沿连线流过去 */
export function MappingIcon(p: NavIconProps) {
  const wire = "M10.25 17.5h4a3.25 3.25 0 0 0 3.25-3.25V10.75";
  return (
    <Svg {...p}>
      <rect {...soft} x="2.75" y="13.75" width="7.5" height="7.5" rx="2" />
      <rect x="2.75" y="13.75" width="7.5" height="7.5" rx="2" />
      <circle cx="6.5" cy="17.5" r="1.1" fill="currentColor" stroke="none" />
      <path className="nav-wire h-draw" {...drawn} d={wire} />
      <path className="l-flow" pathLength={1} strokeDasharray="0.18 0.82" strokeWidth={2.2} opacity={0} d={wire} />
      <g className="h-pop">
        <circle {...soft} cx="17.5" cy="6.75" r="4" />
        <circle cx="17.5" cy="6.75" r="4" />
        <path {...thin} d="M13.5 6.75h8" />
        <path {...thin} d="M17.5 2.75c1.15 1.1 1.75 2.45 1.75 4s-.6 2.9-1.75 4c-1.15-1.1-1.75-2.45-1.75-4s.6-2.9 1.75-4z" />
      </g>
    </Svg>
  );
}

/** 历史：带回拨箭头的表盘。悬停时外圈描出、指针倒拨一圈；选中时分针慢慢走 */
export function HistoryIcon(p: NavIconProps) {
  return (
    <Svg {...p}>
      <circle {...soft} cx="12" cy="12" r="8.5" />
      <path className="h-draw" {...drawn} d="M3.5 12a8.5 8.5 0 1 0 2.6-6.1L3.5 8.5" />
      <path d="M3.5 4v4.5H8" />
      <g className="h-rewind" style={aroundCenter}>
        <path d="M12 12l3 1.75" />
        <path className="l-tick" style={aroundCenter} d="M12 12V7.25" />
      </g>
      <circle cx="12" cy="12" r="0.9" fill="currentColor" stroke="none" />
    </Svg>
  );
}

/** 域名：两节扣在一起的链环。悬停时向两边分开再扣回、中间横杆描出；选中时两节轻轻一松一紧 */
export function DomainIcon(p: NavIconProps) {
  return (
    <Svg {...p}>
      <g className="h-apart-l">
        <path className="l-tug-l" d="M9.5 17H7.25a5 5 0 0 1 0-10H9.5" />
      </g>
      <g className="h-apart-r">
        <path className="l-tug-r" d="M14.5 7h2.25a5 5 0 0 1 0 10H14.5" />
      </g>
      <path className="h-draw" {...drawn} d="M8.5 12h7" />
    </Svg>
  );
}

/** Web：显示器与手机。悬停时手机从右侧滑入、屏幕内容描出；选中时两块屏幕的内容交替亮起，像在同步 */
export function WebIcon(p: NavIconProps) {
  return (
    <Svg {...p}>
      <rect {...soft} x="2" y="4" width="13" height="10" rx="2" />
      <rect x="2" y="4" width="13" height="10" rx="2" />
      <path d="M8.5 14v3.5M6 18h5" />
      <path className="h-draw l-seq" {...drawn} {...thin} d="M5 7.75h5.5" />
      <path className="h-draw l-seq" {...drawn} {...thin} style={delay(0.4)} d="M5 10.5h3.5" />
      <g className="h-slide">
        <rect {...soft} x="16.5" y="8" width="5.5" height="12" rx="1.5" />
        <rect x="16.5" y="8" width="5.5" height="12" rx="1.5" />
        <path className="l-seq" {...thin} style={delay(0.8)} d="M18.25 11.5h2" />
        <path d="M18.75 17.25h1" />
      </g>
    </Svg>
  );
}

/** 引擎（cloudflared）：云朵里一道闪电。悬停时云朵一跳、闪电落下；选中时闪电不时闪烁 */
export function EngineIcon(p: NavIconProps) {
  return (
    <Svg {...p}>
      <g className="h-hop">
        <path {...soft} d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9z" />
        <path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9z" />
      </g>
      <g className="h-strike">
        <path className="l-flicker" d="M13 10.5 10.75 14h3l-2.25 3.5" />
      </g>
    </Svg>
  );
}

/** 设置：齿轮。悬停时带回弹地转半圈、中心一弹；选中时慢慢转 */
export function SettingsIcon(p: NavIconProps) {
  const gear =
    "M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z";
  return (
    <Svg {...p}>
      <g className="h-turn" style={aroundCenter}>
        <g className="l-spin" style={aroundCenter}>
          <path {...soft} d={gear} />
          <path d={gear} />
        </g>
      </g>
      <circle className="h-pop" cx="12" cy="12" r="3" />
    </Svg>
  );
}
