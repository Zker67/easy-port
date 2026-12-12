import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { getCloseAction, setCloseAction, type CloseAction } from "@/lib/system";

const KEY = ["close-action"] as const;

/**
 * 关闭主窗口时缩到托盘还是退出。存在 Go 侧（state.json 的 prefs），
 * 关窗那一刻由 Go 侧读取，前端只负责展示与修改。
 */
export function useCloseAction() {
  return useQuery({
    queryKey: KEY,
    queryFn: getCloseAction,
    staleTime: Infinity,
    retry: false,
  });
}

export function useSetCloseAction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (next: CloseAction) => {
      await setCloseAction(next);
      return next;
    },
    onSuccess: (next) => qc.setQueryData(KEY, next),
    onError: (err) => toast.error(`设置失败：${String(err)}`),
  });
}
