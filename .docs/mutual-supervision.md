# 互相监督机制

> 说明互相监督模式的产品规则、审批状态机、额度与对账联动、通知与实现边界。
> 接口清单见 [api.md](api.md)，数据模型与代码组织见 [architecture.md](architecture.md)。

## 一、是什么

两个互为好友、各自持有**严格模式**合约的用户，可以建立一对一的互相监督关系。

开启后（次日生效），双方在有效区间内的打卡按目标进入「待确认」：对方确认后才解锁额度；已确认不可撤回；被拒绝的目标当天可以重新提交；打卡日 D 提交后，D、D+1、D+2 三天内可确认，D+3 零点仍未处理自动失效。

应用只负责审批状态与额度联动；「如何证明任务完成」由用户在私聊、微信等渠道自行完成，应用不做证据上传或聊天内审批。

## 二、开启条件与关系生命周期

- 双方必须互为好友。
- 双方合约都必须：`status = active`、`strict = 1`、今天在周期内、明天仍在周期内。
- 每份合约同一时间最多一个 `pending` / `active` 互相监督关系。
- 一方邀请、另一方接受；接受后的次日为 `effective_from`，从该日起新提交的打卡需要审批。
- 邀请挂起时邀请方可取消；自己发起新邀请会替换自己合约上旧的挂起邀请。
- 任一方可单方解除，次日生效并通知对方。
- 解除好友会自动解除双方的互相监督关系（次日生效）并通知对方。
- 任一方合约结算、和平退出、认输、到期或归档时，关系自动结束。
- 结束当天仍按审批口径，次日另一方恢复自我报告，可重新邀请新伙伴。
- 不要求双方合约周期一致，也不影响现有只读监督者；互相监督不替代严格模式。

权限：
- 有效期内（`effective_from <= 今天` 且未过 `effective_to`），伙伴拥有该合约的只读访问与审批权，也能查看承诺图片。
- 严格模式下的规则变更、对账结果、退出、认输等监督通知，收件人为 `contract_shares` 与有效互监伙伴的并集（去重）。
- 关系结束或过期后不再拥有合约访问权；但已分配给自己的待确认打卡仍可通过待审批列表处理到 D+2 窗口结束。

## 三、日期口径：非互相监督 ↔ 互相监督

以**打卡日 D 是否落在互相监督有效区间 `[effective_from, effective_to]`** 判定：

- D 不在区间内：本人打卡即 `approved`，不会产生 `pending` / `rejected`。
- D 在区间内：提交进入 `pending`，审批人记录在该条打卡的 `approver_id` 上。
- 解除次日生效，所以解除当天仍是互监日：当天新提交仍为 `pending`；次日起恢复自打卡 `approved`。
- 解除/结束**不会**把已 `rejected` 改成 `approved`，也不会自动通过 `pending`。
- 互监日产生的 `pending` 即使关系结束，仍由原审批人处理到 D+2 窗口结束；合约进入 `settled` / `failed` 或最终对账时统一关闭为 `expired` 的除外。
- 互监日产生的 `rejected` 只有在 D 当天未过时才可由本人重新提交，重交回到 `pending`，仍按原 D 计算窗口，不重置期限；D 已过则永久保持 `rejected`。
- 认输后财务冻结，本人后续打卡直接 `approved`（仅记录、不再审批）；但对方合约当天的打卡仍按互监日口径处理。

## 四、审批状态机

每条打卡 `(contract_id, goal_key, checkin_date)` 有四种状态：

| 状态 | 含义 | 进入方式 | 后续变化 |
| --- | --- | --- | --- |
| `approved` | 已生效，计入额度 | 非互监日自打卡；审批人确认；认输后自打卡 | 互监确认的 `approved`（`approver_id` 非空）不可撤回；自打卡当天可取消 |
| `pending` | 待确认，不解锁额度 | 互监日提交或重交 | 确认 → `approved`；拒绝 → `rejected`；D+3 零点 → `expired`；当天本人可取消 |
| `rejected` | 被拒绝 | 审批人拒绝 | 仅 D 当天本人可重交回 `pending`；D 过后永久保持 |
| `expired` | 超时失效或合约终局关闭 | D+3 零点未处理；正式对账/认输/最终对账关闭 | 不可再操作 |

