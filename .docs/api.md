# 接口清单

> 后端 Go 服务，统一 `/api` 前缀；本地开发时 Vite 把 `/api` 代理到 `8080`。
> 认证用 session cookie：`withUser` 允许游客身份，`requireUser` 要求已登录。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查，不需要身份 |
| POST | `/api/auth/register` | 注册，201；有游客 cookie 时继承游客数据 |
| POST | `/api/auth/login` | 登录，200 |
| POST | `/api/auth/logout` | 退出，删除当前会话 |
| GET | `/api/auth/me` | 当前身份；游客返回 `authenticated:false` |
| PATCH | `/api/auth/me` | 修改自己的全局昵称（`{name}`，需登录） |
| POST | `/api/auth/password` | 修改密码，需登录 |
| GET | `/api/budget` | 每月可花 / 日均上限 / 本月已占用 / 剩余 |
| PUT | `/api/budget` | 设置月预算；不能低于已承诺月份的占用 |
| GET | `/api/friends` | 好友列表；`name` 为当前查看者展示名（备注 > 昵称 > 账号），附原始 `remark` |
| DELETE | `/api/friends/{id}` | 解除好友，同时撤销双方分享；保留会话、消息、备注 |
| PUT | `/api/friends/{id}/remark` | 设置 / 覆盖好友备注（仅好友，`{remark}`） |
| DELETE | `/api/friends/{id}/remark` | 清除好友备注（不要求仍是好友） |
| GET | `/api/friends/requests` | 收到的 / 发出的待处理申请 |
| POST | `/api/friends/requests` | 按账号精确查找并发送申请 |
| POST | `/api/friends/requests/{id}/accept` | 接受申请 |
| POST | `/api/friends/requests/{id}/decline` | 拒绝申请 |
| POST | `/api/friends/invites` | 生成或复用一条 7 天有效的一次性邀请 |
| GET | `/api/friends/invites/{token}` | 公开读取邀请人与有效期 |
| POST | `/api/friends/invites/{token}/accept` | 接受邀请，需登录 |
| GET | `/api/conversations` | 私聊会话列表与私聊未读总数 |
| GET | `/api/conversations/{peerId}/messages` | 与某用户的私聊历史（`before` 游标、`limit` 默认 30 最大 100） |
| POST | `/api/conversations/{peerId}/messages` | 发送纯文本私聊消息；首次发送时创建会话 |
| POST | `/api/conversations/{peerId}/read` | 标记与某用户的会话已读 |
| POST | `/api/conversations/{peerId}/messages/{id}/recall` | 2 分钟内撤回自己的消息 |
| GET | `/api/events` | SSE 实时事件流（新消息、撤回），需登录 |
| GET | `/api/messages` | 系统通知会话列表：每个往来对象一个会话 + 未读会话数 / 待确认数 |
| GET | `/api/messages/{peerId}` | 系统通知详情：消息按自然日分组，附当天的规则改动汇总 |
| POST | `/api/messages/{peerId}/read` | 打开系统通知会话，普通消息标已读，跳过 critical |
| POST | `/api/notifications/{id}/read` | 确认单条 critical |
| GET | `/api/notifications/{id}/pledge-image` | 通知附带的承诺图片，按通知收件人鉴权 |
| GET | `/api/contracts` | 我的合约，按起始日倒序；不含 archived |
| POST | `/api/contracts` | 创建合约（合约名 / 初始额度 / 周期 / 起始日 / 严格 / 目标列表） |
| GET | `/api/contracts/{id}` | 合约详情（目标、日历、额度、提交状态、当前监督者 `supervisors`、互相监督关系 `mutual`） |
| PATCH | `/api/contracts/{id}` | 只改合约名 |
| PUT | `/api/contracts/{id}/pledge` | 承诺资料存一版（multipart：`text` / `image` / `removeImage`），返回合约详情 |
| GET | `/api/contracts/{id}/pledge/image` | 承诺图片，所有者或已分享监督者；`?version=` 取旧版 |
| GET | `/api/share/{token}/pledge/image` | 同上的免登录版本 |
| POST | `/api/contracts/{id}/goals` | 加目标，明日起生效 |
| PATCH | `/api/contracts/{id}/goals/{key}` | 改名即时生效，改额度明日起生效 |
| DELETE | `/api/contracts/{id}/goals/{key}` | 删目标，明日起生效 |
| POST | `/api/contracts/{id}/checkins` | 批量勾选今天的目标；互相监督有效期内进入待确认，被拒目标当日可重交 |
| DELETE | `/api/contracts/{id}/checkins/{key}` | 撤销今天某个目标的打卡；已审批通过的不可撤回 |
| GET | `/api/contracts/{id}/ledger` | 手记列表与合计，仅所有者 |
| PUT | `/api/contracts/{id}/ledger/{date}` | 覆盖某天手记总额，仅进行中 |
| DELETE | `/api/contracts/{id}/ledger/{date}` | 删除某天手记，仅进行中 |
| POST | `/api/contracts/{id}/strict` | 开启严格模式；不能直接关闭，关闭只能走和平退出 |
| POST | `/api/contracts/{id}/abandon` | 和平退出：`active` 转 `abandoned` 并通知监督者；`failed` 只写提前退出标记，保持 `failed` 且不通知 |
| POST | `/api/contracts/{id}/concede` | 主动认输；只在手记支出 > 最终可解锁上限时可用 |
| POST | `/api/contracts/{id}/extension` | 使用一次延期，截止日 = 当天 + 7 |
| POST | `/api/contracts/{id}/settlement` | 提交日总额：周期内（含结束日）为预对账，结束日次日起正式对账；和平退出只算到退出日 |
| GET | `/api/contracts/{id}/settlement` | 读取最近结算 |
| POST | `/api/contracts/{id}/supervisor` | 生成或复用免登录监督链接；仅进行中 |
| GET | `/api/contracts/{id}/shares` | 好友及分享状态，仅所有者 |
| POST | `/api/contracts/{id}/shares` | 分享给某个好友 |
| DELETE | `/api/contracts/{id}/shares/{userId}` | 撤销分享 |
| GET | `/api/supervised` | 我监督的合约列表（含有效互相监督伙伴的合约；带 `mutual` / `pendingApprovals`） |
| GET | `/api/supervised/{id}` | 监督详情，只读（含互相监督伙伴；带 `mutual` / `pendingApprovals` / `dayGoals`） |
| GET | `/api/mutual` | 当前互相监督关系、待处理邀请、伙伴信息、待我审批数 |
| POST | `/api/mutual/invites` | 发起互相监督邀请（`{friendId}`） |
| POST | `/api/mutual/invites/{id}/accept` | 接受邀请，次日生效 |
| POST | `/api/mutual/invites/{id}/decline` | 拒绝邀请 |
| DELETE | `/api/mutual/invites/{id}` | 邀请方取消邀请 |
| POST | `/api/mutual/end` | 单方解除互相监督，次日生效 |
| GET | `/api/mutual/pending` | 待我审批的打卡，按合约/日期分组 |
| POST | `/api/mutual/checkins/decisions` | 批量确认/拒绝待审批打卡 |
| GET | `/api/share/{token}` | 免登录只读视图，无身份 |

