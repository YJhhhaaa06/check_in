# 交接文档

> 最后更新 2026-11-28。MVP 六件事、账号、好友、合约分享、站内通知、严格模式、提交状态机与好友邀请链接已完成，接口级与浏览器验证通过。

## 一、当前状态

| 编号 | 模块 | 状态 |
| --- | --- | --- |
| MVP-1 | 设合约（预算 / 周期 / 起始日） | 完成 |
| MVP-2 | 每日打卡，不能补卡 | 完成 |
| MVP-3 | 额度进度与断签累计损失 | 完成 |
| MVP-4 | 账单上传与 xlsx 解析 | 完成 |
| MVP-5 | 对账与两类违约判定 | 完成 |
| MVP-6 | 监督者只读页 + 惩罚卡片 | 完成 |
| AUTH-1 | 邮箱格式账号、会话登录、游客数据继承 | 完成 |
| FRIEND-1 | 好友申请、接受 / 拒绝、好友列表、解除 | 完成 |
| FRIEND-2 | 一次性好友邀请链接与接受页 | 完成 |
| SHARE-1 | 合约分享给好友、我监督的、只读详情 | 完成 |
| NOTIFY-1 | 站内通知、未读徽标、好友 / 分享 / 对账事件 | 完成 |
| STRICT-1 | 严格模式、规则编辑、退出与监督者清单变更通知 | 完成 |
| STATE-1 | 提交状态机、一次延期、D+3/7/14 里程碑通知 | 完成 |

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

## 三·五、本期关键决策（2026-11-28）

| 决策 | 内容 | 放弃了什么 / 代价 |
| --- | --- | --- |
| 账号形态 | 邮箱格式的登录名，只校验格式与唯一性，不验证真实可达，不发邮件 | 无法证明归属，可能被抢注；忘记密码无法找回 |
| 登录实现 | HttpOnly session cookie，服务端 `sessions` 表可撤销 | 不用 JWT；以后做小程序 / 原生 App 再补 |
| 通知通道 | 只做站内通知 + 未读徽标，事件：好友申请 / 接受、被分享、对账结果 | 监督者不打开应用就看不到，及时性弱；不做邮件与真实推送 |
| 社交模型 | 全局好友 + 合约分享；好友通过账号精确查找或一次性邀请链接，合约由所有者显式分享 | 邀请链接一次性、7 天有效；新增好友仍需对方接受 |
| 严格模式 | 可改目标与预算；周期与起始日不可改；规则变更、退出、监督者清单变更都会通知监督者 | 修改预算会按新预算重算额度；规则编辑范围有限 |
| 提交状态机 | 由提交截止日推导待对账 / 逾期 / 未提交 / 未提交违约；一次延期 7 天，仅 D+0..D+6 可用 | 延期只延后提交，不延后合约周期；里程碑由定时扫描触发 |

账号不发送任何邮件，注册页已提示「忘记密码无法找回」。登录后可改密码，改密码会让其他设备退出。

## 四、已验证的结果

### 账单解析（真实微信账单，2026-10-27 至 2026-11-27）

| 项 | 解析结果 | 账单自带汇总 |
| --- | --- | --- |
| 交易条数 | 121 | 121 |
| 支出 | 3056.47 元 / 113 笔 | 3056.47 元 / 113 笔 |
| 收入 | 2958.93 元 / 8 笔 | 2958.93 元 / 8 笔 |

自动分类结果：医疗 4 笔、固定支出 2 笔、垫付 1 笔。日总额加总 = 3056.47。

### 对账（B=3000，N=32，模拟打卡 10 天）

| 场景 | 结果 |
| --- | --- |
| 初始额度 | 656.25 |
| 每日解锁 | 73.24 |
| 10 天后解锁 | 1388.65 |
| 支出 600 | `low_completion`（完成率 31.25%） |
| 支出 3000 | `both`，超支 1611.35 |
| 重复提交 | UPSERT 正确，不产生重复行 |

### 监督者

- token 复用：同一合约重复生成返回同一 token
- 无 cookie 可访问：返回标题、状态、判定、32 格日历（10 已打卡 / 22 错过）
- 无效 token 返回 404「链接无效」

### 账号与会话（2026-11-28）