操作规则：

- 逐目标审批：可只确认部分目标，其余保持 `pending`，已确认部分立即解锁。
- 审批人只能操作 `approver_id = 自己` 且状态为 `pending`、`today <= D+2` 的记录。
- 批量审批接口在同一事务内处理；任一记录不满足条件则整批失败。
- 已通过不可撤回；已拒绝必须由本人重新提交后才能再次审批。
- 待确认当天本人可取消（删除记录并刷新审批人未读通知内容）；D 过后不能取消。
- 重交会累加 `resubmit_count`，待审批列表与通知会展示为重新提交。

## 五、额度、统计与对账

- 只有 `approved` 计入已解锁、日历 earned、完成率、断签损失；`pending` 不解锁，单独展示。
- 打卡日未过完整时 `pending` 不计损失；D 过后仍未确认按未确认暂计损失并拉低完成率；窗口内确认后追溯恢复。已通过不可撤回，已解锁只增不减。
- 正式对账、认输**不阻塞**：按当前已确认计算。
- 预对账仍可随时看当前预估。
- 进入 `settled` / `failed` 或和平退出最终对账时，把剩余 `pending` 关闭为 `expired`，之后不能再确认，也不改已冻结快照。
- 认输后财务冻结，后续打卡直接 `approved`。
- 和平退出当天打卡仍需审批，最终对账同样按当前已确认。

视图新增字段：
- 合约视图：`todayPending`、`pendingCount`、`mutual`（当前/今日仍有效关系）、目标 `todayStatus`、日历格 `pending`。
- 监督视图：`todayPending`、`mutual`、`pendingApprovals`，并复用目标状态与日历 `pending`。
- 监督视图 `dayGoals`：按日历逐日展开目标与审批状态（`{date, goals:[{key, name, quota, status, checkinId?, resubmitCount?, canDecide?}]}`），`status` 取 `approved / pending / rejected / expired / missed / todo / future`；`canDecide` 仅当查看者是审批人且未过 D+2 时为 true，此时返回 `checkinId`。

## 六、通知

均走现有通知中心，不新增 SSE 事件（系统通知保持非实时）。

| 类型 | 接收者 | 严重级别 | 触发 |
| --- | --- | --- | --- |
| `mutual_invited` | 被邀请方 | info | 发起邀请 |
| `mutual_accepted` | 邀请方 | info | 接受邀请 |
| `mutual_declined` | 邀请方 | info | 拒绝邀请 |
| `mutual_cancelled` | 对方 | info | 取消邀请、邀请因合约失效自动取消 |
| `mutual_ended` | 对方 | 单方解除/解除好友为 critical；认输/和平退出为 warn；结算/到期为 info | 关系解除或自动结束 |
| `checkin_pending` | 审批人 | info | 提交/重交待确认；同一合约同一天存在未读通知时更新该条，不重复新增；已读后再提交则新增 |
| `checkin_pending_reminder` | 审批人 | warn | 最后确认日 D+2 仍未处理，提醒一次 |
| `checkin_reviewed` | 打卡本人 | 全部确认 info；含拒绝 warn | 审批人批量确认/拒绝后 |
| `checkin_expired` | 打卡本人（系统通知会话） | warn | 超时失效 |

## 七、后台扫描

`mutual.StartMutualLoop` 启动时先扫一次，之后按 `MUTUAL_INTERVAL`（默认 5 分钟）扫描：

1. `pending` 且今天 > D+2：置为 `expired`，通知本人。
2. `pending` 且今天 = D+2 且未提醒：提醒审批人一次，写入 `reminder_sent_at`。
3. `active` 关系任一合约不再 active 或已过周期：结束关系，按结束日写 `effective_to`，通知仍在合约期内的另一方。
4. 清理因合约失效而无法开启的挂起邀请。

