import { useState, type FormEvent } from "react";
import { ArrowRight, ExternalLink, Info, Loader2, RefreshCw } from "lucide-react";

import { SUB_RE, UnbindDomainButton } from "@/components/domain-editor";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Hint } from "@/components/ui/tooltip";
import {
  useClearCloudflareToken,
  useCloudflareRecords,
  useCloudflareStatus,
  useCloudflareZones,
  useSetCloudflareToken,
} from "@/hooks/use-cloudflare";
import { useBindDomain } from "@/hooks/use-tunnels";
import { openUrl } from "@/lib/system";
import type { DnsRecord, Tunnel, Zone } from "@/lib/tunnel-api";
import { cn } from "@/lib/utils";

/** 创建 API Token 的页面 */
const CF_TOKENS_URL = "https://dash.cloudflare.com/profile/api-tokens";

/**
 * 「域名」页：Cloudflare Token + 账号下每个域名一张卡片。
 *
 * 每张卡片分两块：Easy Port 绑定的（可解绑、可新绑），
 * 以及域名下其他已占用主机名的记录（只读，让人知道哪些子域名已经被用了）。
 */
export function DomainsPage({ tunnels }: { tunnels: Tunnel[] }) {
  const status = useCloudflareStatus();
  const configured = status.data?.configured ?? false;
  const zones = useCloudflareZones(configured);

  return (
    <div className="space-y-4">
      <TokenCard />

      {configured &&
        (zones.isPending ? (
          <p className="px-1 text-xs text-muted-foreground">正在读取域名…</p>
        ) : zones.isError ? (
          <div className="flex items-center gap-2 px-1 text-xs text-destructive">
            {String(zones.error)}
            <Button variant="ghost" size="xs" onClick={() => void zones.refetch()}>
              <RefreshCw />
              重试
            </Button>
          </div>
        ) : (zones.data ?? []).length === 0 ? (
          <p className="px-1 text-xs text-muted-foreground">这个 Token 看不到任何域名</p>
        ) : (
          (zones.data ?? []).map((z) => <ZoneCard key={z.id} zone={z} tunnels={tunnels} />)
        ))}
    </div>
  );
}

/** Token 只进不出：保存后界面不再显示，想换只能重新粘贴 */
function TokenCard() {
  const status = useCloudflareStatus();
  const configured = status.data?.configured ?? false;
  const bound = status.data?.bound ?? 0;
  const setToken = useSetCloudflareToken();
  const clearToken = useClearCloudflareToken();
  const [replacing, setReplacing] = useState(false);
  const [token, setTokenDraft] = useState("");

  const showInput = !configured || replacing;

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!token.trim() || setToken.isPending) return;
    setToken.mutate(token, {
      onSuccess: () => {
        setTokenDraft("");
        setReplacing(false);
      },
    });
  }

  return (
    <Card>
      <CardContent className="space-y-3 py-4">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0 space-y-0.5">
            <div className="flex items-center gap-1.5">
              <span className="text-sm font-medium">Cloudflare API Token</span>
              <Hint
                label={`需要权限：${status.data?.permissions ?? ""}。加密保存在本机，界面不再显示`}
              >
                <button
                  type="button"
                  aria-label="Token 所需权限"
                  className="rounded-full text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <Info className="size-3.5" />
                </button>
              </Hint>
            </div>
            <p className="text-xs text-muted-foreground">
              {configured
                ? bound > 0
                  ? `已连接，${bound} 条映射在用自有域名`
                  : "已连接"
                : "填写后可把映射绑定到自己的域名"}
            </p>
          </div>
          <div className="flex shrink-0 gap-2">
            {configured && !replacing && (
              <Button variant="outline" size="sm" onClick={() => setReplacing(true)}>
                更换
              </Button>
            )}
            {configured && (
              <Hint
                label={
                  bound > 0
                    ? `还有 ${bound} 条映射绑定了自有域名，先解绑再移除`
                    : "移除 Token"
                }
              >
                <span className="inline-flex">
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={bound > 0 || clearToken.isPending}
                    onClick={() => clearToken.mutate()}
                  >
                    移除
                  </Button>
                </span>
              </Hint>
            )}
            {!configured && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => void openUrl(CF_TOKENS_URL).catch(() => {})}
              >
                <ExternalLink />
                去创建
              </Button>
            )}
          </div>
        </div>

        {showInput && (
          <form onSubmit={handleSubmit} className="flex items-center gap-2">
            <Input
              type="password"
              value={token}
              onChange={(e) => setTokenDraft(e.target.value)}
              placeholder="粘贴 API Token"
              autoComplete="off"
              spellCheck={false}
              aria-label="Cloudflare API Token"
              className="selectable h-8 font-mono"
              autoFocus={replacing}
            />
            <Button type="submit" size="sm" disabled={!token.trim() || setToken.isPending}>
              {setToken.isPending && <Loader2 className="animate-spin" />}
              {setToken.isPending ? "校验中" : "保存"}
            </Button>
            {replacing && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setReplacing(false);
                  setTokenDraft("");
                }}
              >
                取消
              </Button>
            )}
          </form>
        )}
      </CardContent>
    </Card>
  );
}