旧的 `POST /api/contracts/{id}/checkin` 已删除，改成上面的 `checkins`。

## 请求体约定

金额一律为整数「分」。

- `POST /api/contracts`：`{title, initialQuota, periodDays, startDate, strict, goals:[{name, dailyQuota}]}`
- `POST /api/contracts/{id}/checkins`：`{goalKeys: ["..."]}`；只能打卡今天，日期由服务端取
- `POST /api/contracts/{id}/abandon`：`{reason}`；原因可空（默认「因为各种原因，我不玩了」），不超过 200 字
- `POST /api/contracts/{id}/settlement`：`{dailyTotals: [{date, amount}]}`；只统计周期内的正数金额
- `PUT /api/contracts/{id}/ledger/{date}`：`{amount}`；金额为分，必须大于 0
- `POST /api/contracts/{id}/concede`：无请求体
- `PUT /api/budget`：`{monthlyBudget}`；不能低于已承诺月份的占用

## 消息

这里的「消息」指系统通知，不是私聊；私聊见下方「好友与私聊」。

`GET /api/messages` 返回 `{threads, unreadThreads, criticalUnread}`，每个会话形如
`{peerId, peerAccount, peerName, preview, previewSeverity, previewAt, unread, criticalUnread}`。
`peerId = 0` 是「系统通知」。

`GET /api/messages/{peerId}` 返回 `{peerId, peerAccount, peerName, criticalUnread, days}`，
`days` 形如 `{day, summary, items}`：`summary` 只统计当天的规则改动，`items` 是逐条消息
`{id, type, severity, body, contractId, createdAt, read}`。

