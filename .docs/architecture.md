# 架构与数据

> 只记录实现层面的稳定事实。产品是什么见 [prd/01-product.md](prd/01-product.md)，为什么这样选见 [prd/02-decisions.md](prd/02-decisions.md)，接口见 [api.md](api.md)。

## 一、系统形态

- 后端：Go 1.27，按领域拆分为 `cmd/server` 入口 + `internal/` 下的多个领域包，`net/http` 标准库路由，`database/sql` + 手写 SQL；不引入 ORM、repository/service 分层与 interface（D-28）。
- 前端：Vue 3 + TypeScript + Vite，无路由库与状态库，标签页条件渲染；开发时 `/api` 代理到 8080。
- 实时推送：私聊新消息与撤回走 SSE（`GET /api/events`），单实例进程内 hub；系统通知仍非实时推送（D-50）。
- 账单：微信 xlsx 在前端用 SheetJS 解析，只把每日总额发给后端；交易明细不离开浏览器（D-10 / D-29）。
- 部署形态：Go 单二进制 + MySQL；前端产物尚未 embed，见 [ops.md](ops.md)。

## 二、数据表

| 域 | 表 | 说明 |
| --- | --- | --- |
| 身份 | `users` | 账号、密码哈希、显示名、月预算；`owner_key` 是游客 cookie 身份 |
| | `sessions` | 会话 token 的 SHA-256，过期时间按 UTC 存取 |
| 社交 | `friend_requests` | pending / accepted / declined |
| | `friendships` | 好友关系，双向各存一行 |
| | `friend_invites` | 一次性邀请链接，7 天有效 |
| | `friend_remarks` | 单向好友备注，主键 `(owner_id, target_id)`；仅设置者可见，不随解除好友删除 |
| 合约 | `contracts` | 合约名、周期、起始日、初始额度、状态、严格模式、延期截止日、提前结束日 `abandoned_on`（和平退出或认输后提前退出）、认输快照 `failed_*` |
| | `contract_goals` | 目标版本表，同一 `goal_key` 的多行是历史版本，生效区间不重叠 |
| | `contract_events` | 里程碑去重 + 规则变更记录 |
| | `contract_shares` | 分享给好友的只读监督关系 |
| | `supervisors` | 免登录监督链接 token |
| | `mutual_supervisions` | 一对一互相监督关系：双方合约/用户、`status`、`invited_by`、`effective_from/to`、结束信息 |
| 打卡与结算 | `checkins` | 唯一键 `(contract_id, goal_key, checkin_date)`；`quota` 是打卡当时的额度快照；`status`（`approved/pending/rejected/expired`）、`approver_id`、`submitted_at/decided_at`（UTC）、`decided_by`、`resubmit_count`、`reminder_sent_at` |
| | `settlements` | 每个合约一条，记录总支出、已解锁、完成率、判定 |
| 手记 | `contract_ledger` | 每个合约每天一条手记总额，唯一键 `(contract_id, entry_date)`；仅所有者可见 |
| 消息 | `notifications` | 系统通知：一条事件一行；`actor_id` 决定它落在哪个通知会话（0 为系统通知），`day` 用于会话内按天分组，`rule_kind` 用于当天的改动汇总，`pledge_version` 用于附带承诺图片 |
| 私聊 | `chat_conversations` | 两人一条会话，`(user_low_id, user_high_id)` 唯一且 `low < high`；记录 `last_message_id`；永不删除 |
| | `chat_members` | 每会话两行；`last_read_message_id` / `last_read_at` 记录各自已读位置 |
| | `chat_messages` | 纯文本消息；`quote_message_id`、`recalled_at`（撤回后 `content` 为空串）、`client_msg_id` 幂等、UTC 时间；按 `id` 游标分页 |
| 承诺资料 | `contract_pledges` | 每次修改追加一版，旧版本不删除；`image` 是本地文件名，文件在 `UPLOAD_DIR` 下 |

