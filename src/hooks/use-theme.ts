import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { getTheme, setTheme, type ThemeSource } from "@/lib/system";

const KEY = ["theme"] as const;

/**
 * 外观设置。存在 Go 侧（state.json），开窗前就套用，
 * 页面本身由 index.html 里的脚本跟随 prefers-color-scheme 切 .dark。
 */
export function useTheme() {
  return useQuery({
    queryKey: KEY,
    queryFn: getTheme,
    staleTime: Infinity,
    retry: false,
  });
}

export function useSetTheme() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (next: ThemeSource) => {
      await setTheme(next);
      return next;
    },
    onSuccess: (next) => qc.setQueryData(KEY, next),
    onError: (err) => toast.error(`切换外观失败：${String(err)}`),
  });
}