- `severity` 三档：`critical`（未提交违约、对账非通过、移出监督者、严格模式下修改承诺资料、和平退出、主动认输、被移出监督者本人的通知）、`warn`（D+3 逾期、D+7 未提交）、`info`（其余）。
- 和平退出发 `contract_abandoned`，不带承诺资料；主动认输发 `contract_failed`，带最新版承诺图片；旧的 `contract_strict_exit` 不再产生，只保留历史消息。
- 打开会话即把该会话的普通消息标为已读；`critical` 只能通过 `POST /api/notifications/{id}/read` 逐条确认。
- 严格模式下移除监督者会发两条消息：剩余监督者收到「把 X 移出监督者」，被移除者本人收到 `contract_supervisor_removed`；两条都附当时的承诺图片。被移除者已失去合约访问权，消息里的合约入口不可点，但图片仍可按通知 ID 查看。
- 会话长度取决于有往来的对象数，与事件条数无关：被监督者怎么改规则，会话列表都只有一行。规则改动在会话内仍逐条展示，同一天的那几条前面加一行「改了 N 处」的汇总。
- 徽标用 `unreadThreads`（未读会话数），不是未读消息数。
- 会话详情只取最近 100 条，暂无分页。

## 好友与私聊

所有私聊相关接口需登录。展示名规则：当前查看者视角 `备注 > 全局昵称 > 账号`；匿名页面回退昵称 / 账号。`/api/messages` 仍是系统通知，与私聊无关。

### 昵称与备注

- `PATCH /api/auth/me` `{name}`：修改自己的全局昵称；返回与 `GET /api/auth/me` 相同的身份视图。
- `PUT /api/friends/{id}/remark` `{remark}`：设置 / 覆盖对某位好友的备注（仅好友可设）；返回 `{remark}`。
- `DELETE /api/friends/{id}/remark`：清除备注（不要求仍是好友）；返回 `{ok:true}`。
- 昵称 / 备注 trim 后 1–24 个 Unicode 字符、禁止控制字符；错误为 400 中文文案；给非好友设备注 403；给自己设备注 400。

### 会话与消息

- `GET /api/conversations` → `{conversations: [{conversationId, peer: {id, account, name, isFriend}, lastMessage, unread}], unreadTotal}`，按最后一条消息 ID 倒序；无会话返回空数组。`peer.name` 为当前查看者展示名。
- `GET /api/conversations/{peerId}/messages?before={messageId}&limit={n}` → `{conversationId, peer, messages, hasMore}`；`messages` 按 `id` 升序（旧 → 新）；默认 30 条、最大 100 条；从未聊过时返回 `conversationId: 0`、空数组、`hasMore: false`。
- `POST /api/conversations/{peerId}/messages` `{content, quoteMessageId?, clientMsgId?}` → 201 `{message}`；首次发送时懒创建会话；同一 `clientMsgId` 重放返回 200 同一条消息；`clientMsgId` 为空则不去重。
- `POST /api/conversations/{peerId}/read` → 200 `{ok:true}`；把该会话标到当前最新消息；会话不存在也返回成功。
- `POST /api/conversations/{peerId}/messages/{id}/recall` → 200 `{message}`；重复撤回幂等返回撤回态。

消息视图：`{id, senderId, content, quoted: {id, senderId, content, recalled} | null, recalled, clientMsgId?, createdAt}`；`createdAt` 为 Unix 秒；已撤回消息 `recalled:true`、`content:""`，被引用消息已撤回时 `quoted.recalled:true`、`quoted.content:""`。

规则与错误：
- 非好友不能发送（403「你们已不是好友，无法发送消息」），但仍可查看历史与标记已读。
- 消息 trim 后非空、≤2000 字符；每用户 5 分钟最多 60 条，超限 429「发送过于频繁，请稍后再试」。
- 引用只能指向同会话未撤回消息，否则 400「引用的消息不存在或已撤回」。
- 撤回仅发送者本人且在 2 分钟内（服务端按秒级精度判定）；非发送者 403「只能撤回自己的消息」、超时 400「超过 2 分钟，无法撤回」、不存在 404「消息不存在」。
- `GET /api/events`：SSE（`text/event-stream`），响应头包含 `Cache-Control: no-cache, no-transform` 与 `X-Accel-Buffering: no`，推送：
  - `event: message.created`，data `{conversationId, peer, message}`（`peer` 按接收者视角为对方）；
  - `event: message.recalled`，data `{conversationId, peerId, messageId, recalledAt}`。
  - 单实例进程内 hub；20 秒心跳 `: ping` 并校验登录态；事务提交后才推送，幂等重放 / 重复撤回不重复推；服务端不存事件历史，断开后由前端重连并调用 REST 补拉。

