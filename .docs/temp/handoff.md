# 交接文档

> 最后更新 2026-11-29。合约已改成「多目标 + 目标版本化」，用户级额度改成「自然月发出额度上限」，
> 同一时间只允许一个周期不重叠的合约。接口级与浏览器验证通过。
>
> 上一版（共享预算与多合约）已作废：多合约并存被移除，`contracts.monthly_budget` 与
> `contracts.daily_unlock` 两列已从表里删除，启动时自动迁移。

## 一、当前状态

| 编号 | 模块 | 状态 |
| --- | --- | --- |
| MVP-1 | 设合约（合约名 / 周期 / 起始日 / 初始额度 / 多目标） | 完成 |
| MVP-2 | 逐目标打卡，当天可撤销，不能补卡 | 完成 |
| MVP-3 | 额度进度、断签累计损失、部分完成日历 | 完成 |
| MVP-4 | 账单上传与 xlsx 解析 | 完成 |
| MVP-5 | 合约级对账与两类违约判定（完成率改金额口径） | 完成 |
| MVP-6 | 监督者只读页 + 惩罚卡片 | 完成 |
| AUTH-1 | 邮箱格式账号、会话登录、游客数据继承 | 完成 |
| FRIEND-1 | 好友申请、接受 / 拒绝、好友列表、解除 | 完成 |
| FRIEND-2 | 一次性好友邀请链接与接受页 | 完成 |
| SHARE-1 | 合约分享给好友、我监督的、只读详情 | 完成 |
| NOTIFY-1 | 站内通知、未读徽标、好友 / 分享 / 对账事件 | 完成 |
| STRICT-1 | 严格模式、规则编辑（增删目标 / 改额度）、退出通知 | 完成 |
| STATE-1 | 提交状态机、一次延期、D+3/7/14 里程碑通知 | 完成 |
| GOAL-1 | 目标版本化、次日生效、历史按快照重算 | 完成 |
| BUDGET-2 | 自然月发出额度上限、创建时按自然月校验 | 完成 |

## 二、启动方式

```powershell
# MySQL（复用已有容器，不要新建）
docker start mysql8.4

# 后端
cd d:\dev\projects\check_in\server
go build -o bin/checkin-server.exe .
# 可选：MILESTONE_INTERVAL=30s，默认 5m；测试状态机时可用 2s
.\bin\checkin-server.exe

# 前端
cd d:\dev\projects\check_in\web
npm run dev
```

- 用户界面：http://localhost:5173
- 监督者页面：http://localhost:5173/s/{token}

后台跑服务时注意：shell 退出会回收子进程，必须用后台任务方式启动。

## 三、环境事实（不要再猜）

| 项 | 值 |
| --- | --- |
| MySQL 地址 | `127.0.0.1:3307`（**不是 3306**，3306 被 Windows 本地 MySQL 占用） |
| MySQL 账号 | `root` / `ROOT123` |
| 容器名 | `mysql8.4` |
| 库名 | `checkin`（自动创建） |
| 后端端口 | `8080`（可用 `PORT` 环境变量覆盖） |
| 前端端口 | `5173`，proxy `/api` → `8080` |
| Go 模块名 | `checkin` |
| Go 版本 | 1.27.3 |
| 里程碑扫描 | `MILESTONE_INTERVAL`，默认 `5m`；启动时会先扫一次 |

后端连接参数均可用环境变量覆盖：`DB_USER` / `DB_PASS` / `DB_ADDR` / `DB_NAME` / `PORT`。

## 三·五、本轮口径（2026-11-29）

对应 `prd/02-decisions.md` 的 D-31 至 D-37。

| 决策 | 内容 | 放弃了什么 / 代价 |
| --- | --- | --- |
| 合约装多个目标 | 朋友订阅合约，对账与严格模式都在合约级 | 日历要表达部分完成，统计改成金额 |
| 目标版本化 | 增删改一律次日生效，历史按当日版本重建 | 目标表是版本表，重建要遍历每天 |
| 缺哪项扣哪项 | 已解锁额度永不倒扣，删目标只砍未来 | 用户可调低额度止损，但历史不变 |
| 完成率金额口径 | `已赚到 ÷ 应赚到`，只算已过完整天数 | 不能靠补便宜目标拉高完成率 |
| 总额度导出 | `B = I + N × Σu`，用户只填初始额度与每日额度 | 不能直接说「这个合约给 3000」 |
| 上限只在制定时校验 | 按自然月发出额度校验，运行时无闸门 | 超预算在创建时被拒；31 天月份多发出约 3% |
| 单合约 | 同一用户周期不重叠，新承诺加成合约内目标 | 长合约会占满周期；历史多合约被归档 |

