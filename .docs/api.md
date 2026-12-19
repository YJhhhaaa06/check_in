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
| POST | `/api/auth/password` | 修改密码，需登录 |
| GET | `/api/budget` | 每月可花 / 日均上限 / 本月已占用 / 剩余 |
| PUT | `/api/budget` | 设置月预算；不能低于已承诺月份的占用 |
| GET | `/api/friends` | 好友列表 |
| DELETE | `/api/friends/{id}` | 解除好友，同时撤销双方分享 |
| GET | `/api/friends/requests` | 收到的 / 发出的待处理申请 |
| POST | `/api/friends/requests` | 按账号精确查找并发送申请 |
| POST | `/api/friends/requests/{id}/accept` | 接受申请 |
| POST | `/api/friends/requests/{id}/decline` | 拒绝申请 |
| POST | `/api/friends/invites` | 生成或复用一条 7 天有效的一次性邀请 |
| GET | `/api/friends/invites/{token}` | 公开读取邀请人与有效期 |
| POST | `/api/friends/invites/{token}/accept` | 接受邀请，需登录 |
| GET | `/api/messages` | 会话列表：每个往来对象一个会话 + 未读会话数 / 待确认数 |
| GET | `/api/messages/{peerId}` | 会话详情：消息按自然日分组，附当天的规则改动汇总 |
| POST | `/api/messages/{peerId}/read` | 打开会话，普通消息标已读，跳过 critical |
| POST | `/api/notifications/{id}/read` | 确认单条 critical |
| GET | `/api/notifications/{id}/pledge-image` | 通知附带的承诺图片，按通知收件人鉴权 |
| GET | `/api/contracts` | 我的合约，按起始日倒序；不含 archived |
| POST | `/api/contracts` | 创建合约（合约名 / 初始额度 / 周期 / 起始日 / 严格 / 目标列表） |
| GET | `/api/contracts/{id}` | 合约详情（目标、日历、额度、提交状态、当前监督者 `supervisors`） |
| PATCH | `/api/contracts/{id}` | 只改合约名 |
| PUT | `/api/contracts/{id}/pledge` | 承诺资料存一版（multipart：`text` / `image` / `removeImage`），返回合约详情 |
| GET | `/api/contracts/{id}/pledge/image` | 承诺图片，所有者或已分享监督者；`?version=` 取旧版 |
| GET | `/api/share/{token}/pledge/image` | 同上的免登录版本 |
| POST | `/api/contracts/{id}/goals` | 加目标，明日起生效 |
| PATCH | `/api/contracts/{id}/goals/{key}` | 改名即时生效，改额度明日起生效 |
| DELETE | `/api/contracts/{id}/goals/{key}` | 删目标，明日起生效 |
| POST | `/api/contracts/{id}/checkins` | 批量勾选今天的目标 |
| DELETE | `/api/contracts/{id}/checkins/{key}` | 撤销今天某个目标的打卡 |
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
| GET | `/api/supervised` | 我监督的合约列表 |
| GET | `/api/supervised/{id}` | 监督详情，只读 |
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