超时与提醒均使用带状态条件的单行更新，只对实际变更的记录发通知，避免与并发审批竞态。

## 八、接口概览

完整清单见 [api.md](api.md)。

- `GET /api/mutual`：当前关系、待处理邀请、伙伴信息、待我审批数量。
- `POST /api/mutual/invites` `{friendId}`：发起邀请。
- `POST /api/mutual/invites/{id}/accept`、`POST .../decline`、`DELETE /api/mutual/invites/{id}`：接受、拒绝、取消邀请。
- `POST /api/mutual/end`：单方解除（次日生效）。
- `GET /api/mutual/pending`：待我审批的打卡，按合约/日期分组，含目标名、额度、打卡日、最后确认日、重交次数。
- `POST /api/mutual/checkins/decisions` `{items:[{id, decision:"approved"|"rejected"}]}`：批量审批。
- `POST /api/contracts/{id}/checkins`：按互监区间决定 `pending` / `approved`，并支持被拒目标当日重交。
- `DELETE /api/contracts/{id}/checkins/{key}`：已审批通过（`approver_id` 非空）的打卡返回 409；待确认/被拒绝/自打卡当天可取消。

## 九、实现位置

| 路径 | 职责 |
| --- | --- |
| `server/internal/mutual/mutual.go` | 关系表读写、邀请/接受/拒绝/取消/解除、日期窗口与状态纯函数、通知辅助与自动结束辅助 |
| `server/internal/mutual/approval.go` | 审批判定、待审批列表、批量决定、审批通知聚合 |
| `server/internal/mutual/mutual_scan.go` | 超时失效、最后确认日提醒、关系与邀请自动结束（`StartMutualLoop`） |
| `server/internal/notify/notifications.go` | 监督通知收件人 `ContractSupervisorRecipients`（分享监督者 + 有效互监伙伴） |
| `server/internal/contract/checkins.go` | 打卡提交/撤销/重交接入审批状态机 |
| `server/internal/quota/quota.go`、`server/internal/contract/contract_view.go` | 只统计 `approved`，视图输出待确认信息 |
| `server/internal/contract/shares.go`、`server/internal/contract/pledges.go` | 互监伙伴只读访问、监督列表与承诺图片鉴权 |
| `server/internal/contract/settlement.go`、`server/internal/contract/fail.go`、`server/internal/contract/contract_rules.go`、`server/internal/social/friends.go` | 对账/认输/退出/解除好友联动 |
| `server/internal/platform/schema.sql`、`server/internal/platform/db.go` | `mutual_supervisions` 表与 `checkins` 审批字段迁移 |
| `web/src/api.ts` | 互相监督类型与接口封装 |
| `web/src/components/MutualPanel.vue` | 合约页三点菜单内的互相监督面板：邀请/接受/拒绝/取消/解除、关系与待审批入口 |
| `web/src/components/ContractDetail.vue` | 合约主页待确认/已驳回/已失效目标状态、互监提示与日历待确认样式 |
| `web/src/components/SuperviseView.vue` | 我监督的详情页：日历切换日期、按日目标状态、同意/驳回与全部同意 |
| `web/src/components/SupervisedList.vue` | 我监督的列表：互相监督与待审批数量标签 |

## 十、边界与已知限制

- 审批入口在「我监督的」详情页：列表与合约页互相监督面板展示待审批数量并可跳转，但暂无跨合约的集中待审批页，通知中心也不提供直接审批按钮。
- 审批通知走通知中心，不是实时推送。
- 应用不做证据上传、审批理由或聊天内审批。
- 审批窗口固定为打卡日 D、D+1、D+2，不可配置。
- 同一合约同一时间只能有一个互相监督伙伴，不支持群组监督。
- 已确认打卡不可撤回；超时失效后不可再确认。
