import { useRef, useState } from "react";
import { Loader2 } from "lucide-react";

import { EngineGuard } from "@/components/engine-guard";
import { DomainsPage } from "@/components/pages/domains-page";
import { HistoryPage } from "@/components/pages/history-page";
import { MappingsPage } from "@/components/pages/mappings-page";
import { EnginePage } from "@/components/pages/engine-page";
import { SettingsPage } from "@/components/pages/settings-page";
import { WebPage } from "@/components/pages/web-page";
import { Sidebar, type Page } from "@/components/sidebar";
import { Titlebar } from "@/components/titlebar";
import { UpdateToast } from "@/components/update-toast";
import {
  useAutoStartFlags,
  useEngineStatus,
  useRestoreOnLaunch,
  useStartOutcomes,
  useTunnelCounts,
  useTunnelMetrics,
  useTunnels,
} from "@/hooks/use-tunnels";
import { useEntrance } from "@/lib/motion";

export default function App() {
  const [page, setPage] = useState<Page>("mappings");
  // 切页时内容淡入，而不是瞬间替换（与 vibe-atlas 一致）
  const pageRef = useRef<HTMLDivElement>(null);
  useEntrance(pageRef, page);

  const engine = useEngineStatus();
  const tunnels = useTunnels();
  const counts = useTunnelCounts();
  const autoStartFlags = useAutoStartFlags();
  const metrics = useTunnelMetrics();

  // 引擎确认可用后才重建，否则每条都会以「未找到 cloudflared」失败。
  useRestoreOnLaunch(engine.data?.available === true);

  const ready = engine.data?.available === true;
  const items = tunnels.data ?? [];
  // 点「映射」后条目先以建立中出现，结果出来时在这里提示
  useStartOutcomes(items);
  const flags = autoStartFlags.data ?? {};
  const activeCount = counts.data?.active ?? 0;

  function renderPage() {
    // 引擎页与设置页在引擎缺失时也必须可达——
    // 修复入口（安装命令、重新检测）就在引擎页上，
    // 把它挡在引擎守卫后面等于「要先有引擎才能去装引擎」。
    if (page === "engine") {
      return (
        <EnginePage
          engine={engine.data}
          onRecheck={() => void engine.refetch()}
          isRechecking={engine.isFetching}
        />
      );
    }

    if (page === "settings") {
      return <SettingsPage />;
    }

    // 填 Token、看域名记录都不需要引擎，同样不挡在引擎守卫后面
    if (page === "domains") {
      return <DomainsPage tunnels={items} />;
    }

    if (engine.isPending) {
      return (
        <div className="flex h-full items-center justify-center">
          <Loader2 className="size-6 animate-spin text-muted-foreground" />
        </div>
      );
    }

    if (!ready) {
      return (
        <EngineGuard
          onRetry={() => void engine.refetch()}
          isRetrying={engine.isFetching}
        />
      );
    }

    if (page === "history") {
      return (
        <HistoryPage
          tunnels={items}
          totalCreated={counts.data?.totalCreated ?? 0}
        />
      );
    }

    if (page === "web") {
      return <WebPage />;
    }

    return (
      <MappingsPage
        tunnels={items}
        autoStartFlags={flags}
        metrics={metrics.data ?? {}}
      />
    );
  }

  return (
    // 窗口已无系统边框，这里自己补一圈描边，否则浅色主题下窗口与桌面糊在一起
    <div className="flex h-screen flex-col overflow-hidden border border-border bg-background">
      {/* 运行数只在侧栏「映射」角标上显示一处，顶栏不再重复 */}
      <Titlebar />

      <div className="flex min-h-0 flex-1">
        <Sidebar page={page} onChange={setPage} activeCount={activeCount} />
        <main className="flex-1 overflow-y-auto">
          {/* 布局随窗口宽度伸缩：窄窗口撑满，宽窗口不至于把卡片拉得过长 */}
          <div ref={pageRef} className="mx-auto w-full max-w-5xl p-6">
            {renderPage()}
          </div>
        </main>
      </div>

      {/* 新版本提示：右下角，与 vibe-atlas 一致 */}
      <UpdateToast activeCount={activeCount} />
    </div>
  );
}
