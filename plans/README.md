# 计划文档索引

> 单一入口：所有实施计划、设计草案、改进追踪和验收状态都在 `plans/` 目录下管理。当前项目长期事实以 `docs/` 为准。

## 何时创建计划

- 新项目启动或需要明确架构边界时。
- 重大重构、跨模块改动或高风险变更前。
- 新功能涉及多个阶段、多个文件或需要验收标准时。

## 与其他文档的边界

- `docs/`：当前代码和程序的长期事实。计划完成后，把稳定结论同步到对应 `docs/` 文档。
- `references/`：外部文档和外部仓库参考。计划可链接参考资料，但不复制外部资料结构。

## 文档结构约定

```text
plans/
├── README.md
├── YYYY-MM-DD-feature-name/
│   ├── 00-overview.md
│   ├── 01-phase-name.md
│   └── 09-improvements.md
└── archive/
```

## 每个阶段文档建议包含

1. 目标：本阶段要达成什么。
2. 不变量：哪些行为或接口不能破坏。
3. 实现清单：文件、接口、数据流和边界条件。
4. 验收标准：如何确认完成。
5. 回滚说明：失败时如何恢复。

## 状态标注

| 标注 | 含义 |
|---|---|
| `[done]` | 已完成并验证 |
| `[partial]` | 核心可用但有遗留问题 |
| `[planned]` | 已规划，未执行 |
| `[dropped]` | 已废弃或被替代 |

## 计划列表

| 计划 | 阶段 | 状态 |
|---|---|---|
| [2026-09-10-m4-m5](./2026-09-10-m4-m5/00-overview.md) | 总览 | `[done]` |
| ├ [01-persistence](./2026-09-10-m4-m5/01-persistence.md) | M4 持久化 / 恢复 / 错误态 | `[done]` |
| └ [02-release](./2026-09-10-m4-m5/02-release.md) | M5 打包与开源发布 | `[done]` |
| [2026-09-10-ux-polish](./2026-09-10-ux-polish/00-overview.md) | 总览：不加功能的人性化打磨 | `[partial]` |
| ├ [01-feedback-and-waiting](./2026-09-10-ux-polish/01-feedback-and-waiting.md) | 等待过程与操作反馈 | `[done]` |
| ├ [02-copy-and-errors](./2026-09-10-ux-polish/02-copy-and-errors.md) | 文案、错误信息与空状态 | `[done]` |
| ├ [03-window-and-shell](./2026-09-10-ux-polish/03-window-and-shell.md) | 窗口、键盘与外壳细节 | `[partial]` |
| └ [09-improvements](./2026-09-10-ux-polish/09-improvements.md) | 超出范围的观察记录 | `[planned]` |
| [2026-09-10-shell-and-bundling](./2026-09-10-shell-and-bundling/00-overview.md) | 总览：外壳重构与引擎内嵌 | `[done]` |
| ├ [01-mapping-page](./2026-09-10-shell-and-bundling/01-mapping-page.md) | 可点链接、分区筛选、站点识别 | `[done]` |
| ├ [02-embed-engine](./2026-09-10-shell-and-bundling/02-embed-engine.md) | cloudflared 内嵌进主程序 | `[done]` |
| ├ [03-site-persistence](./2026-09-10-shell-and-bundling/03-site-persistence.md) | 站点信息落盘 + 启动校验 | `[done]` |
| └ [04-labels-and-tags](./2026-09-10-shell-and-bundling/04-labels-and-tags.md) | 端口成为持久单位：备注 + 标签筛选 | `[done]` |
| [2026-09-10-web-console](./2026-09-10-web-console/00-overview.md) | 总览：Web 远程控制台 | `[done]` |
| ├ [01-server](./2026-09-10-web-console/01-server.md) | 内嵌 HTTP 服务与特别端口 | `[done]` |
| ├ [02-security](./2026-09-10-web-console/02-security.md) | token / 会话 / 限速 / 暴露面收敛 | `[done]` |
| ├ [03-web-ui](./2026-09-10-web-console/03-web-ui.md) | Web 端界面与构建产物 | `[done]` |
| └ [04-desktop-tab](./2026-09-10-web-console/04-desktop-tab.md) | 桌面端 Web tab 交互 | `[done]` |
| [2026-12-07-mygo-migration](./2026-12-07-mygo-migration/00-overview.md) | 总览：Tauri 2 → MyGo 1.0.0-beta.2 | `[partial]` 待界面验收 |
| ├ [01-skeleton](./2026-12-07-mygo-migration/01-skeleton.md) | bun、MyGo 骨架与构建流水线 | `[done]` |
| ├ [02-core](./2026-12-07-mygo-migration/02-core.md) | 存储、引擎、Job Object、注册表 | `[done]` |
| ├ [03-web-console](./2026-12-07-mygo-migration/03-web-console.md) | Web 控制台认证、限速与 HTTP 服务 | `[done]` |
| ├ [04-bindings-and-frontend](./2026-12-07-mygo-migration/04-bindings-and-frontend.md) | 绑定层、前端调用层、系统标题栏 | `[done]` |
| └ [05-lifecycle-and-release](./2026-12-07-mygo-migration/05-lifecycle-and-release.md) | 退出清理、单文件打包、删除 Rust、文档同步 | `[partial]` 待界面验收 |
| [2026-12-07-auto-update](./2026-12-07-auto-update/00-overview.md) | 检查更新与自动更新（照搬 vibe-atlas） | `[partial]` 待验收与首次发布 |
| [2026-12-07-custom-domain](./2026-12-07-custom-domain/00-overview.md) | 自有域名绑定（Cloudflare Named Tunnel） | `[partial]` 待真实 Token 验收 |
| [2026-12-12-start-flow-and-tray](./2026-12-12-start-flow-and-tray/00-overview.md) | 同端口重复建立、建立中占位可取消、IPv6 回环探测、托盘与关窗行为 | `[partial]` 待界面验收 |

M1–M3（工程初始化、单条隧道、多隧道并发与计数）在建立本目录前完成，
其稳定事实直接记录于 [docs/architecture/project-structure.md](../docs/architecture/project-structure.md)，无对应计划文档。
