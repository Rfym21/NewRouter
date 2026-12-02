# 上游同步审查记录（2026-12-02）

## 范围与交付方式

- 原同步基准：`a1d1fb0cca76d3a1a7f3a1995d09abd1e9804c73`。
- 本次固定目标：`04dfcbb7128982d78b63a2ecb15f6d20c7305f44`，不包含此后的上游提交。
- 同步开始时的本地 HEAD：`244ecaa147c6bba91d2124cc52de7e68b7fe08ad`（版本 `2.1.11`）。
- 已核对目标包含的 35 个提交、214 个上游净变更路径；以规范化模块路径后的三方合并保留本地差异，并处理模块拆分与文件移动。21 个文本冲突均已解决。
- `UPSTREAM_COMMIT`、README 和依赖许可证清单已同步更新。同步后的补丁版本按要求从 `2.1.11` 升至 `2.1.12`；发布继续沿用现有 `main` 分支的 `VERSION` 触发规则。

## 关键适配与本地保留

| 范围 | 合并与适配 |
| --- | --- |
| PluginKit 拆分 | 新增独立 `pluginkit` 模块；`pkg/jsplugin` 保留注册、路由与宿主配置，使用兼容别名。插件 API 文档移入 `pluginkit`，原文档入口保留跳转。 |
| 请求处理插件 | 保留 `sharedConfigSchema`、共享配置校验及默认值、`ctx.shared`、`ctx.stream`、客户端指纹和 `disclose`。`Client` 同时接受上游客户端名称字符串与本地 `*TransformClient`；两类上下文均有回归测试。 |
| 宿主约束 | PluginKit 不依赖主模块，内存、请求体和流事件限制继续由宿主配置；保留本地 `log-export` 等保留路由，避免插件抢占控制台地址。 |
| 模型广场 | 合入推荐、置顶和用量排序；公共响应仅给出模型顺序，管理预览使用独立接口。过滤私有分组时复制切片，不污染跨用户共享缓存。 |
| 用户定制权限 | 继续按用户 ID 计算可用分组和特殊倍率，包含现有限时倍率解析；新管理接口接入本地 Casbin 权限及面板访问令牌 scope。模型写入权限钩子、超级管理员排序设置限制保留。 |
| 任务插件与计费 | 合入图片参数覆盖、JSON 转 multipart、即时图片响应限制、私有媒体下载和轮询修复；保留原生任务接口、按实际用量结算及本地响应处理。补测 H3-Max 原生 480P、缺省预扣、别名映射和最小时长。 |
| 其他定制 | 未替换本地渠道标签权限、匿名化/去匿名化、扩展计费、异步日志导出与分享、审计日志验证清除及自定义导航。原有 Go 测试函数均保留或移动；提交响应大小测试由上游扩展后的同类测试替代。 |
| 构建发布 | Docker 依赖下载层加入 `pluginkit/go.mod`；本地发布工作流缓存新增模块的校验文件。保留现有发布触发、产物和多架构流程。 |
| 国际化 | 通过项目规定脚本导入 37 个新键的七种语言译文（259 条），随后执行同步；未删除或覆盖原本地译文。较大的 locale 文本差异主要来自同步脚本的键排序。 |

上游的代理规则、`AGENTS.md` / `CLAUDE.md`、多语言 README、开发 Dockerfile、makefile 和通用 CI 未机械覆盖本地项目结构；相关运行时模块、Docker 与发布流程变化已在本地对应文件适配。上游文档规则的更新不作为应用运行代码引入。本地已等价实现的 Claude SSE 换行修复不重复修改；被上游随后撤销的路由开关方案按目标最终状态处理，再合入最终有效的逐渠道路由开关实现。

## 逐提交覆盖

“合入”指目标最终状态已纳入当前源码，不代表创建了同名本地 Git 提交。