建表与迁移在 `server/internal/platform/schema.sql` 与 `server/internal/platform/db.go`；启动时自动迁移的行为见 [ops.md](ops.md)。

## 三、额度模型

| 量 | 公式 / 定义 |
| --- | --- |
| 每日解锁 `U_d` | 当天生效的所有目标 `daily_quota` 之和 |
| 合约总额度 `B` | 初始额度 `I` + 周期内每日解锁之和；由数据导出，不单独存储 |
| 最终可解锁上限 `C` | `B − L`；`L` 是已断签损失，只算已过完整的天。中途 `已花 > C` 表示之后全勤也追不回；期末 `C = 已解锁` |
| 已解锁 | 初始额度 + 所有打卡记录 `quota` 快照之和；撤销打卡则相应减少 |
| 应解锁（某天） | 当天生效目标额度之和；按目标版本重建，不受后续修改影响 |
| 断签损失 | 已过完整天数里 `max(应解锁 − 实际解锁, 0)` 的累计 |
| 完成率 | 已赚到 ÷ 应赚到，只统计已过完整天数；还没有完整日时按 100 |
| 月度占用 | 初始额度只计入起始日所在月，其余按当月每日额度之和累计 |
| 有效周期 | 正常合约到周期结束日；已和平退出的合约截到 `abandoned_on`；已认输并提前退出的合约仅重叠校验按 `abandoned_on` 释放，日历与财务快照保持原口径 |

和平退出后，日历、总额度、完成率、重叠校验与月度占用都按有效周期计算；未来天数不再计入，历史天数不追溯。
认输后提前退出只释放周期重叠并停止后续打卡；认输快照、日历与月度占用（截到 `failed_on`）不变。

手记的硬线就是 `C`：周期内（含结束日当天）提前提交账单只做预对账，不写判定；结束日次日正式对账，才可能判违约。

纯函数在 `server/internal/quota/quota.go`：`ComputeStats` 把周期按天展开，所有数字都可随时重算。

## 四、目标版本化

- 一个目标 = 同一个 `goal_key` 的一条或多条版本；`effective_from` / `effective_to` 互不重叠，`effective_to IS NULL` 表示仍然有效。
- 新增：`effective_from = 明天`。
- 改额度：当前版本 `effective_to = 今天`，新版本从明天开始。
- 删目标：删除 `effective_from > 今天` 的版本，其余版本 `effective_to = 今天`。
- 改名：直接更新该 key 所有行的 `name`，即时生效。
- 同一天连续改两次额度会落在同一条「明天生效」的版本上，不产生重叠版本。

合约视图同时给出两个时点：

| 字段 | 含义 |
| --- | --- |
| `activeToday` | 今天是否要求完成；新增但明天生效的目标为 `false` |
| `dailyQuota` | 今天生效的额度；今天未生效时为 0 |
| `pendingFrom` / `pendingQuota` | 明天起生效的日期与额度，用于展示和编辑 |
| `endsToday` | 今天仍需完成，明天起不再要求（删除中的目标） |

编辑弹窗用 `pendingQuota` 作为初始值，连续改两次看到的是上一次的结果。

## 五、提交状态机

由合约状态、周期结束日与提交截止日推导（`submissionState`）：

| 状态 | 条件 |
| --- | --- |
| `settled` / `abandoned` / `failed` | 合约已是该状态，直接返回 |
| `active` | 今天早于周期结束日 |
| `due` | 截止日起 0–2 天 |
| `overdue` | 截止日起 3–6 天 |
| `missing` | 截止日起 7–13 天 |
| `defaulted` | 截止日起 14 天及以上 |