## 四、数据模型要点

| 表 | 说明 |
| --- | --- |
| `users.monthly_budget` | 每月可花 `M`，分；折合每天 `M ÷ 30` |
| `contracts` | `title` 是合约名；`period_days` ≈ 1–90；`initial_quota` 创建后不可改 |
| `contract_goals` | 目标版本：`goal_key` 相同的多行是同一目标的历史版本，`effective_from/to` 互不重叠；`effective_to IS NULL` 表示仍然有效 |
| `checkins` | 唯一键 `(contract_id, goal_key, checkin_date)`；`quota` 是打卡当时的额度快照 |

重建任意一天的「应解锁」：取当天生效的所有目标版本，求和。因为版本不重叠，一天只会命中每个 key 的一条。

目标变更语义：

- 新增：`effective_from = 明天`
- 改额度：当前版本 `effective_to = 今天`，新版本从明天开始
- 删目标：`DELETE ... effective_from > 今天`，其余 `effective_to = 今天`
- 改名：直接改该 key 所有行的 `name`

同一天连续改两次额度会落在同一条「明天生效」的版本上，不会产生两条重叠版本。

合约视图里的目标同时给出两个时点：

| 字段 | 含义 |
| --- | --- |
| `activeToday` | 今天是否要求完成；新增但明天才生效的目标为 `false` |
| `dailyQuota` | 今天生效的额度；今天未生效时为 0 |
| `pendingFrom` / `pendingQuota` | 明天起生效的日期与额度，用于展示和编辑 |
| `endsToday` | 今天仍需完成，明天起不再要求（删除中的目标） |

编辑弹窗用 `pendingQuota` 作为初始值，所以连续改两次看到的是上一次的结果，而不是跳回旧值。

## 五、已验证的结果

### 单元测试

`go test ./...` 通过。`server/quota_test.go` 覆盖：

| 用例 | 断言 |
| --- | --- |
| 生效区间 | 关闭的版本只在结束日当天生效，之后不再计入 |
| 重叠天数 | 跨月区间 7 天、已关闭版本 1 天 |
| 部分完成 | 总额度 880、已解锁 750、损失 10、完成率 83%、部分完成标记正确 |
| 无完整日 | 完成率按 100 处理，避免第一天对账就判违约 |
| 跨月占用 | 11 月含初始额度的 16 天，12 月 14 天，两者之和等于总额度 |
| 额度变更 | 历史日子用旧额度，未来用新额度 |

### 接口冒烟（23 项断言全部通过）

| 场景 | 结果 |
| --- | --- |
| 创建 700 + 30/20/10 × 30 天 | 总额度 250000 分，每日 6000 分，初始只发 70000 分 |
| 全部打卡 | 已解锁 76000，全勤天数 1 |
| 撤销一项 | 已解锁 73000 |
| 重叠合约 | 拒绝：「同一时间只能有一个合约」 |
| 加目标 5 元/天（明日起） | 总额度 +14500，今天不可见 |
| 改额度 10 → 15（明日起） | 总额度 +14500，今日每日解锁不变 |
| 删目标 | 总额度 -43500，今天仍需完成 |
| 调低月预算 | 拒绝：「2026 年 12 月已经承诺了 ¥2170.00」 |
| 每日额度超日均 | 拒绝：「2026 年 12 月的额度只剩 ¥3000.00，这次要多占 ¥5600.00」 |
| 对账 | 无完整日时完成率 100，超支判定正确 |

### 浏览器

| 场景 | 结果 |
| --- | --- |
| 注册 → 设每月可花 3000 | 预算卡显示「¥3,000 / 月 · 折合每天 ¥100」 |
| 新建合约（初始 700，三目标 30/20/10） | 详情页顶部 `¥700 / ¥2,500` |
| 点「水果」 | `¥730 / ¥2500`，今日 `¥30 / ¥60` |
| 点「全部完成」 | `¥760 / ¥2500`，今日 `¥60 / ¥60`，按钮消失并提示可撤销 |
| 再点「水果」撤销 | 回到 `¥730 / ¥2500` |
| 新增目标「冥想 ¥5」 | 编辑弹窗立即出现该行并标注「明天起生效」，不点保存也能看到 |
| 把待生效目标改成 ¥8 | 弹窗保留一行并显示 8，详情页「明天起生效」显示「冥想 新增 ¥8 / 天」 |
| 删除待生效目标 | 弹窗中消失，本月已占用从 ¥828 回到 ¥820 |

