import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { call } from "@/lib/ipc";
import { Updates, type UpdateCheck } from "@/mygo";

const KEY = ["update-schedule"] as const;

/** 自动检查更新的方式与间隔，存在 state.json 的 prefs 段 */
export function useUpdateSchedule() {
  return useQuery({
    queryKey: KEY,
    queryFn: () => call(Updates.schedule()),
    staleTime: Infinity,
    retry: false,
  });
}

export function useSetUpdateSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ check, hours }: { check: UpdateCheck; hours: number }) =>
      call(Updates.setSchedule(check, hours)),
    onSuccess: (schedule) => qc.setQueryData(KEY, schedule),
    onError: (err) => toast.error(`保存失败：${String(err)}`),
  });
}
