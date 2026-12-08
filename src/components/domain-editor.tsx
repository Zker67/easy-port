import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link2, Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Hint } from "@/components/ui/tooltip";
import {
  useCloudflareStatus,
  useCloudflareZones,
} from "@/hooks/use-cloudflare";
import { useBindDomain, useUnbindDomain } from "@/hooks/use-tunnels";
import type { Tunnel } from "@/lib/tunnel-api";
import { cn } from "@/lib/utils";

/** 二次确认的等待窗口，与断开按钮一致 */
const CONFIRM_WINDOW_MS = 3000;

/** 与 Go 侧 cloudflare.NormalizeSub 一致：单段、小写字母数字与连字符 */
export const SUB_RE = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

/**
 * 卡片链接行里的自有域名入口：未绑定时是「绑定自有域名」，已绑定时是域名标记 + 解绑。
 *
 * 没填 Cloudflare Token 时不出现——入口在「域名」页，卡片上不常驻一个用不了的按钮。
 * 绑定表单（`DomainBindForm`）由卡片在下方另起一行展开，不挤在链接行里。
 * `revealClassName` 给低频操作用：卡片据此做成悬停才浮现。
 */
export function DomainEditor({
  tunnel,
  onStartBind,
  revealClassName,
}: {
  tunnel: Tunnel;
  onStartBind: () => void;
  revealClassName?: string;
}) {
  const status = useCloudflareStatus();
  const configured = status.data?.configured ?? false;
  if (tunnel.hostname) {
    return (
      <span className="inline-flex shrink-0 items-center gap-1 text-xs text-muted-foreground">
        <Hint label="自有域名：重连后链接不变">
          <span role="img" aria-label="自有域名" className="inline-flex">
            <Link2 className="size-3 text-foreground/80" />
          </span>
        </Hint>
        <span className={cn("inline-flex", revealClassName)}>
          <UnbindDomainButton tunnel={tunnel} />
        </span>
      </span>
    );
  }

  if (!configured) return null;

  return (
    <Hint label="用你在 Cloudflare 上的域名代替随机链接，重启后不变">
      <button
        type="button"
        onClick={onStartBind}
        className={cn(
          "inline-flex shrink-0 items-center gap-1 rounded py-0.5 text-xs outline-none transition-[color,opacity]",
          "text-muted-foreground/50 hover:text-muted-foreground",
          "focus-visible:text-foreground focus-visible:underline focus-visible:underline-offset-2",
          revealClassName,
        )}
      >
        <Link2 className="size-3" />
        绑定自有域名
      </button>
    </Hint>
  );
}

/** 绑定表单：子域名前缀 + 域名下拉，就地展开，不弹窗，与备注的就地编辑一致 */
export function DomainBindForm({
  tunnel,
  onDone,
}: {
  tunnel: Tunnel;
  onDone: () => void;
}) {
  const bind = useBindDomain();
  return (
    <BindForm
      tunnel={tunnel}
      pending={bind.isPending}
      onCancel={onDone}
      onSubmit={(zoneId, sub) =>
        bind.mutate({ id: tunnel.id, zoneId, sub }, { onSuccess: onDone })
      }
    />
  );
}

