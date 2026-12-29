# New Router

https://github.com/Rfym21/WorkSpace/tree/main/Projects/NewRouter (Current)

https://github.com/QuantumNous/new-api (Upstream)

当前同步基准为官方 `main` 的 `06d1b71dee9c73b632ad6082d982b5d2cea1b4ab`，同步日期 2026-12-29，New Router 版本 `2.1.19`。

最初基于 Commit(`4e570389dd433a717373ce9c9b822b59f5ed3d5d`) 二次开发。

**脱敏升级提示**　旧版自研 Go 脱敏引擎已移除，原有开关和规则不会自动迁移。请在「请求处理」(`/request-processing`) 中按需添加实例，避免在同一范围重复启用。官方「请求脱敏」`request-redact` 使用固定文本替换。[Magpie 双向可逆脱敏](docs/newrouter-redact.md) `newrouter-redact` 默认使用本地 AstrLink Guard 和规则，支持回复与工具参数还原。跨轮记忆、保持密钥格式和 PP-OCRv6 图片脱敏需单独开启，图片可选绘制标记供文字回复还原，原始像素无法恢复。超级管理员可在同一页面查看「脱敏统计」。

本次同步覆盖 `712452f` 到 `06d1b71` 的 84 个官方提交。[官方差异](https://github.com/QuantumNous/new-api/compare/712452ffe007248016bf678228210b73af3f1204...06d1b71dee9c73b632ad6082d982b5d2cea1b4ab)

**Compose 升级提示**　已有部署请在应用服务下添加 `stop_grace_period: 3m`，与 `restart` 同级。拉取镜像不会自动更新 Compose 文件。首次重建时使用 `docker compose up -d --timeout 180 new-router`，将 `new-router` 换成实际服务名，给旧容器留出完成请求和保存待结算数据的时间。

- 钱包、订阅和令牌结算使用事务，避免重复退款及余额与令牌不同步。充值报价、支付和人工补单统一计算到账额度，Stripe 支持失败回调重试。
- 图片按实际交付数量结算，修正音频按次价格、Responses 搜索用量及失败请求的用量计费。DeepSeek 低峰定价支持中国法定节假日。
- 新增 OpenCode 渠道、Claude Opus / Sonnet 5.6 思考配置、阿里语音转写和豆包 Seedance 新模型。改进 Chat、Messages 和 Responses 之间的工具调用、流式事件和提示缓存转换。
- 请求插件支持用 `re:` 匹配模型。读取内联媒体的权限按实例和插件源码授予，源码变化后需重新确认。保留本地渠道作用域、共享配置和双向脱敏。
- 渠道列表按标签分页，按权限显示配置。模型列表区分默认定价和服务方独立定价，模型广场按渠道绑定筛选服务方。控制台为受 CDN 限制的写操作提供 POST 接口。

2026-12-22 同步覆盖 `65e80c7` 到 `712452f` 的 6 个官方提交。[官方差异](https://github.com/QuantumNous/new-api/compare/65e80c796ab47c42e0e37a27fddf6bf21c6f6b11...712452ffe007248016bf678228210b73af3f1204)

- Relay 媒体输入接受 RFC 4648 的标准、URL 安全和无填充 Base64 变体，无法解码的媒体输入统一返回 400。
- Gemini Helium 支持思考级别配置。
- 插件 JavaScript 钩子并发数、挂起请求上限和空闲 VM 池容量支持环境变量配置。
- Chat-to-Responses 转换支持扁平自定义工具和 `tool_choice`。
- 任务插件路由支持收集未命中的请求并传递错误信息。
- 修复豆包视频单张参考图丢失和百炼图片模型映射失败。

2026-12-13 同步覆盖 `04dfcbb` 到 `eb34206` 的 32 个官方提交。[官方差异](https://github.com/QuantumNous/new-api/compare/04dfcbb7128982d78b63a2ecb15f6d20c7305f44...eb34206a16231ab7ba2ad86c1f9390fd446b0ead)

- Stripe 充值和订阅按服务端创建的 Checkout Session 匹配订单。升级前请核对待付款和延迟到账订单。旧版只保存 `ref_` 或 `sub_ref_` 订单号，跨版本到账须在 Stripe 按事件 ID 核对用户、金额和支付状态后人工处理，避免重复入账。
- 订阅最终补扣以套餐剩余额度为上限，超出部分记入日志。失败任务只退预扣，低余额提醒按结算后余额去重。轮询未完成任务使用状态索引。
- Claude 流已发送事件后遇错时在原流结束，按已送达的输出结算。OpenAI 首响按首个非空输出统计，支持自定义工具和 `gpt-6.3-astra`。修复 Gemini 流式结束标记和高级自定义渠道转发。
- 插件支持只读 GET 路由，可查询可见模型和上游资源。新增 HappyWan，Vidu 优先返回带水印视频。火山引擎渠道支持拉取模型。
- 网络和数据库错误在响应、任务及日志导出中脱敏。自定义页脚使用 HTML 过滤，价格同步保留分页，分组名按原文显示和搜索。

2026-12-02 同步覆盖 `a1d1fb0` 到 `04dfcbb` 的 35 个官方提交，继续保留 New Router 的渠道标签权限、计费扩展、响应模型名改写、日志异步导出和分享、审计日志二次验证清除，以及自定义前端。提交覆盖、冲突适配与验证结果见 [同步审查记录](docs/upstream-sync-2026-12-02.md)。

- 插件 API v1 拆为可独立测试的 `pluginkit` 模块；原 `pkg/jsplugin` 保留宿主接入和兼容别名，继续支持本地共享配置、流式上下文、客户端指纹及拒绝消息披露策略。
- 插件市场支持批量更新，提供商插件路由可逐渠道开关；放宽即时图片响应与 JSON 克隆限制，修复图片参数覆盖、JSON 转 multipart 和私有渠道任务媒体下载。
- 模型广场支持推荐顺序、置顶与用量排序，修复私有分组泄露；保留用户专属分组、特殊倍率和本地权限校验。价格同步按阶梯展示上游表达式。
- 支持 MiniMax-H3-Max、Kling 4.0 的 4:3 / 3:4 比例，以及 Responses 转 Anthropic Messages；修复多协议缓存、思考 Token 和 Gemini 音频用量处理，图片压缩改用 moego WebP 并行处理。
- 修复已删除用户的 API Key 鉴权、邮箱精确匹配与密码重置令牌重放问题，并校验易支付 RSA 回调的商户 ID。

上一轮同步包含 `b388140acfd80369ec6243b16869daff1b4051f4` 到 `a1d1fb0` 的 13 个官方提交：

- Claude Code 与 Codex 客户端模拟改为内置请求处理插件：可按渠道绑定实例，自定义 headers/metadata/system/tools 放在插件级共享配置中统一管理；旧渠道级模拟设置启动时自动迁移，真实客户端请求保留自身指纹。
- 请求处理插件新增声明作用域：插件 meta 可声明模型与渠道类型，管理员确认一次后自动覆盖新请求；本地渠道级作用域（`channels` / `exclude_channels`）继续保留，两者各自独立匹配。
- GPT-6 聊天参数规则应用到 `gpt-6.2-astra` / `gpt-6.2-sol`；Gemini 4 按模型映射思考档位，文本分段按原样拼接。
- 请求触发的错误不再自动禁用渠道；渠道批量标签变更改为在事务内读取。
- 前端统一缓存计费分类与时长标签，特殊分组倍率规则默认折叠。
- 请求检查分组已并入 `/request-processing`，System Settings 下的旧「Request checks」入口移除。

上游的敏感词迁移（`MigrateSensitiveWords`）仍暂不执行，旧选项与本地渠道级策略继续生效，待迁移到请求插件后再切换。

- 修复用户与令牌 Redis 缓存跨槽错误，并为鉴权缓存加入完整性校验；双因素认证锁定过期后重新开始失败计数。
- 模型价格保存前先审阅变更，并对缺失或失效的插件价格给出处理引导。
- Gemini Embeddings 改按上游 `usageMetadata` 计费，Gemini 补 Argon 字段与 reasoning 映射；Vertex 服务账号访问令牌按过期时间缓存，并支持渠道级 `v1beta1` 端点切换。
- AWS 移除未用的 API Key HTTP 请求路径；`gpt-image-2.6` 转发 `complexity`、`markup` 等字段；上传插件在顶层 `/v1` 路径服务；渠道创建返回 ID 与输入映射。

- 修复 Grok 流式响应丢失缓存和输出 Token 明细的问题，缓存命中可按配置的缓存价格计费。
- Gemini Omni 按输入、文本输出（含思考）、视频（含音频）Token 计费：提交时估算视频 Token，完成后按 Vertex AI 返回的实际用量结算。新的 Token 计费配置需要兼容的表达式，旧按次价格、倍率价格或依赖 `u("seconds")`、`u("resolution")` 等旧字段的表达式需要在模型价格设置中重新配置；不兼容请求会在估价、预扣和提交前拒绝，已提交任务继续按冻结的价格及用量快照结算。
- HTTP/2 上游连接支持可选 PING 健康检查，默认关闭；通过 `RELAY_HTTP2_PING_IDLE_TIMEOUT` 和 `RELAY_HTTP2_PING_TIMEOUT` 配置，检测失联连接而不影响正常应答的慢请求。
- 日志最长查询范围与最大导出跨度合并为一个设置，普通用户的日志查询、仪表盘和所有日志导出共用该限制。新安装默认 30 天，升级时按原有两个设置的较严格值归并，旧导出配置键继续作为兼容别名。
- 上游价格同步增加价格状态筛选，可查看全部模型、仅未设置价格模型或仅价格不一致模型；后两种筛选以本站渠道和精确模型记录中的已有模型为范围，支持精确匹配及模糊匹配上游模型名，多个模糊候选需分别选择，价格保存到本站模型。零价视为已设置，界面显示被筛选隐藏的已选模型数量。
- 日志列设置支持独立遮蔽每列内容并保留表头，偏好按账号和视图保存，桌面、移动端与审计视图共用该行为。

此前同步的功能继续保留：

- 原生插件路由已向客户端转发流式事件后，补扣额度或写入任务失败时不再全额退款，改为按实际额度结算并记录消费日志；Kling 4.0 现金扣费按返回的 `list_price` 计费。
- Vertex AI 渠道支持 Gemini Omni Flash 视频生成，Veo 继续使用 New Router 的时长读取和 4K 预扣倍率。
- 请求 JSON 的读取和改写改用 moego，base64 处理同步替换；参数覆盖、禁用字段过滤、Responses WebSocket、AWS Mantle 与透传请求只改动目标字段，其余字段保留客户端原有顺序和写法，重复出现的键会全部移除或改写。禁用字段过滤继续遵循渠道请求体字段规则。

- 任务插件支持供应商原生路径、原生响应和流式接口，补充 multipart 请求及客户端请求头传递；共享插件接口可参与普通渠道选择，保留按插件前缀访问的方式。
- 修复 Claude 缓存写入计费，支持 OpenAI 12 小时缓存写入及 `cc12h` 表达式；任务每次重试重新预扣，价格同步可按本站汇率乘除调整。
- 改善 Claude、Gemini、OpenAI Responses 的工具调用和 JSON Schema 转换，修复已完成流误判断开、大事件向慢客户端传输时截断，以及非流式请求取消后的计费。
- 支持阿里多模态 embedding，修复 Kling 单 API Key 和视频时长、尺寸处理，默认任务超时调整为 72 小时。
- 仪表盘加入缓存读写用量，插件界面提示缺少计费价格的模型；修复编辑抽屉残留字段、退出后重复请求、侧边栏可见性及 Turnstile 设置保存。
- 加入请求解压内存限制、访问日志凭据脱敏和任务查询跳转凭据保护，修复日志轮转写入；升级 Go、Bun、DOMPurify、图表库及其他依赖。
- 支持 DeepSeek V4.1 Flash、Search / Fetch 接口及推理参数，加入对应搜索、抓取和时段计费。
- AWS 渠道增加 Mantle Messages API；Vertex API Key 模式支持 Project ID，并修复 `us` / `eu` 多区域地址。
- Hailuo、Vidu、Veo 视频插件支持 New API 渠道；修复 Vidu 参数覆盖导致的计费不一致，并升级 moejs 到 alpha.7。
- 渠道列表支持拖拽调整优先级，预览、移动和撤销均遵循管理员渠道标签权限。
- 邮件支持 Resend；各类通知可独立开关，修复通知限流窗口和低余额提醒重复发送。
- 修复 Claude 缓存计费、分组限流、容器过载判断及流式请求准备和重试期间的保活，并保留自定义计费设置。
- 日志维护与导出设置整合到 `/system-settings/operations/logs`，旧导出设置地址自动跳转。审计日志总开关 `AuditLogEnabled` 默认开启，关闭后停止新增审计记录，已有记录与用量日志不受影响。超级管理员可按时间清除审计记录，操作需要绑定该时间的单次身份验证，审计开启时保留清除事件。
- 更新检测与发布说明链接使用 `Rfym21/NewRouter` 的 GitHub Releases，并隔离旧上游版本缓存。

日志导出统一使用 New Router 的选列弹窗，提供后台压缩 CSV 任务和直接下载 CSV。后台任务保留导出记录、过期清理、分享及管理功能，复用官方逐行读取与日志列表筛选逻辑，避免按 ID 分页在 ClickHouse 下遗漏记录；两种导出均跟随当前视图范围和上游请求 ID 筛选，并补充缓存读写、流式和请求 ID 列及 CSV 公式转义。

- 面板访问令牌支持独立名称、有效期和权限范围；管理员敏感操作加入二次验证，并与现有 Casbin 权限保持一致。
- 任务插件迁移到 moejs，支持 `utils.fetch`、JSON 字段顺序和自动视频时长；更新 Seedream，并加入 xAI 视频插件。
- 加入 TokenKit，修复 Responses、Chat、Claude、Gemini 协议转换和联网搜索计费。
- 日志支持直接 CSV 下载、查询时间范围设置和消息国际化；原有异步压缩导出、分享及管理员管理继续保留。
- 更新日期时间选择、字体、图标、渠道刷新、用户分组筛选、账号独立 Playground 数据及相关依赖。

构建需要 Go 1.26.12 或更高版本，前端使用 Bun 1.4.4。旧面板访问令牌在新版首次启动后有 30 天迁移期；可在安全设置中创建新的权限令牌。默认消息和服务端日志语言可通过 `DEFAULT_LANGUAGE` 设置。

GitHub Actions 支持手动运行，或在 `main` 分支的 `VERSION` 文件变化时，编译六个平台的可执行文件、发布 GitHub Releases，并推送 Linux 双架构镜像到 GHCR。触发方式、版本格式和镜像使用方法见 [编译与发布说明](.github/README.md)。