| 上游提交 | 内容 | 处理 |
| --- | --- | --- |
| `3a407cc` | 已删除用户的 API Key 返回 401 | 合入 |
| `b2d1218` | moego WebP 并行图片压缩 | 合入，移除 nativewebp 依赖 |
| `329e899` | 图片任务参数覆盖与百炼回归 | 合入 |
| `4407b84` | 100% 进度的未终态任务继续轮询 | 合入 |
| `5cc1592` | 从 JSON 构建纯文本 multipart | 合入 |
| `48f9df9` | 私有渠道任务媒体下载 | 合入 |
| `a85f7e8` | Gemini 4 按模型族前缀匹配思考档位 | 合入 |
| `ac1330c` | Kling 4.0 的 4:3、3:4 比例 | 合入 |
| `8542c9d` | 模型广场私有分组可见性 | 合入并保留用户专属分组及倍率 |
| `185e1e5` | moego alpha.5 与正则库统一 | 合入 |
| `1a395c7` | 易支付 RSA 回调商户 ID 校验 | 合入 |
| `51a1cee` | DeepSeek 支持端点元数据 | 合入 |
| `ede88eb` | 市场插件批量更新 | 合入 |
| `cb074d3` | 价格同步的上游阶梯表达式 | 合入并保留本地表达式有效性校验 |
| `c53dcf3` | Chat 转 Gemini 的缓存用量 | 合入 |
| `6627f0e` | OpenTelemetry trace 1.47.0 | 合入 |
| `def76a6` | 插件响应与 JSON 克隆限制 | 合入 |
| `c27abf3` | 模型广场推荐和用量排序 | 合入并适配本地权限 |
| `81c1fd2` | 打开排序弹窗后再读系统选项 | 合入 |
| `fde819b` | 匿名分组接口跳过用户分组查询 | 合入 |
| `00056f5` | 邮箱精确匹配、存储地址投递、重置令牌原子消费及失败清理 | 合入安全修复与回归测试 |
| `5f8525d` | Claude 思考 Token 转 reasoning Token | 合入 |
| `3333fc6` | Gemini 无用量时按音频长度估算 | 合入 |
| `caa32a3` | Claude SSE data 帧尾换行 | 本地已有等价修复，保留 |
| `0c1be7b` | 独立 PluginKit 模块 | 合入并迁移本地扩展 |
| `5ff8157` | Claude 顶层组合 JSON Schema 展平 | 合入 |
| `dc2750c` | PluginKit 独立构建使用仓库内 RelayKit | 合入本地模块替换 |
| `d6ab606` | MiniMax-H3-Max | 合入并覆盖本地原生接口路径 |
| `bea3616` | OpenAI Responses 转 Anthropic Messages | 合入 |
| `92866e5` | 首版 enabled_by 路由开关 | 被后续提交撤销，无独立净变更 |
| `5456425` | 撤销首版路由开关 | 按撤销后的目标状态处理 |
| `50a9767` | 所有合格分组均无模型时返回 404 | 合入 |
| `d35242c` | Kling 插件 1.2.1 | 合入 |
| `9444644` | 最终版逐渠道提供商路由开关 | 合入后端、前端及测试 |
| `04dfcbb` | 代理规则事实与重复说明整理 | 核对后保留本地代理规则，不覆盖为上游规则 |

## 验证结果

本地验证环境：Linux amd64，Go `1.26.10`，Bun `1.4.3`。项目声明的 Bun 版本仍为 `1.4.4`；本次没有改动工具链版本或锁文件。

