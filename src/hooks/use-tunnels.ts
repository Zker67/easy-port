import { useCallback, useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { useInvalidateRecords } from "@/hooks/use-cloudflare";
import { tunnelApi, webApi, type Tunnel } from "@/lib/tunnel-api";

const KEYS = {
  engine: ["engine"] as const,
  tunnels: ["tunnels"] as const,
  counts: ["counts"] as const,
  autoStart: ["auto-start"] as const,
  allTags: ["all-tags"] as const,
  metrics: ["metrics"] as const,
};

/** cloudflared 可用性只需查一次，除非用户手动重试 */
export function useEngineStatus() {
  return useQuery({
    queryKey: KEYS.engine,
    queryFn: tunnelApi.checkEngine,
    staleTime: Infinity,
    retry: false,
  });
}

/** 有建立中的条目时的轮询间隔：链接通常几秒内就到，3 秒一轮会让人干等 */
const STARTING_POLL_MS = 500;

export function useTunnels() {
  return useQuery({
    queryKey: KEYS.tunnels,
    queryFn: tunnelApi.list,
    refetchInterval: (query) =>
      query.state.data?.some((t) => t.status.kind === "starting")
        ? STARTING_POLL_MS
        : 3000,
  });
}

export function useTunnelCounts() {
  return useQuery({
    queryKey: KEYS.counts,
    queryFn: tunnelApi.counts,
    refetchInterval: 3000,
  });
}

/**
 * 各条映射的访问统计。
 *
 * 单独一个 query 而不是并进 list：抓取要向每条隧道的指标端口发 HTTP 请求，
 * 失败或变慢时不该拖累列表本身的刷新。
 */
export function useTunnelMetrics() {
  return useQuery({
    queryKey: KEYS.metrics,
    queryFn: tunnelApi.metrics,
    refetchInterval: 3000,
  });
}

export function useAutoStartFlags() {
  return useQuery({
    queryKey: KEYS.autoStart,
    queryFn: tunnelApi.autoStartFlags,
    refetchInterval: 3000,
  });
}

/** 建立隧道的最长等待秒数，来自 Go 侧常量 */
export function useUrlTimeoutSecs() {
  const query = useQuery({
    queryKey: ["url-timeout"] as const,
    queryFn: tunnelApi.urlTimeoutSecs,
    staleTime: Infinity,
  });
  return query.data ?? 30;
}

/**
 * 建立隧道期间的递进等待文案。
 *
 * 存在原因：cloudflared 最长可能等 30 秒，期间建立中的卡片若只写「启动中」，
 * 用户的合理判断是「卡死了」而不是「在等」。这里纯前端计时（从卡片进入建立中算起），
 * 不需要 Go 侧回报进度。
 */
export function useWaitingHint(active: boolean, timeoutSecs: number): string | null {
  const [elapsed, setElapsed] = useState(0);

  useEffect(() => {
    if (!active) {
      setElapsed(0);
      return;
    }
    const started = Date.now();
    const timer = setInterval(() => {
      setElapsed(Math.floor((Date.now() - started) / 1000));
    }, 500);
    return () => clearInterval(timer);
  }, [active]);

  if (!active) return null;
  if (elapsed < 3) return "正在启动 cloudflared…";
  if (elapsed < 10) return "正在向 Cloudflare 申请公网域名…";
  return `仍在等待，网络较慢时最长需要 ${timeoutSecs} 秒（已等待 ${elapsed} 秒）`;
}

/** 引用保持稳定，供 effect 依赖使用 */
function useInvalidate() {
  const qc = useQueryClient();
  return useCallback(() => {
    void qc.invalidateQueries({ queryKey: KEYS.tunnels });
    void qc.invalidateQueries({ queryKey: KEYS.counts });
    void qc.invalidateQueries({ queryKey: KEYS.autoStart });
    // 标签列表随条目变化：改标签、删条目都可能让某个标签凭空出现或消失
    void qc.invalidateQueries({ queryKey: KEYS.allTags });
  }, [qc]);
}

/**
 * 桌面端发起、还没出结果的建立（条目 id）。
 *
 * Create 校验通过就返回建立中的条目，链接要靠列表轮询看到；这里记下哪些是本窗口发起的，
 * 结果出来时只为它们弹提示——启动时的自动重连、Web 控制台开的映射各有各的提示，不重复。
 * 只用于决定弹不弹提示，不参与渲染，所以放模块级集合而不是状态。
 */
const pendingStarts = new Set<string>();

export function useCreateTunnel() {
  const qc = useQueryClient();
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({
      port,
      label,
      expireMinutes,
    }: {
      port: number;
      label?: string;
      expireMinutes?: number;
    }) => tunnelApi.create(port, label, expireMinutes),
    // 返回的是建立中的条目：先写进列表缓存，卡片立刻出现，不等下一轮轮询。
    // 先写缓存再登记：跟进时列表里已有它（建立中），不会把还没刷新的旧列表当成「已删除」而漏掉提示
    onSuccess: (tunnel) => {
      qc.setQueryData<Tunnel[]>(KEYS.tunnels, (old = []) =>
        old.some((t) => t.id === tunnel.id)
          ? old.map((t) => (t.id === tunnel.id ? tunnel : t))
          : [tunnel, ...old],
      );
      pendingStarts.add(tunnel.id);
      invalidate();
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

/**
 * 跟进本窗口发起的建立：转为运行中时提示已映射并附上链接，失败时提示原因。
 * 被取消或被删除的是用户自己的操作，不再提示。挂在 App 上，切页不影响。
 */
export function useStartOutcomes(tunnels: Tunnel[]) {
  useEffect(() => {
    for (const id of pendingStarts) {
      const t = tunnels.find((x) => x.id === id);
      if (t?.status.kind === "starting") continue;
      pendingStarts.delete(id);
      if (t?.status.kind === "running") {
        toast.success(`端口 ${t.port} 已映射`, {
          description: t.publicUrl ?? undefined,
        });
      } else if (t?.status.kind === "failed") {
        toast.error(`端口 ${t.port} 映射失败：${t.status.message}`);
      }
    }
  }, [tunnels]);
}

export function useSetExpiry() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, minutes }: { id: string; minutes: number | null }) =>
      tunnelApi.setExpiry(id, minutes),
    onSuccess: (_deadline, { minutes }) => {
      invalidate();
      toast.success(
        minutes === null
          ? "已取消定时关闭"
          : `将在 ${formatDuration(minutes)}后自动断开`,
      );
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

/** 把分钟数写成中文时长，例如 90 → 1 小时 30 分钟 */
export function formatDuration(minutes: number): string {
  if (minutes < 60) return `${minutes} 分钟`;
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return m === 0 ? `${h} 小时` : `${h} 小时 ${m} 分钟`;
}

/**
 * 到期倒计时文本，每秒刷新；`expiresAt` 为空时返回 null。
 *
 * 只做展示，真正的断开由 Go 侧定时任务负责——
 * 前端计时不可靠（窗口最小化、系统休眠都会影响），不能拿它当执行依据。
 */
export function useCountdown(expiresAt: string | null): string | null {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (!expiresAt) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [expiresAt]);

  if (!expiresAt) return null;

  const remain = Math.max(0, new Date(expiresAt).getTime() - now);
  const total = Math.floor(remain / 1000);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;

  if (total <= 0) return "即将断开";
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  return `${m}:${String(s).padStart(2, "0")}`;
}

/**
 * 带上 port 只为让提示语能分辨是哪一条，command 签名未变。
 * 建立中的条目调 stop 就是取消建立，`cancel` 只改提示语。
 */
export function useStopTunnel() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id }: { id: string; port: number; cancel?: boolean }) =>
      tunnelApi.stop(id),
    onSuccess: (_data, { port, cancel }) => {
      invalidate();
      toast.success(
        cancel ? `已取消建立端口 ${port} 的映射` : `端口 ${port} 的映射已断开`,
      );
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

export function useRemoveTunnel() {
  const invalidate = useInvalidate();
  const invalidateRecords = useInvalidateRecords();
  return useMutation({
    mutationFn: ({ id }: { id: string; port: number }) => tunnelApi.remove(id),
    onSuccess: (_data, { port }) => {
      toast.success(`端口 ${port} 的记录已移除`);
    },
    onError: (err: string) => toast.error(String(err)),
    // 失败也要刷新：绑定了自有域名的条目会先被断开，再因云端清理失败而保留
    onSettled: () => {
      invalidate();
      invalidateRecords();
    },
  });
}

/** 绑定自有域名。运行中的映射会断开后用新域名重连 */
export function useBindDomain() {
  const invalidate = useInvalidate();
  const invalidateRecords = useInvalidateRecords();
  return useMutation({
    mutationFn: ({ id, zoneId, sub }: { id: string; zoneId: string; sub: string }) =>
      tunnelApi.bindDomain(id, zoneId, sub),
    onSuccess: (tunnel) => {
      toast.success(`已绑定 ${tunnel.hostname}`);
    },
    onError: (err: string) => toast.error(String(err)),
    onSettled: () => {
      invalidate();
      invalidateRecords();
    },
  });
}

/** 解绑自有域名，同时删掉 Cloudflare 上的隧道与 DNS 记录 */
export function useUnbindDomain() {
  const invalidate = useInvalidate();
  const invalidateRecords = useInvalidateRecords();
  return useMutation({
    mutationFn: ({ id }: { id: string; hostname: string }) => tunnelApi.unbindDomain(id),
    onSuccess: (_t, { hostname }) => {
      toast.success(`已解绑 ${hostname}，Cloudflare 上的记录已删除`);
    },
    onError: (err: string) => toast.error(String(err)),
    onSettled: () => {
      invalidate();
      invalidateRecords();
    },
  });
}

/** 修改备注。成功提示刻意从简：这是高频轻量操作，不该每次都弹一条 toast */
export function useSetLabel() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, label }: { id: string; label: string | null }) =>
      tunnelApi.setLabel(id, label),
    onSuccess: invalidate,
    onError: (err: string) => toast.error(String(err)),
  });
}