- 延期权只有一次，`extended_due_date = 当天 + 7`，只改变提交截止日，不改周期结束日。
- 进行中（含结束日当天）提交账单是预对账：返回 `provisional`，只统计到今天，不写 `settlements`、不改状态、不推送；结束日次日才是正式对账。
- 已结算 / 已认输拒绝再次对账；已认输不再需要最终对账。
- 和平退出的合约状态保持 `abandoned`；最终对账从退出次日开放，只统计起始日至退出日，结果写入 `settlements`，状态不会改成 `settled`。
- 里程碑由 `contract.StartMilestoneLoop` 定时扫描（默认 5 分钟，启动先扫一次），按 `contract_events` 的 `dedupe_key` 去重。
- `missing` 不等于违约；只有提交账单后才会产生超支 / 完成率判定。

## 六、金额约定

全链路整数「分」：

| 位置 | 约定 |
| --- | --- |
| MySQL | `BIGINT` |
| Go | `int64` |
| JSON | 整数分，例如 `unlocked: 77667` 表示 776.67 元 |
| 前端 | 请求时 `元 × 100`，展示用 `web/src/lib/money.ts` 的 `yuan()` |

## 七、手记与认输

- 手记只记每日总额，存在 `contract_ledger`；只允许所有者读写，监督者视图不返回。
- 写入只允许 `active` 且日期在 `[start, min(today, end)]`；判负 / 结算 / 和平退出后只读。
- 认输只允许 `active`、周期内、手记合计 > `C`；成功后 `status='failed'`，写入 `failed_on/failed_spent/failed_unlocked/failed_total_quota/failed_ceiling`。
- 认输后财务口径冻结：视图返回 `unlocked=快照`、`lost=totalQuota−failedCeiling`、`finalCeiling=failedCeiling`；打卡继续只更新日历与目标完成数。
- 认输后规则冻结（`loadEditableContract` 只认 `active`），对账拒绝；免登录监督链接也只能在 `active` 时新建，已有 token 继续有效；月度预算占用截到 `failed_on`。
- 认输后仍可和平退出：`failed` 且 `abandoned_on IS NULL` 时调用 `/abandon` 只写 `abandoned_on = 今天`，状态保持 `failed`，记录 `exited` 事件；不通知监督者、不收回承诺资料、不恢复对账。退出当天仍可打卡，次日起停止打卡；周期重叠按 `abandoned_on` 释放，次日可开新合约；日历与认输快照仍按原口径展示。
- 通知类型 `contract_failed`（critical），附最新版承诺图片；监督者视图带快照字段，不带手记。
- 所有者合约视图返回 `supervisors`（来自 `contract_shares JOIN users`，不依赖当前好友关系是否仍存在）；`active` 时通过 `/shares` 管理好友分享，其余状态在详情页只读展示。

## 八、好友与私聊

- 展示名：从当前查看者视角按 `备注 > 当前全局昵称 > 账号` 动态解析，SQL 为 `COALESCE(NULLIF(fr.remark,''), NULLIF(u.name,''), COALESCE(u.account,''), '')` 并绑定 `fr.owner_id = 查看者`；不在消息里存名字快照。匿名页面回退昵称 / 账号；历史通知正文是快照，不改写。
- 昵称与备注：trim 后 1–24 个字符（按 Unicode 码点），禁止控制字符；全局昵称不要求唯一；备注仅好友可设置，清除不要求仍是好友。
- 会话：`(user_low_id, user_high_id)` 规范化唯一；加好友不建空会话，首次发送消息时在同一事务内创建会话与双方成员行；会话永不删除，解除好友后历史保留，重新加好友恢复原会话。
- 消息：本期仅纯文本，trim 后非空且 ≤2000 字符；按 `id` 排序与游标分页（默认 30，最大 100）；发送限流 60 条 / 5 分钟 / 用户；`(conversation_id, sender_id, client_msg_id)` 唯一支持幂等重放。
- 未读：`id > last_read_message_id`、`sender_id <> 自己`、`recalled_at IS NULL` 的消息数；自己发与已撤回不计；页面可见时打开会话或收到当前会话新消息才自动标已读；无对方已读回执。
- 撤回与引用：仅发送者、服务端时间 2 分钟内（按秒级精度）；软撤回写 `recalled_at` 并清空 `content`；重复撤回幂等；引用只能指向同会话未撤回消息，不存原文快照，被引用消息撤回后引用处显示「原消息已撤回」；系统通知不参与。
- 时间：`chat_*` 时间列存 UTC，Go 显式写入 UTC 字符串，读取用 `DATE_FORMAT` 后按 UTC 解析转 Unix 秒；不要直接扫进 `time.Time`（D-51）。
- 实时：`GET /api/events` 推送 `message.created`（`conversationId`, `peer`, `message`）与 `message.recalled`（`conversationId`, `peerId`, `messageId`, `recalledAt`）；`peer` / `peerId` 均按接收者视角计算。单实例进程内 hub，20 秒心跳并重新校验登录态；慢连接缓冲满即关闭；只在事务提交后发布。
- 前端：事件到达时当前会话按消息 ID 去重追加并（页面可见时）标已读，同时刷新会话列表与徽标；EventSource 永久关闭时按退避重建；重连成功或页面重新可见时补拉会话、当前会话与通知列表；刷新以最新一页为基准合并，保留本地撤回态与请求期间新增消息。