| 检查 | 结果 |
| --- | --- |
| 根模块 `go test ./...` | 通过：52 个有测试的包，无失败 |
| `cd pluginkit && go test ./...` | 通过，包含共享配置、客户端指纹、流式上下文与上游字符串客户端上下文 |
| `cd relaykit && go test ./...` | 通过 |
| `cd tokenkit && go test ./...` | 通过 |
| 最终补测 `go test ./plugins` | 通过，覆盖新增 H3-Max 原生路径回归 |
| `cd web && bun install --frozen-lockfile` | 通过，无锁文件变更 |
| `cd web && bun run build:check` | 通过：1,547 个文件、两个项目无类型错误，生产前端构建成功 |
| `cd web && bun run test` | 240 个文件通过、2 个文件失败；2,992 条测试通过、3 条失败，均为下述同步前已有问题 |
| 改动范围 oxlint | 41 个前端文件通过；两个插件文件零错误，保留两处原有 `preserve-caught-error` 警告 |
| 生产后端构建 | `CGO_ENABLED=0`、`GOEXPERIMENT=greenteagc`、moejs `default.pgo`，构建成功 |
| 浏览器冒烟 | 使用隔离 SQLite 后端与真实 Chromium；定价页桌面/390×844 移动布局、模型排序弹窗通过，无页面运行时异常及移动端横向溢出 |
| 完整性 | 无冲突标记、补丁拒绝文件；`git diff --check` 通过；七种语言没有遗漏本次新增键或删除本地键 |

生产后端构建命令（在仓库根目录）：

```sh
CGO_ENABLED=0 GOEXPERIMENT=greenteagc go build -trimpath \
  -pgo="$(go list -m -f '{{.Dir}}' github.com/MoeForge/moejs)/default.pgo" \
  -o /tmp/newrouter-sync/new-router .
```

浏览器数据为新建空实例，检查页面结构、排序设置入口和控件，不代表真实生产模型用量的端到端验收；分组可见性、排序和路由开关行为由后端与前端回归测试覆盖。Kettu 内置浏览器在外部客户端会话中返回 unavailable，故以本地已安装 Chromium 执行并保存截图，没有连接生产数据库。

MySQL / PostgreSQL 条件测试未配置 `TEST_MYSQL_DSN` / `TEST_POSTGRES_DSN`，因此跳过；SQLite 路径已运行。没有执行容器镜像或六平台发布构建，也没有调用真实供应商付费接口。

### 已确认属于同步前的前端失败

以下三条在同步前 HEAD 的独立源码快照中同样失败，本次不修改无关导航/文案测试：

1. `web/src/components/__tests__/command-menu.test.tsx`：`super admins find Request processing right after Plugins`。
2. 同文件：`root search retains admin pages without an explicit permission matrix`。
3. `web/src/features/dashboard/components/overview/__tests__/setup-guide.test.tsx`：`shows usage first and only a header entry when setup is complete`。

前两条断言仍期待 `Plugins`，现有界面为 `Plugin Marketplace`；第三条期待 `Overview`，现有界面为 `Dashboard`。基线复现为 9 条通过、同样 3 条失败。本次同步没有引入新的前端测试失败，但全套前端测试并非全绿。

## 审查入口与本地证据

优先检查 `pkg/jsplugin/aliases.go`、`pkg/jsplugin/host.go`、`pluginkit/meta.go`、`pluginkit/transform.go`、`controller/pricing.go`、`controller/perf_metrics.go`、`router/api-router.go`、`middleware/access_token_routes.go` 和模型广场/渠道/插件市场前端改动。

使用 `git diff --find-renames` 审查已跟踪文件，并同时查看 `git status --short` 中的新文件（尤其整个 `pluginkit/`、新回归测试与新增前端组件）；仅查看默认 `git diff` 会漏掉未跟踪文件。locale 文件建议按 JSON 键值而非行号审查。

本次运行日志保留在本机 `/tmp/newrouter-sync/`，不是版本库交付文件，也不保证跨机器或重启保留：

- `root-tests-final.log`、`pluginkit-test-verified.log`、`relaykit-tests.log`、`tokenkit-tests.log`、`plugins-final-review.log`。
- `web-build.log`、`web-tests.log`、`baseline-web-tests.log`、`frontend-lint.log`、`plugin-lint.log`、`backend-build.log`。
- `browser-smoke.log`、`pricing-desktop.png`、`pricing-mobile.png`、`model-square-order.png`。
