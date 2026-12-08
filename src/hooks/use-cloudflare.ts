import { useCallback } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { cloudflareApi } from "@/lib/tunnel-api";

const KEYS = {
  status: ["cloudflare-status"] as const,
  zones: ["cloudflare-zones"] as const,
  records: ["cloudflare-records"] as const,
};

/** 域名下的记录。要走网络，不轮询；绑定 / 解绑 / 删除后由 useInvalidateRecords 刷新 */
export function useCloudflareRecords(zoneId: string, enabled: boolean) {
  return useQuery({
    queryKey: [...KEYS.records, zoneId],
    queryFn: () => cloudflareApi.records(zoneId),
    enabled,
    staleTime: 60_000,
    retry: false,
  });
}

/** 刷新所有域名的记录：绑定、解绑、删除映射都会改动云端 DNS */
export function useInvalidateRecords() {
  const qc = useQueryClient();
  return useCallback(() => {
    void qc.invalidateQueries({ queryKey: KEYS.records });
  }, [qc]);
}

export function useCloudflareStatus() {
  return useQuery({
    queryKey: KEYS.status,
    queryFn: cloudflareApi.status,
    // 绑定数随映射变化，跟着列表一起刷新
    refetchInterval: 3000,
  });
}

/** 账号下的域名。要走网络，只在已配置时取，且不轮询 */
export function useCloudflareZones(enabled: boolean) {
  return useQuery({
    queryKey: KEYS.zones,
    queryFn: cloudflareApi.zones,
    enabled,
    staleTime: 5 * 60_000,
    retry: false,
  });
}

export function useSetCloudflareToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (token: string) => cloudflareApi.setToken(token),
    onSuccess: (zones) => {
      qc.setQueryData(KEYS.zones, zones);
      void qc.invalidateQueries({ queryKey: KEYS.status });
      toast.success(`已连接 Cloudflare，找到 ${zones.length} 个域名`);
    },
    onError: (err: string) => toast.error(String(err)),
  });
}

export function useClearCloudflareToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: cloudflareApi.clearToken,
    onSuccess: () => {
      qc.removeQueries({ queryKey: KEYS.zones });
      void qc.invalidateQueries({ queryKey: KEYS.status });
      toast.success("已移除 Cloudflare Token");
    },
    onError: (err: string) => toast.error(String(err)),
  });
}