## 九、互相监督

完整产品与状态机说明见 [mutual-supervision.md](mutual-supervision.md)。

- 关系表 `mutual_supervisions` 保存双方合约/用户、`status`（`pending/active/ended/declined/cancelled`）、`invited_by`、`effective_from`（接受次日）、`effective_to`（解除/结束当天）与结束信息；每合约同一时间最多一个 `pending/active` 关系，邀请/接受在事务内按「合约 → 好友关系 → 互监关系」顺序加锁并锁定重读校验。
- 审批日期口径：打卡日 D 落在 `[effective_from, effective_to]` 内才需要审批；区间外自打卡直接 `approved`。解除当天仍覆盖，次日恢复自我报告；解除不会把 `rejected` 改为 `approved`。
- 审批状态机：`approved / pending / rejected / expired`；D、D+1、D+2 可确认，D+3 零点未处理自动 `expired`；确认后追溯计入 D；被拒目标仅 D 当天可重交且不重置窗口；已确认（`approver_id` 非空）不可撤回；待确认当天本人可取消。
- 额度统计：`quota.LoadCheckins` 只读取 `approved` 供 `quota.ComputeStats` 使用；`pending` 在合约包的 `loadContractView` 中单独汇总（`todayPending`、`pendingCount`、日历 `pending`、目标 `todayStatus`）。D 过后未确认按未确认暂计损失，窗口内确认后追溯恢复。
- 对账/认输：正式对账与认输不阻塞，按当前已确认计算；进入 `settled` / `failed` 或和平退出最终对账时，`mutual.ExpirePendingCheckinsForContract` 把剩余 `pending` 置为 `expired`。认输后本人打卡直接 `approved`。
- 关系结束：单方解除次日生效；解除好友自动解除并通知；合约退出/认输/结算/到期由处理器与后台扫描结束关系；结束当天仍按审批口径，次日对方恢复自我报告。
- 访问与通知：有效互监伙伴（`effective_from <= 今天`）拥有合约只读访问；严格模式监督通知收件人为 `contract_shares` 与有效互监伙伴的并集（去重）。承诺资料只在通知快照中展示。
- 后台扫描 `mutual.StartMutualLoop`（`MUTUAL_INTERVAL`，默认 5 分钟）：超时失效、D+2 提醒、关系与失效邀请自动结束；更新均带状态条件，只对实际变更发通知。

## 十、代码组织

### 后端包结构

后端为 Go 单模块 `checkin`，入口在 `server/cmd/server`，业务按领域拆在 `server/internal/`。依赖单向且无环：`platform` 不依赖任何业务包，`cmd/server` 只负责装配与路由。构建与运行见 [ops.md](ops.md)。