| 场景 | 结果 |
| --- | --- |
| 注册 | 201，返回 `authenticated:true`，设置 `ck_session` |
| 游客数据继承 | 游客先建合约 → 注册 → 该合约仍可见 |
| 旧 guest key | 注册后不能再用旧 `ck_uid` 访问已绑定账号的数据 |
| 重复账号 | `TEST1@example.com` 与 `test1@example.com` 视为同一账号，409 |
| 非法账号 / 短密码 | 400 |
| 登录 | 正常 200，错误密码 401；10 次失败后 429 |
| 登出 | 200，`me` 返回未登录 |
| 改密码 | 200，旧密码立即失效，当前会话换新，其他设备退出 |
| 未登录改密码 | 401 |
| 浏览器 | 注册后弹窗关闭、顶部显示账号、游客提示消失；登录态头部布局正常 |

本地库因整数改造前的 `DECIMAL` 表不兼容，已 `DROP DATABASE checkin` 重建；当前是全新测试数据。

### 好友与合约分享（2026-11-28）

| 场景 | 结果 |
| --- | --- |
| 好友申请 | 发送 201、重复 409、自己 400、不存在的账号 404 |
| 接受 / 拒绝 | 只能由接收人操作；接受后双向好友，拒绝后待处理清空 |
| 好友列表 | 双向可见；解除后双方列表同步移除 |
| 分享权限 | 只有所有者能分享；只能分享给好友，非好友 400 |
| 监督列表 | 被分享者只看到被分享的合约，带分享者账号 |
| 监督详情 | 只读，含标题、日历、对账字段；未分享者 404 |
| 撤销 | 撤销后监督列表与详情立即失效 |
| 解除好友 | 自动撤销双方之间的合约分享 |
| 匿名链接 | 原 `/api/share/{token}` 正常，且不返回分享者账号 |
| 游客 / 未登录 | 好友与分享接口 401 |

接口级：好友 37 项断言、分享 47 项断言全部通过。浏览器：Alice 的合约页显示 Bob「已分享」；Bob 在「我监督的」中打开只读详情并看到分享者与返回按钮。

当前测试账号（密码均为 `password123`）：`alice1128145406@example.com`、`bob1128145406@example.com`；Alice 的合约「监督测试-1128145406」已分享给 Bob。

### 站内通知（2026-11-28）

| 场景 | 结果 |
| --- | --- |
| 好友申请 | 接收者收到 `friend_request`，包含发送者账号 |
| 接受申请 | 申请者收到 `friend_accepted`，包含接受者账号 |
| 分享合约 | 被分享者收到 `contract_shared`，包含合约名；重复分享不重复通知 |
| 对账结果 | 所有监督者收到 `contract_settled`，包含判定与支出；相同结果不重复，金额或判定变化再通知 |
| 已读 | 标记后未读数清零，重复标记幂等；不同用户未读数互不影响 |
| 时间 | `createdAt` 为 Unix 时间戳，与当前时间偏差小于 10 分钟 |
| 权限 | 游客 / 未登录读取或标记已读 401 |

接口级 52 项断言全部通过。浏览器：Bob 的「通知」标签显示未读数 1，打开后看到「通知演示-151601」的分享通知并进入只读详情。

通知测试账号（密码均为 `password123`）：`na151601@example.com`（Alice）、`nb151601@example.com`（Bob）、`nc151601@example.com`（Carol）。Bob 的通知已在浏览器中标记已读；Carol 仍有未读，可用于查看徽标。

### 严格模式与提交状态机（2026-11-28）

| 场景 | 结果 |
| --- | --- |
| 编辑规则 | 预算 3000 → 4000 成功；严格模式下监督者收到 `contract_rule_changed`；无变化不重复 |
| 严格开关 | 退出 / 重新开启均通知监督者；被移除的监督者收不到移除通知 |
| 监督者清单 | 严格模式下分享 / 移除监督者会产生规则变更通知 |
| 延期 | D+1 可用，截止日 = 当天 + 7；重复延期 409；D+9 拒绝；未到期拒绝 |
| 状态边界 | active / due / overdue / missing / defaulted / settled 与单元测试一致 |
| 里程碑 | due / overdue 只通知所有者；missing / defaulted 通知所有者 + 监督者；重复扫描不重复 |
| 权限 | 非所有者修改 / 切换严格模式 / 延期均 404 |
| 浏览器 | 所有者看到严格徽标、编辑弹窗、退出按钮；监督者列表显示各状态，打开未提交详情；点击到期通知切到对应合约 |

接口级 67 项断言 + `submissionState` 单测全部通过。

严格模式测试账号（密码均为 `password123`）：`sa152718@example.com`（所有者）、`sb152718@example.com`（监督者）。所有者最新合约为「严格演示-152718」；监督者可见「到期-152718」「未提交-152718」「违约-152718」等状态。

### 好友邀请链接（2026-11-28）