接口级另有一组待生效断言：

| 场景 | 结果 |
| --- | --- |
| 新增目标 | `activeToday=false`、`pendingQuota`、`pendingFrom=明天` |
| 修改待生效目标 | 原地更新为 800，不产生第二条版本 |
| 删除待生效目标 | 从目标列表消失 |
| 改在用目标的额度 | `dailyQuota` 仍是今天值，`pendingQuota` 是新值 |
| 删除在用目标 | `activeToday=true` + `endsToday=true` |
| 修改已删除目标 | 拒绝：「目标已删除，明天起不再要求」 |

前端 `npm run build` 通过（含 `vue-tsc`），首屏 141KB。

### 老库迁移

启动时自动执行，已在本机验证：

| 项 | 结果 |
| --- | --- |
| 旧合约补目标版本 | 每个旧 `contracts` 行在 `contract_goals` 生成一条，额度取旧 `daily_unlock` |
| 旧打卡回填 | `goal_key` 与 `quota` 按所属合约的单目标补齐 |
| 唯一键重建 | 删 `uk_contract_date`，建 `uk_contract_goal_date` |
| 旧列删除 | `contracts.monthly_budget`、`contracts.daily_unlock` 已删除 |
| 多合约历史 | 相互重叠的活跃合约只保留最新的一个，其余置为 `archived`（不在列表显示） |
| 月预算回填 | 从未设置过月预算的用户，按现有合约的月度占用峰值回填 |

## 六、接口清单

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
| GET | `/api/notifications` | 最近 50 条通知 + 未读数 |
| POST | `/api/notifications/read` | 全部标记已读 |
| GET | `/api/contracts` | 我的合约，按起始日倒序；不含 archived |
| POST | `/api/contracts` | 创建合约（合约名 / 初始额度 / 周期 / 起始日 / 严格 / 目标列表） |
| GET | `/api/contracts/{id}` | 合约详情（目标、日历、额度、提交状态） |
| PATCH | `/api/contracts/{id}` | 只改合约名 |
| POST | `/api/contracts/{id}/goals` | 加目标，明日起生效 |
| PATCH | `/api/contracts/{id}/goals/{key}` | 改名即时生效，改额度明日起生效 |
| DELETE | `/api/contracts/{id}/goals/{key}` | 删目标，明日起生效 |
| POST | `/api/contracts/{id}/checkins` | 批量勾选今天的目标 `{goalKeys:[...]}` |
| DELETE | `/api/contracts/{id}/checkins/{key}` | 撤销今天某个目标的打卡 |
| POST | `/api/contracts/{id}/strict` | 开启 / 退出严格模式 |
| POST | `/api/contracts/{id}/extension` | 使用一次延期，截止日 = 当天 + 7 |
| POST | `/api/contracts/{id}/settlement` | 提交日总额并结算 |
| GET | `/api/contracts/{id}/settlement` | 读取最近结算 |
| POST | `/api/contracts/{id}/supervisor` | 生成或复用免登录监督链接 |
| GET | `/api/contracts/{id}/shares` | 好友及分享状态，仅所有者 |
| POST | `/api/contracts/{id}/shares` | 分享给某个好友 |
| DELETE | `/api/contracts/{id}/shares/{userId}` | 撤销分享 |
| GET | `/api/supervised` | 我监督的合约列表 |
| GET | `/api/supervised/{id}` | 监督详情，只读 |
| GET | `/api/share/{token}` | 免登录只读视图，无身份 |

旧的 `POST /api/contracts/{id}/checkin` 已删除，改成上面的 `checkins`。

## 七、代码地图

### server/

| 文件 | 职责 |
| --- | --- |
| `main.go` | 入口、通用响应与时间工具 |
| `db.go` | `dsn()` / `initDB()` / `migrate()`，含多目标数据结构迁移 |
| `quota.go` | `goalVersion`、`computeStats()`、按天重建额度、月度占用 |
| `budget.go` | 月预算、按自然月校验、调低预算的下限 |
| `contract_view.go` | 合约视图组装：目标今天/明天状态、日历、额度汇总 |
| `contracts.go` | 合约创建 / 列表 / 详情、目标输入校验、周期重叠校验 |
| `checkins.go` | 逐目标打卡与撤销（只允许今天） |
| `settlement.go` | 合约级对账与最近结算读取 |
| `routes.go` | 路由注册表 |
| `contract_rules.go` | 改合约名、目标增删改、严格模式、延期 |
| `shares.go` | 免登录监督链接、合约分享、我监督的与只读视图 |
| `notifications.go` | 站内通知、规则变更文案 |
| `milestones.go` | 提交状态推导、D+3/7/14 里程碑扫描 |
| `auth.go` / `friends.go` / `friend_invites.go` | 账号、好友、邀请 |
| `schema.sql` | `users` / `contracts` / `contract_goals` / `checkins` 等 |
| `quota_test.go` | 目标版本与额度重建的单元测试 |
| `milestones_test.go` / `auth_test.go` | 提交状态与账号校验单测 |