## 互相监督

完整机制说明见 [mutual-supervision.md](mutual-supervision.md)。

- 开启条件：互为好友；双方合约均为 `active`、`strict = 1`、今天及明天都在周期内；每合约同一时间最多一个 `pending/active` 关系。
- 邀请/接受：`POST /api/mutual/invites` `{friendId}` 返回 `{id, status:"pending"}`；接受返回 `{ok:true, effectiveFrom:"YYYY-MM-DD"}`（次日）。
- `GET /api/mutual` → `{incoming, outgoing, current?, pendingForMe}`；`current` 含 `status/partner/effectiveFrom/effectiveTo/pendingForMe/pendingForPartner`。
- `POST /api/mutual/end` → `{ok:true, effectiveTo:"YYYY-MM-DD"}`；解除好友自动触发解除并通知。
- 打卡状态：`approved` / `pending` / `rejected` / `expired`。互监有效期内（按打卡日落在 `[effectiveFrom, effectiveTo]`）提交进入 `pending`，审批人记在 `approver_id`；非互监日与旧数据为 `approved`。
- 确认窗口按天：打卡日 D 提交，D、D+1、D+2 可确认，D+2 24:00 截止，D+3 零点未处理自动 `expired`；确认后追溯计入 D。
- 被拒绝的目标仅 D 当天可重新提交（回到 `pending`，不重置窗口）；已确认（`approver_id` 非空）不可撤回；待确认当天本人可取消。
- `GET /api/mutual/pending` → `{groups:[{contractId, contractTitle, owner:{id,account,name}, date, lastConfirmDate, items:[{id, goalKey, goalName, quota, resubmitCount, submittedAt}]}], total}`。
- `POST /api/mutual/checkins/decisions` `{items:[{id, decision:"approved"|"rejected"}]}` → `{ok:true, approved, rejected}`；仅 `approver_id = 当前用户` 且 `pending` 且未过 D+2 可操作；批量事务处理，任一不满足整批失败。
- 正式对账/认输不因 `pending` 阻塞，按当前已确认计算；进入 `settled` / `failed` 或最终对账时剩余 `pending` 关闭为 `expired`。
- 合约视图新增 `todayPending`、`pendingCount`、`mutual`（`{id,status,partner,effectiveFrom,effectiveTo}`）、目标 `todayStatus`、日历格 `pending`；监督视图新增 `todayPending`、`mutual`、`pendingApprovals` 与 `dayGoals`（`[{date, goals:[{key,name,quota,status,checkinId?,resubmitCount?,canDecide?}]}]`，`status` 为 `approved/pending/rejected/expired/missed/todo/future`，`canDecide` 仅审批人且未过 D+2 时为 true）；`GET /api/contracts/{id}/shares` 的条目带 `mutual` 标记；`GET /api/supervised` 列表条目带 `mutual` 与 `pendingApprovals`。
- 通知类型：`mutual_invited/accepted/declined/cancelled/ended`、`checkin_pending`、`checkin_pending_reminder`、`checkin_reviewed`、`checkin_expired`；走通知中心，无 SSE。

## 预对账

`POST /api/contracts/{id}/settlement` 在合约进行中（含结束日当天）只做预对账：

- 返回 `provisional: true`，`verdict` 为空；额外返回 `finalCeiling`（最终可解锁上限）、`lost`（断签损失）、`recoverable`（按当前支出，之后全勤是否还能追回）。
- 只统计截止到今天的支出；不写 `settlements`、不改状态、不推送监督者。
- 结束日的次日起才是正式对账；正式对账仍按 `totalSpent > unlocked` 和完成率判定。
- 未开始、已结算、已认输的合约拒绝；已结算合约不再允许重复对账。

## 手记

手记是「不上传账单也能看余额」的反馈层，存在服务端，只有所有者能读；监督者视图不返回手记，也不返回明细。