| 场景 | 结果 |
| --- | --- |
| 生成 | 首次 201，重复生成复用同一条有效链接；有效期 7 天 |
| 公开预览 | 未登录可读取邀请人账号与有效期 |
| 接受 | 登录后接受 200，双向好友；邀请人收到 `friend_accepted` 通知 |
| 一次性 | 接受后读取 / 再次接受均 404 |
| 已是好友 | 409，不消耗新链接 |
| 自己的邀请 | 400 |
| 过期 | 手动置为过期后读取 / 接受均 404 |
| 待处理申请 | 通过邀请接受后，双方之间的 pending 申请自动清空 |
| 权限 | 游客 / 未登录不能生成或接受邀请 |
| 浏览器 | 邀请人在「好友」页生成 `/f/{token}`；被邀请人打开链接、接受后出现在好友列表 |

接口级 37 项断言全部通过。会话与邀请的有效期都改为按 UTC 字符串写入，避免与 `UTC_TIMESTAMP()` 差 8 小时。

邀请测试账号（密码均为 `password123`）：`va170440@example.com`（邀请人）、`vb170440@example.com`（被邀请人）。浏览器已消费一次邀请；要再试，登录邀请人后在「好友」页重新生成。

### 前端

- `npm run build` 通过（含 `vue-tsc` 类型检查）
- 首屏 125KB，xlsx 拆成独立 chunk（420KB，按需加载）
- Vite proxy 转发正常

**已验证**：账号注册、登录态头部、好友列表、邀请链接生成与接受、分享面板、我监督的、只读详情、通知徽标与列表、严格模式与规则编辑、提交状态与延期（browser_use）。**未验证**：合约创建、打卡、账单上传与对账的浏览器交互。

## 五、接口清单

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查，不需要身份 |
| POST | `/api/auth/register` | 注册，201；有游客 cookie 时继承游客数据 |
| POST | `/api/auth/login` | 登录，200 |
| POST | `/api/auth/logout` | 退出，删除当前会话 |
| GET | `/api/auth/me` | 当前身份；游客返回 `authenticated:false`，不创建游客 |
| POST | `/api/auth/password` | 修改密码，需登录 |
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
| GET | `/api/contracts` | 我的合约列表 |
| POST | `/api/contracts` | 创建合约 |
| GET | `/api/contracts/{id}` | 合约详情（含日历、提交状态、截止日） |
| PATCH | `/api/contracts/{id}` | 修改目标名与月度预算 |
| POST | `/api/contracts/{id}/strict` | 开启 / 退出严格模式 |
| POST | `/api/contracts/{id}/extension` | 使用一次延期，截止日 = 当天 + 7 |
| POST | `/api/contracts/{id}/checkin` | 今天打卡 |
| POST | `/api/contracts/{id}/settlement` | 提交日总额并结算 |
| GET | `/api/contracts/{id}/settlement` | 读取最近结算 |
| POST | `/api/contracts/{id}/supervisor` | 生成或复用免登录监督链接 |
| GET | `/api/contracts/{id}/shares` | 好友及分享状态，仅所有者 |
| POST | `/api/contracts/{id}/shares` | 分享给某个好友 |
| DELETE | `/api/contracts/{id}/shares/{userId}` | 撤销分享 |
| GET | `/api/supervised` | 我监督的合约列表 |
| GET | `/api/supervised/{id}` | 监督详情，只读 |
| GET | `/api/share/{token}` | 免登录只读视图，无身份 |

## 六、代码地图

### server/

| 文件 | 职责 |
| --- | --- |
| `main.go` | 入口、路由注册 |
| `db.go` | `dsn()` / `initDB()` / `migrate()`，embed 执行 `schema.sql` |
| `auth.go` | 账号校验、bcrypt、会话、游客身份、登录限流、认证接口 |
| `auth_test.go` | 账号格式与密码长度单测 |
| `quota.go` | `newQuota()` / `Unlocked()` / `Lost()`，纯函数 |
| `friends.go` | 好友申请、接受 / 拒绝、列表、解除 |
| `friend_invites.go` | 一次性好友邀请链接：生成 / 复用、公开预览、接受 |
| `shares.go` | 免登录监督链接、合约分享、我监督的与只读视图 |
| `notifications.go` | 站内通知写入、列表、已读；对账 / 规则变更通知监督者 |
| `contract_rules.go` | 编辑目标与预算、严格模式开关、一次延期 |
| `milestones.go` | 提交状态推导、D+3/7/14 里程碑扫描与通知 |
| `milestones_test.go` | `submissionState` 边界单测 |
| `handlers.go` | 合约、打卡、对账；对账变化时触发通知 |
| `schema.sql` | `users` / `sessions` / `friend_requests` / `friendships` / `friend_invites` / `contracts` / `contract_shares` / `contract_events` / `checkins` / `settlements` / `supervisors` / `notifications` |