### web/src/

| 文件 | 职责 |
| --- | --- |
| `api.ts` | 类型与请求封装 |
| `lib/state.ts` | 提交状态文案、提示与颜色 |
| `lib/bill.ts` | 微信账单解析、分类、日总额聚合 |
| `App.vue` | 四个标签；当前合约 + 历史合约；预算卡 |
| `components/BudgetCard.vue` | 每月可花 / 本月已占用 / 剩余 |
| `components/BudgetModal.vue` | 设置月预算 |
| `components/ContractForm.vue` | 合约名 + 目标列表 + 初始额度 + 逐月占用预览 |
| `components/ContractDetail.vue` | 今日目标清单、额度、统计、日历、对账、分享 |
| `components/EditContractModal.vue` | 改合约名、目标增删改 |
| `components/SettlementPanel.vue` | 上传 → 复核剔除 → 对账结果 → 惩罚卡片 |
| `components/SuperviseView.vue` | 监督只读页，展示目标与金额口径完成率 |
| `components/SupervisedList.vue` | 我监督的合约列表 |
| `components/FriendsView.vue` / `FriendInviteView.vue` | 好友与邀请 |
| `components/SharePanel.vue` | 合约分享 |

## 八、已知问题

- **31 天的月份会多发出约 3%**：日均口径按 `M ÷ 30` 校验，31 天的月份实际可解锁 31 天。
- **通知没有聚合**：严格模式下每次增删改目标都是一条推送，同一天多次改动会刷屏。后续按好友 / 按天合并。
- **次日生效**：新增、改额度、删除都从明天起生效。合约视图会同时返回今天与明天的状态
  （`activeToday` / `pendingFrom` / `pendingQuota` / `endsToday`），详情页有「明天起生效」区块，
  编辑弹窗也按待生效额度展示；但用户第一次遇到仍可能困惑。
- **周期结束后规则冻结**：过了周期最后一天就不能再增删目标，只能对账。
- **已结算合约仍可再次提交对账**：`handleSettlement` 没有拒绝 settled 状态。
- **历史合约只读**：点开能看到目标与日历，但没有单独的归档页。
- **旧的多合约数据被归档**：迁移时同一用户相互重叠的活跃合约只保留最新一个，其余 `status='archived'` 且不在列表显示。老测试账号可能因此少几个合约。
- **旧合约的合约名与目标名相同**：迁移时 `title` 同时写成合约名与唯一目标名，需要手动改。
- 通知不是实时推送：只有打开应用或进入通知标签才能看到
- 通知标签打开即全部标记已读，没有逐条已读；列表只取最近 50 条
- 里程碑由启动时与定时扫描触发（`MILESTONE_INTERVAL` 默认 `5m`），停机期间的通知会延迟到下次扫描
- `contract_events` 只用于去重与记录，没有事件时间线 UI
- 严格模式下新增监督者会同时收到分享通知和「加入监督者」的规则变更通知，可能重复
- 账单解析只支持微信 xlsx，支付宝与 CSV 未做
- 剔除类别靠关键词匹配，边界情况（药品网购）可能误判
- 部署时 `/s/*` 与 `/f/*` 都需要 SPA fallback 到 `index.html`
- 打卡日期由服务端取今天，前端不传日期，不要改

## 九、金额约定

**全链路整数「分」**，只在展示时除以 100。

| 位置 | 约定 |
| --- | --- |
| MySQL | `BIGINT`，单位分 |
| Go | `int64`，单位分 |
| JSON | 整数分，例如 `unlocked: 77667` 表示 776.67 元 |
| 前端 | 请求时 `元 × 100`，展示时用 `web/src/lib/money.ts` 的 `yuan()` |

## 十、建议的下一步

1. 通知聚合：同一好友 / 同一自然日的规则变更合并成一条
2. 生产部署（Go 单二进制 + nginx 反代 + `/s/*`、`/f/*` SPA fallback）
3. 人工走查账单上传与对账（打卡与建合约已在浏览器验证）
4. 视产品节奏补手动记账与冷静期倒计时