function ZoneCard({ zone, tunnels }: { zone: Zone; tunnels: Tunnel[] }) {
  const records = useCloudflareRecords(zone.id, zone.active);
  const suffix = "." + zone.name;
  const bound = tunnels
    .filter((t) => t.hostname?.endsWith(suffix))
    .sort((a, b) => a.hostname!.localeCompare(b.hostname!));
  const ours = new Set(bound.map((t) => t.hostname));
  const others = (records.data ?? []).filter((r) => !ours.has(r.name));

  return (
    <Card>
      <CardContent className="space-y-4 py-4">
        <div className="flex items-center gap-2">
          <span className="font-mono text-sm font-medium">{zone.name}</span>
          {!zone.active && (
            <Hint label="域名还没在 Cloudflare 生效（NS 未切换完成），生效后才能绑定">
              <Badge variant="outline" className="text-muted-foreground">
                未生效
              </Badge>
            </Hint>
          )}
          {zone.active && (
            <Hint label="重新读取 Cloudflare 上的记录">
              <Button
                variant="ghost"
                size="icon-xs"
                className="ml-auto"
                onClick={() => void records.refetch()}
                disabled={records.isFetching}
                aria-label={`刷新 ${zone.name} 的记录`}
              >
                <RefreshCw className={cn(records.isFetching && "animate-spin")} />
              </Button>
            </Hint>
          )}
        </div>

        <section className="space-y-1.5">
          <SectionTitle title="Easy Port 绑定" count={bound.length} />
          {bound.length === 0 ? (
            <p className="text-xs text-muted-foreground/60">还没有</p>
          ) : (
            <ul className="divide-y rounded-lg border">
              {bound.map((t) => (
                <BoundRow key={t.id} tunnel={t} />
              ))}
            </ul>
          )}
          {zone.active && <BindRow zone={zone} tunnels={tunnels} />}
        </section>

        {zone.active && (
          <section className="space-y-1.5">
            <SectionTitle
              title="已有记录"
              count={records.isSuccess ? others.length : undefined}
              hint="域名下已占用的子域名（A / AAAA / CNAME），Easy Port 不会动它们，也不能绑定同名的"
            />
            {records.isPending ? (
              <p className="text-xs text-muted-foreground">正在读取…</p>
            ) : records.isError ? (
              <p className="text-xs text-destructive">{String(records.error)}</p>
            ) : others.length === 0 ? (
              <p className="text-xs text-muted-foreground/60">没有</p>
            ) : (
              <ul className="divide-y rounded-lg border">
                {others.map((r) => (
                  <RecordRow key={r.id} record={r} zoneName={zone.name} />
                ))}
              </ul>
            )}
          </section>
        )}
      </CardContent>
    </Card>
  );
}

function SectionTitle({ title, count, hint }: { title: string; count?: number; hint?: string }) {
  return (
    <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
      {title}
      {count !== undefined && <span className="tabular-nums">{count}</span>}
      {hint && (
        <Hint label={hint}>
          <button
            type="button"
            aria-label={`${title}说明`}
            className="rounded-full outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Info className="size-3" />
          </button>
        </Hint>
      )}
    </div>
  );
}

function dotOf(t: Tunnel): { dot: string; text: string } {
  switch (t.status.kind) {
    case "running":
      return { dot: "bg-status-online", text: "运行中" };
    case "starting":
      return { dot: "bg-status-pending animate-pulse", text: "启动中" };
    case "failed":
      return { dot: "bg-status-error", text: t.status.message };
    default:
      return { dot: "bg-muted-foreground", text: "已断开" };
  }
}

function BoundRow({ tunnel }: { tunnel: Tunnel }) {
  const meta = dotOf(tunnel);
  const running = tunnel.status.kind === "running";
  const url = `https://${tunnel.hostname}`;
  const name = tunnel.label ?? tunnel.site?.title;

  return (
    <li className="flex items-center gap-2 px-3 py-2 text-xs">
      <Hint label={meta.text}>
        <span role="img" aria-label={meta.text} className={cn("size-2 shrink-0 rounded-full", meta.dot)} />
      </Hint>
      {running ? (
        <Hint label="在浏览器打开">
          <button
            type="button"
            onClick={() => void openUrl(url).catch(() => {})}
            className="selectable truncate font-mono outline-none hover:text-foreground hover:underline focus-visible:text-foreground focus-visible:underline"
          >
            {tunnel.hostname}
          </button>
        </Hint>
      ) : (
        <span className="selectable truncate font-mono text-muted-foreground">{tunnel.hostname}</span>
      )}
      <ArrowRight className="size-3 shrink-0 text-muted-foreground/60" />
      <span className="shrink-0 font-mono text-muted-foreground">localhost:{tunnel.port}</span>
      {name && <span className="min-w-0 truncate text-muted-foreground/70">{name}</span>}
      {tunnel.archived && (
        <Badge variant="outline" className="shrink-0 text-muted-foreground">
          已归档
        </Badge>
      )}
      <span className="ml-auto shrink-0">
        <UnbindDomainButton tunnel={tunnel} />
      </span>
    </li>
  );
}