function BindForm({
  tunnel,
  pending,
  onCancel,
  onSubmit,
}: {
  tunnel: Tunnel;
  pending: boolean;
  onCancel: () => void;
  onSubmit: (zoneId: string, sub: string) => void;
}) {
  const zones = useCloudflareZones(true);
  const active = (zones.data ?? []).filter((z) => z.active);
  const [zoneId, setZoneId] = useState("");
  const [sub, setSub] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => inputRef.current?.focus(), []);

  // 域名列表到了之后默认选第一个可用的
  const selected = zoneId || active[0]?.id || "";
  const zoneName = active.find((z) => z.id === selected)?.name;

  const subValid = SUB_RE.test(sub);
  const subInvalid = sub !== "" && !subValid;
  const running = tunnel.status.kind === "running";

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!subValid || !selected || pending) return;
    onSubmit(selected, sub);
  }

  let hint: string | null = null;
  if (zones.isPending) hint = "正在读取域名列表…";
  else if (zones.isError) hint = String(zones.error);
  else if (active.length === 0) hint = "账号下没有已生效的域名";
  else if (subInvalid) hint = "只能用小写字母、数字和连字符，且只能一段";
  else if (pending) hint = "正在 Cloudflare 上创建隧道和 DNS 记录…";
  else if (running && subValid && zoneName)
    hint = `绑定后链接改为 https://${sub}.${zoneName}，当前链接会失效`;

  return (
    <div className="space-y-1">
      <form
        onSubmit={handleSubmit}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          }
        }}
        className="flex flex-wrap items-center gap-1.5"
      >
        <div
          className={cn(
            "flex h-7 items-center rounded-md border bg-transparent pl-2 text-xs",
            "focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/40",
            subInvalid && "border-destructive/60",
          )}
        >
          <input
            ref={inputRef}
            value={sub}
            onChange={(e) => setSub(e.target.value.toLowerCase().replace(/\s/g, ""))}
            maxLength={63}
            placeholder="demo"
            autoComplete="off"
            aria-label="子域名前缀"
            aria-invalid={subInvalid}
            className="selectable w-24 bg-transparent font-mono outline-none placeholder:text-muted-foreground/50"
          />
          <span className="select-none pr-0.5 font-mono text-muted-foreground">.</span>
          <Select value={selected} onValueChange={setZoneId} disabled={active.length === 0}>
            <SelectTrigger
              size="sm"
              className="h-6 border-0 bg-transparent px-1 font-mono text-xs shadow-none focus-visible:ring-0"
              aria-label="域名"
            >
              <SelectValue placeholder="选择域名" />
            </SelectTrigger>
            <SelectContent align="start">
              {(zones.data ?? []).map((z) => (
                <SelectItem key={z.id} value={z.id} disabled={!z.active} className="font-mono text-xs">
                  {z.active ? z.name : `${z.name}（未生效）`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <Button type="submit" size="xs" disabled={!subValid || !selected || pending}>
          {pending && <Loader2 className="animate-spin" />}
          {pending ? "绑定中" : "绑定"}
        </Button>
        <Button type="button" size="xs" variant="ghost" onClick={onCancel} disabled={pending}>
          取消
        </Button>
      </form>
      {hint && (
        <p
          role="status"
          aria-live="polite"
          className={cn(
            "text-[11px]",
            subInvalid || zones.isError ? "text-destructive" : "text-muted-foreground",
          )}
        >
          {hint}
        </p>
      )}
    </div>
  );
}

/**
 * 解绑按钮：点两次确认（会删 Cloudflare 上的 DNS 记录与隧道）。
 * 映射卡片与「域名」页共用，保证两处行为和文案一致。
 */
export function UnbindDomainButton({ tunnel }: { tunnel: Tunnel }) {
  const status = useCloudflareStatus();
  const configured = status.data?.configured ?? false;
  const unbind = useUnbindDomain();
  const [confirming, setConfirming] = useState(false);

  useEffect(() => {
    if (!confirming) return;
    const timer = setTimeout(() => setConfirming(false), CONFIRM_WINDOW_MS);
    return () => clearTimeout(timer);
  }, [confirming]);

  const busy = unbind.isPending;
  return (
    <Hint
      label={
        !configured
          ? "先填写 Cloudflare API Token 才能解绑"
          : confirming
            ? "再次点击确认解绑"
            : "解绑并删除 Cloudflare 上的隧道与 DNS 记录；运行中的会改用随机链接"
      }
    >
      {/* 外套 span：disabled 的按钮收不到指针事件，提示会不显示（不变量 7） */}
      <span className="inline-flex">
        <button
          type="button"
          disabled={busy || !configured}
          onClick={() => {
            if (!confirming) {
              setConfirming(true);
              return;
            }
            setConfirming(false);
            unbind.mutate({ id: tunnel.id, hostname: tunnel.hostname! });
          }}
          onBlur={() => setConfirming(false)}
          aria-label={confirming ? "确认解绑自有域名" : "解绑自有域名"}
          className={cn(
            "inline-flex items-center gap-1 rounded px-1 text-xs outline-none transition-colors",
            "focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-50",
            confirming
              ? "text-destructive"
              : "text-muted-foreground/70 hover:text-foreground",
          )}
        >
          {busy && <Loader2 className="size-3 animate-spin" />}
          {busy ? "解绑中" : confirming ? "确认解绑?" : "解绑"}
        </button>
      </span>
    </Hint>
  );
}
