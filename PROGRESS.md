# 交付记录

- 渠道自动禁用连续失败窗口：功能提交 `e89c529b7`；按渠道/Key 在进程内存统计滑动窗口，默认 10 分钟、1 次（1 即旧的立即禁用）。
- CI 修复：`c6cf599d3` 补分组筛选测试的 `/api/option/` mock；完整前端 287 files / 3308 tests 通过。
- Release 修复：`7ad9408dd` 将 macOS 构建固定到 `macos-15` 并移除无效的 `update_release_body`。
- 最新 main 与 `origin/main`：`7ad9408dd`；CI `50770981461`、Release `50770981356`、Build Docker Image `50770981396` 均 success。
- 最新发布：`v1.0.0-rc.53-202612211733`，含 Linux amd64/arm64、macOS、Windows 安装包及三平台校验文件。
- 2026-12-22 10:00 核对：生产 `/api/status` 返回该版本；DB `AutomaticDisableFailureCount=3`，窗口未设置按默认 10 分钟。

## UpdateChannel 应用服务抽取
- 目标：把渠道更新写流程移出 Gin handler，HTTP 契约改用独立 DTO，行为与凭据安全不变。
- 顺序：先补回归测试锁住响应和保留语义，再抽 DTO 与应用入口，最后做正反向验证。
- 最大风险：写流程依赖 Gin 上下文与 controller helper；锁内写入、权限判断和副作用顺序不能漂移。
- 任务 0：HEAD `7ad9408dd`；原工作区只有用户改动的 `PROGRESS.md`；Go 1.26.12 下 22 个顶层测试 PASS、0 FAIL。
- 任务 1：新增 `TestUpdateChannelContractAndStoredValues`，锁住 33 个响应字段、空 key、缺省值保留及敏感配置保留；定向基线 23 PASS、0 FAIL。
- 任务 2：UpdateChannel handler 只解码 DTO、调用 `service.UpdateChannel`、映射错误/响应与记审计；写事务、校验、权限、锁、缓存与脱敏下沉到 `service/channel_update*.go`。
- 任务 3：定向 23 PASS / 0 FAIL / 0 SKIP；服务入口 1 项、service 全包与 dto 全包通过；`go vet` 通过；`gofmt -l` 无输出；`git diff --check` 成功。
- 反向验证：临时移除响应前的 key 清空，契约测试按预期失败并暴露 `sk-secret-value`；还原后定向测试与检查恢复全绿。
- 范围：只改白名单文件，原有测试零改动；未 commit、未 push、未打 tag、未部署；无受阻项。