/** 在这个域名下给一条映射绑定子域名 */
function BindRow({ zone, tunnels }: { zone: Zone; tunnels: Tunnel[] }) {
  const bind = useBindDomain();
  const candidates = tunnels
    .filter((t) => !t.hostname && !t.archived)
    .sort((a, b) => a.port - b.port);
  const [tunnelId, setTunnelId] = useState("");
  const [sub, setSub] = useState("");

  const selected = candidates.some((t) => t.id === tunnelId) ? tunnelId : "";
  const subValid = SUB_RE.test(sub);
  const subInvalid = sub !== "" && !subValid;

  if (candidates.length === 0) {
    return (
      <p className="text-xs text-muted-foreground/60">
        要绑定新的子域名，先到「映射」页建立一条映射
      </p>
    );
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!selected || !subValid || bind.isPending) return;
    bind.mutate(
      { id: selected, zoneId: zone.id, sub },
      {
        onSuccess: () => {
          setSub("");
          setTunnelId("");
        },
      },
    );
  }

  return (
    <div className="space-y-1">
      <form onSubmit={handleSubmit} className="flex flex-wrap items-center gap-1.5 pt-1">
        <div
          className={cn(
            "flex h-7 items-center rounded-md border pl-2 text-xs",
            "focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/40",
            subInvalid && "border-destructive/60",
          )}
        >
          <input
            value={sub}
            onChange={(e) => setSub(e.target.value.toLowerCase().replace(/\s/g, ""))}
            maxLength={63}
            placeholder="demo"
            autoComplete="off"
            aria-label={`${zone.name} 的子域名前缀`}
            aria-invalid={subInvalid}
            className="selectable w-24 bg-transparent font-mono outline-none placeholder:text-muted-foreground/50"
          />
          <span className="select-none pr-2 font-mono text-muted-foreground">.{zone.name}</span>
        </div>
        <ArrowRight className="size-3 text-muted-foreground/60" />
        <Select value={selected} onValueChange={setTunnelId}>
          <SelectTrigger size="sm" className="h-7 text-xs" aria-label="选择映射">
            <SelectValue placeholder="选择映射" />
          </SelectTrigger>
          <SelectContent align="start">
            {candidates.map((t) => {
              const name = t.label ?? t.site?.title;
              return (
                <SelectItem key={t.id} value={t.id} className="text-xs">
                  <span className="font-mono">localhost:{t.port}</span>
                  {name && <span className="text-muted-foreground">{name}</span>}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
        <Button type="submit" size="xs" disabled={!selected || !subValid || bind.isPending}>
          {bind.isPending && <Loader2 className="animate-spin" />}
          {bind.isPending ? "绑定中" : "绑定"}
        </Button>
      </form>
      {(subInvalid || bind.isPending) && (
        <p
          role="status"
          aria-live="polite"
          className={cn("text-[11px]", subInvalid ? "text-destructive" : "text-muted-foreground")}
        >
          {subInvalid
            ? "只能用小写字母、数字和连字符，且只能一段"
            : "正在 Cloudflare 上创建隧道和 DNS 记录…"}
        </p>
      )}
    </div>
  );
}

function RecordRow({ record, zoneName }: { record: DnsRecord; zoneName: string }) {
  // 根域名显示 @，与 Cloudflare 后台一致
  const short =
    record.name === zoneName ? "@" : record.name.slice(0, -(zoneName.length + 1)) || record.name;
  return (
    <li className="flex items-center gap-2 px-3 py-2 text-xs">
      <Hint label={record.name}>
        <span className="selectable w-28 shrink-0 truncate font-mono">{short}</span>
      </Hint>
      <span className="w-12 shrink-0 font-mono text-muted-foreground">{record.type}</span>
      <Hint label={record.content}>
        <span className="selectable min-w-0 truncate font-mono text-muted-foreground">
          {record.content}
        </span>
      </Hint>
      <span className="ml-auto flex shrink-0 gap-1">
        {record.tunnel && (
          <Badge variant="outline" className="text-muted-foreground">
            隧道
          </Badge>
        )}
        {record.proxied && (
          <Hint label="经 Cloudflare 代理（橙色云）">
            <Badge variant="outline" className="border-status-pending/50 text-status-pending">
              代理
            </Badge>
          </Hint>
        )}
      </span>
    </li>
  );
}