| 包 | 依赖 | 职责与文件 |
| --- | --- | --- |
| `server/cmd/server` | 全部业务包 | `main.go`：初始化数据库、回填预算、启动后台扫描、监听端口；`routes.go`：路由注册表 |
| `server/internal/platform` | 无业务依赖 | `db.go` / `schema.sql`：连接、建表、启动时迁移；`http.go`：`WriteJSON` / `WriteError` / `TodayDate` / `EnvOr`；`common.go`：`RowScanner` / `RowQuerier`、UTC 时间工具、`AttemptLimiter`、`NewUUID` |
| `server/internal/auth` | platform | `auth.go`：账号、会话、游客身份、登录态中间件（`WithUser` / `RequireUser`） |
| `server/internal/profile` | auth、platform | `profile.go`：全局昵称修改、昵称 / 备注校验、展示名 SQL 片段 |
| `server/internal/notify` | auth、profile、platform | `notifications.go`：站内通知、规则变更文案、监督通知收件人 `ContractSupervisorRecipients` |
| `server/internal/quota` | platform | `quota.go`：`GoalVersion`、`ComputeStats`、按天重建额度、月度占用、打卡审批状态常量 |
| `server/internal/chat` | auth、profile、platform | `conversations.go`：私聊会话与消息 REST（列表 / 历史 / 发送 / 已读 / 撤回 / 幂等 / 限流）；`realtime.go`：SSE hub 与 `/api/events` |
| `server/internal/social` | auth、mutual、notify、profile、platform | `friends.go`：好友申请与解除、`AreFriends`；`friend_invites.go`：邀请链接；`remarks.go`：好友备注设置 / 清除 |
| `server/internal/mutual` | auth、notify、profile、quota、platform | `mutual.go`：关系表读写、邀请/接受/拒绝/取消/解除、日期窗口与状态纯函数；`approval.go`：审批判定、待审批列表、批量确认/拒绝、审批通知聚合；`mutual_scan.go`：超时失效、D+2 提醒、关系与失效邀请自动结束扫描 |
| `server/internal/contract` | auth、mutual、notify、profile、quota、social、platform | 合约领域包，文件职责见下表 |

`server/internal/contract/` 内文件：

| 文件 | 职责 |
| --- | --- |
| `contract_view.go` | 合约视图组装（目标今天 / 明天状态、日历、额度汇总、手记合计、最终可解锁上限） |
| `contracts.go` | 合约创建 / 列表 / 详情、目标输入校验、周期重叠校验 |
| `checkins.go` | 逐目标打卡与撤销；互相监督期内进入待确认/被拒重交/取消限制；和平退出当天、已认输后继续打卡、认输提前退出次日起停止打卡 |
| `ledger.go` | 手记读写与汇总 |
| `settlement.go` | 合约级对账（预对账 / 正式对账）与最近结算读取（含和平退出的最终对账） |
| `fail.go` | 主动认输、快照与通知 |
| `contract_rules.go` | 改合约名、目标增删改、严格模式、和平退出、延期 |
| `budget.go` | 月预算、自然月上限校验与启动回填（`BackfillBudgets`） |
| `shares.go` | 监督链接、合约分享、我监督的与只读视图 |
| `milestones.go` | 提交状态推导、里程碑扫描（`StartMilestoneLoop`） |
| `pledges.go` | 承诺资料版本与图片存取 |
| `*_test.go` | 测试与对应实现同包；`helpers_test.go` 提供测试用 `day` 日期工具 |

### 前端文件

| 路径 | 职责 |
| --- | --- |
| `web/src/App.vue` | 标签页与合约切换、会话 / 通知入口、SSE 连接与补拉 |
| `web/src/api.ts` | 类型与请求封装 |
| `web/src/lib/` | 账单解析、金额格式化、状态文案 |
| `web/src/components/` | 各功能面板（含 `LedgerCard.vue`、`ChatsView.vue`、`ChatThreadView.vue`、`NicknameModal.vue`） |