/** 当前用到的全部标签。随条目变化，跟着列表一起轮询 */
export function useAllTags() {
  return useQuery({
    queryKey: KEYS.allTags,
    queryFn: tunnelApi.allTags,
    refetchInterval: 3000,
  });
}

export function useSetTags() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, tags }: { id: string; tags: string[] }) =>
      tunnelApi.setTags(id, tags),
    onSuccess: invalidate,
    onError: (err: string) => toast.error(String(err)),
  });
}

export function useSetFavorite() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, favorite }: { id: string; favorite: boolean }) =>
      tunnelApi.setFavorite(id, favorite),
    onSuccess: invalidate,
    onError: (err: string) => toast.error(String(err)),
  });
}

/** 归档单条：从映射页移走，记录保留在历史页 */
export function useSetArchived() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, archived }: { id: string; archived: boolean }) =>
      tunnelApi.setArchived(id, archived),
    onSuccess: (_data, { archived }) => {
      invalidate();
      toast.success(archived ? "已归档，可在历史中找到" : "已恢复到映射列表");
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

/** 一键归档映射页里所有已断开的条目 */
export function useArchiveInactive() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: tunnelApi.archiveInactive,
    onSuccess: (count) => {
      invalidate();
      toast.success(
        count > 0 ? `已归档 ${count} 条已断开的映射` : "没有可归档的映射",
      );
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

/** 彻底删除所有已归档记录（历史页的「清空」） */
export function usePurgeArchived() {
  const invalidate = useInvalidate();
  const invalidateRecords = useInvalidateRecords();
  return useMutation({
    mutationFn: tunnelApi.purgeArchived,
    onSuccess: (count) => {
      toast.success(count > 0 ? `已删除 ${count} 条记录` : "没有可删除的记录");
    },
    onError: (err: string) => toast.error(String(err)),
    // 部分失败时其余记录已删掉，同样要刷新
    onSettled: () => {
      invalidate();
      invalidateRecords();
    },
  });
}

export function useSetAutoStart() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      tunnelApi.setAutoStart(id, enabled),
    onSuccess: invalidate,
    onError: (err: string) => toast.error(String(err)),
  });
}

/**
 * 启动时重建标记了自动重连的隧道，整个应用生命周期内只跑一次。
 *
 * 必须在确认引擎可用后调用；引擎不可用时重建必然逐条失败。
 */
export function useRestoreOnLaunch(enabled: boolean) {
  const invalidate = useInvalidate();
  const done = useRef(false);

  useEffect(() => {
    if (!enabled || done.current) return;
    done.current = true;

    void (async () => {
      // 启动时若读配置有告警（文件损坏等），先提示一次。
      const warning = await tunnelApi.startupWarning();
      if (warning) toast.warning(warning);

      // Web 控制台的自动开启与隧道重建互不依赖，先发起它
      void webApi.restore().then((started) => {
        if (started) toast.success("Web 远程控制台已自动开启");
      });

      const outcomes = await tunnelApi.restore();
      if (outcomes.length === 0) return;

      invalidate();
      const ok = outcomes.filter((o) => o.ok).length;
      if (ok > 0) toast.success(`已自动重连 ${ok} 条映射（随机链接为新分配，自有域名不变）`);
      for (const failed of outcomes.filter((o) => !o.ok)) {
        toast.error(`端口 ${failed.port} 自动重连失败：${failed.error}`);
      }
    })();
  }, [enabled, invalidate]);
}
