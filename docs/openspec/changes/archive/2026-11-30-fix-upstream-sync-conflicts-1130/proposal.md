# 修复 Sync Upstream 合并冲突（issue #25）

## 问题描述

`.github/workflows/sync-upstream.yml` 每日把上游 `QuantumNous/new-api` 的 `main` 三方合并进本 fork（`thntime/new-api`）的 `main`。本次调度 run [46222870808](https://github.com/thntime/new-api/actions/runs/46222870808)（2026-11-29T04:00:51Z 更新）在合并步骤失败并创建 issue #25，失败类型为 `conflict`，vet 日志为空（尚未进入 vet）。

当前基线：

- 本地 `HEAD` = `3c73c019f`（`main`），`upstream/main` = `04dfcbb71`，merge-base = `8542c9d6`
- 本地领先 357、落后 26 个提交
- issue 列出的冲突文件共 14 个：
  - 修改/删除（本地已删除、上游修改）：`.agents/skills/i18n-translate/SKILL.md`、`.agents/skills/shadcn-ui/SKILL.md`、`.agents/skills/vercel-react-best-practices/SKILL.md`、`CLAUDE.md`
  - 内容冲突：`common/endpoint_type.go`、`service/channel_select.go`、`web/src/features/system-settings/__tests__/pricing-sync.test.tsx`、`web/src/i18n/locales/{en,fr,ja,ru,vi,zh-TW,zh}.json`
- 只读执行 `git merge-tree --write-tree --name-only main upstream/main` 得到的冲突清单与 issue 完全一致。

## 根因

1. `common/endpoint_type.go`：本地新增 CommandCode / Cline / CodeBuddy 渠道端点，上游新增 DeepSeek 端点，两侧都插入同一个 switch 分支。
2. `service/channel_select.go`：本地新增 fallback 渠道池、descent 锚点与 `CacheGetRandomSatisfiedChannelWithPriority`；上游重构同一函数（错误传播、提前返回、`IsModelConfiguredForGroups` 的 404/503 区分），改动区域重叠。
3. `pricing-sync.test.tsx`：本地新增时间条件表达式与 legacy 价格转换测试；上游按新的阶梯表达式展示改写同一测试文件。
4. 7 个 locale JSON：两侧都在相同键锚点插入新键，并存在共有键取值差异。
5. 4 个修改/删除文件：本地在 `cdc8d1104` 有意删除这些上游 agent skill 与 `CLAUDE.md`，上游后续又修改了它们。

## 修复目标

1. 在本地 `main` 完成 `upstream/main` 三方合并，14 个冲突文件全部按两侧语义融合，不使用 `-X ours` 或整侧覆盖；4 个修改/删除文件保持本地删除。
2. `service/channel_select.go`：保留本地 fallback / descent / priority 逻辑，同时吸收上游的错误传播与 404/503 语义。
3. locale：7 个语言取两侧键集并集，共有键取值采用上游译文；`bun run i18n:sync` 幂等，报告 7 个语言 `missingCount=0`、`extrasCount=0`。
4. 验证：根模块、`relaykit`、`tokenkit`、`pluginkit` 的 `GOWORK=off go vet ./...` 退出码均为 0；`web` 类型检查通过；受影响的 `pricing-sync` 测试通过。
5. 回填 rerere 种子并折入合并提交；推送 `origin/main`，关闭 issue #25（归档阶段交付）。

## 范围外

- 不修改 `sync-upstream.yml` 流程本身。
- 不实现上游新功能之外的本地改造，不调整 fallback / descent、插件路由或价格同步的设计。
- 不处理与本次合并无关的工作区改动（`AGENTS.md` 未提交 1 行、`.gitignore`、`.comet/config.yaml`）。

## Capabilities

本次仅解决合并冲突并恢复既有同步流程，不新增或改变 spec 级行为，因此不创建 delta spec。