- `GET /api/contracts/{id}/ledger` → `{entries:[{date, amount}], total}`；只允许所有者。
- `PUT /api/contracts/{id}/ledger/{date}` `{amount}`：按日覆盖；金额为分且 > 0；日期必须在合约周期内且不晚于今天；只有 `active` 且周期内可写。
- `DELETE /api/contracts/{id}/ledger/{date}`：删除某天。
- 合约视图增加 `ledgerTotal` 与 `finalCeiling`（= `totalQuota − lost`）。
- 手记不参与违约判定；判负时服务端把手记总额、已解锁、总额度、上限写成不可变快照，之后手记只读。

## 主动认输

`POST /api/contracts/{id}/concede`，无请求体。

- 条件：所有者、`active`、今天在周期内、手记合计 > `finalCeiling`。
- 成功后合约进入 `failed`，写入 `failedOn`、`failedSpent`、`failedUnlocked`、`failedTotalQuota`、`failedCeiling`；不可撤销。
- 之后：财务口径冻结（`unlocked/lost/finalCeiling` 不再变化），打卡仍可进行到周期结束；目标、承诺资料、监督者、延期、严格模式都不能再改；不能对账。
- 认输后仍可和平退出（提前退出）：`POST /api/contracts/{id}/abandon` 只写 `abandonedOn`，状态保持 `failed`；退出当天仍可打卡，次日起停止打卡并释放周期重叠，次日可开新合约；不通知监督者、不收回承诺资料、不恢复对账，月度预算占用仍截到认输日。
- 所有当前监督者收到 `contract_failed` critical 通知，附最新版承诺图片；文案写明「按手记主动认输，不是账单对账结果」。
- 监督者视图返回 `failedOn/failedSpent/failedUnlocked/failedTotalQuota/failedCeiling`，不返回日常手记；若已提前退出还带 `abandonedOn`；承诺资料继续展示（与和平退出相反）。
- 月度预算占用截到认输日；未提前退出时周期重叠仍按原周期占满，提前退出后按 `abandonedOn` 释放。
- 所有者合约视图始终返回 `supervisors: [{id, account, name}]`，按分享先后排序；`active` 时可用 `/shares` 增删监督者，结束后只读展示。

## 和平退出

`POST /api/contracts/{id}/abandon`，入参 `{reason}`。

- 合约进入 `abandoned`，`abandonedOn` 记录退出日；今天仍是最后一天，明天起终止，不能恢复。
- 退出当天仍可打卡 / 撤销；历史日历、完成率、断签损失、已解锁额度冻结，不追溯、不倒扣。
- 所有当前监督者收到 `contract_abandoned` critical 通知，必须逐条确认；通知写退出原因，不带承诺资料。
- 监督者保留只读访问；`GET /api/supervised/{id}` 不再返回 `pledge`，改为 `pledgeWithdrawn: true`；所有者仍能看到自己的资料。
- 退出后不能增删目标、改额度、改合约名、改承诺资料、增删监督者、延期；严格模式不能直接关闭，唯一出口就是和平退出。
- 最终对账从退出次日开放；只统计「起始日 → 退出日」，状态仍保持 `abandoned`，返回 `settled: true` / `verdict`。
- 已认输（`failed`）合约调用本接口走提前退出分支：只写 `abandonedOn`、记录 `exited` 事件，状态保持 `failed`；不通知监督者，承诺资料不收回，月度预算仍截到认输日；周期重叠从退出次日起释放。

## 承诺资料

一份承诺 = 一段文字（≤500 字）+ 最多一张图（JPG / PNG / WebP，≤5MB）。每次保存追加一版，
旧版本永久保留，`GET /api/contracts/{id}` 与监督视图都带 `pledge: {version, text, hasImage, updatedAt}`。

- 首次填写不推送；之后在严格模式下修改算 `critical`，消息正文带上修改前的文字，`pledgeVersion` 指向修改前那一版（有图时才有值）。
- 和平退出后，监督者页不再返回当前 `pledge`；已送达消息里的图片仍按通知收件人鉴权，不追回。
- 违约、退出严格模式、移出监督者的消息会附带当时的**最新一版**承诺图片，同样用 `pledgeVersion`；移除监督者时，被移除者本人和剩余监督者各收到一条。
- 图片不放静态目录，只走三个鉴权路由：合约图片按 session 判断是否为所有者或已分享监督者，免登录链接按 token 绑定合约，消息里的图片按通知收件人鉴权。