### web/src/

| 文件 | 职责 |
| --- | --- |
| `api.ts` | 类型与请求封装 |
| `lib/bill.ts` | 微信账单解析、分类、日总额聚合 |
| `lib/state.ts` | 提交状态文案、提示与颜色 |
| `App.vue` | `/s/{token}` 与 `/f/{token}` 分流；四个标签；通知点击时区分自己的合约与他人的合约 |
| `components/AuthModal.vue` | 登录 / 注册 / 修改密码弹窗 |
| `components/FriendInviteView.vue` | 好友邀请接受页，未登录时内嵌登录 / 注册 |
| `components/FriendsView.vue` | 添加好友、邀请链接、待处理申请、好友列表 |
| `components/NotificationsView.vue` | 通知列表、未读圆点、点击跳转；所有 `contract_*` 事件可点 |
| `components/EditContractModal.vue` | 修改目标名与月度预算 |
| `components/ContractForm.vue` | 创建表单 + 额度预览 + 严格模式开关 |
| `components/ContractDetail.vue` | 额度、统计、打卡、日历、提交状态、延期、编辑规则、严格模式、对账、好友监督 |
| `components/SharePanel.vue` | 合约分享给好友 / 撤销 |
| `components/SupervisedList.vue` | 我监督的合约列表，带提交状态 |
| `components/SettlementPanel.vue` | 上传 → 复核剔除 → 对账结果 → 惩罚卡片 |
| `components/SuperviseView.vue` | 监督只读页；支持免登录 token 与登录后的合约 ID，显示状态与截止日 |

## 七、设计里已有但本期未实现

- 多目标 UI（数据层只有一个合约显示）
- 手动记账
- 冷静期倒计时
- 生产部署（Go `embed` 打包单二进制）

## 八、已知问题

- 账号只校验邮箱格式，不验证真实可达；没有找回密码，忘记只能换账号重注册
- 同一邮箱格式的账号可能被抢注；好友查找需要精确匹配并限流
- 登录已有账号不会合并当前游客的合约；只有「注册」会继承游客数据
- 好友邀请链接一次性、7 天有效；生成时复用当前有效链接，接受后需重新生成
- 邀请链接没有主动撤销接口；未使用时会自然过期
- 通知不是实时推送：只有打开应用或进入通知标签才能看到
- 通知标签打开即全部标记已读，没有逐条已读；列表只取最近 50 条
- 编辑规则只支持目标名与月度预算；周期、起始日不可改
- 延期只延后提交截止日，不延后合约周期；仅 D+0..D+6 可用一次
- 里程碑由启动时与定时扫描触发（`MILESTONE_INTERVAL` 默认 `5m`），停机期间的通知会延迟到下次扫描
- `contract_events` 只用于去重与记录，没有事件时间线 UI
- 严格模式下新增监督者会同时收到分享通知和「加入监督者」的规则变更通知，可能重复
- `App.vue` 只显示 `contracts[0]`，多合约无法切换
- 账单解析只支持微信 xlsx，支付宝与 CSV 未做
- 剔除类别靠关键词匹配，边界情况（药品网购）可能误判
- 部署时 `/s/*` 与 `/f/*` 都需要 SPA fallback 到 `index.html`
- 打卡日期由服务端取今天，前端不传日期，不要改

## 八点五、金额约定

**全链路整数「分」**，只在展示时除以 100。

| 位置 | 约定 |
| --- | --- |
| MySQL | `BIGINT`，单位分 |
| Go | `int64`，单位分 |
| JSON | 整数分，例如 `unlocked: 77667` 表示 776.67 元 |
| 前端 | 请求时 `元 × 100`，展示时用 `web/src/lib/money.ts` 的 `yuan()` |

改动前建的表是 `DECIMAL`，与新代码不兼容，升级时需要重建库：

```powershell
docker exec mysql8.4 mysql -uroot -pROOT123 -e "DROP DATABASE checkin;"
# 重启后端会自动建新表
```

## 九、建议的下一步

1. 多合约 UI 与跨合约总预算约束
2. 生产部署（Go 单二进制 + nginx 反代 + `/s/*`、`/f/*` SPA fallback）
3. 人工走查合约创建、打卡、账单上传与对账（账号、好友、邀请、分享、通知、严格模式已在浏览器验证）
