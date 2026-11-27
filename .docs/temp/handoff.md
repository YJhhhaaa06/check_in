# 交接文档

> 最后更新 2026-11-28。MVP 六件事已全部完成，接口级验证通过。

## 一、当前状态

| 编号 | 模块 | 状态 |
| --- | --- | --- |
| MVP-1 | 设合约（预算 / 周期 / 起始日） | 完成 |
| MVP-2 | 每日打卡，不能补卡 | 完成 |
| MVP-3 | 额度进度与断签累计损失 | 完成 |
| MVP-4 | 账单上传与 xlsx 解析 | 完成 |
| MVP-5 | 对账与两类违约判定 | 完成 |
| MVP-6 | 监督者只读页 + 惩罚卡片 | 完成 |

## 二、启动方式

```powershell
# MySQL（复用已有容器，不要新建）
docker start mysql8.4

# 后端
cd d:\dev\projects\check_in\server
go build -o bin/checkin-server.exe .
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

后端连接参数均可用环境变量覆盖：`DB_USER` / `DB_PASS` / `DB_ADDR` / `DB_NAME` / `PORT`。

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

### 前端

- `npm run build` 通过（含 `vue-tsc` 类型检查）
- 首屏 89KB，xlsx 拆成独立 chunk（420KB，按需加载）
- Vite proxy 转发正常

**未验证**：浏览器内的实际渲染与交互。本地浏览器自动化环境与宿主机 localhost 隔离，无法连通，需要人工打开确认。

## 五、接口清单

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查，不需要身份 |
| GET | `/api/contracts` | 我的合约列表 |
| POST | `/api/contracts` | 创建合约 |
| GET | `/api/contracts/{id}` | 合约详情（含日历） |
| POST | `/api/contracts/{id}/checkin` | 今天打卡 |
| POST | `/api/contracts/{id}/settlement` | 提交日总额并结算 |
| GET | `/api/contracts/{id}/settlement` | 读取最近结算 |
| POST | `/api/contracts/{id}/supervisor` | 生成或复用监督链接 |
| GET | `/api/share/{token}` | 监督者只读视图，无身份 |

## 六、代码地图

### server/

| 文件 | 职责 |
| --- | --- |
| `main.go` | 入口、路由注册 |
| `db.go` | `dsn()` / `initDB()`，embed 执行 `schema.sql` |
| `quota.go` | `newQuota()` / `Unlocked()` / `Lost()`，纯函数 |
| `handlers.go` | 身份中间件、合约、打卡、对账、监督者 |
| `schema.sql` | `users` / `contracts` / `checkins` / `settlements` / `supervisors` |

### web/src/

| 文件 | 职责 |
| --- | --- |
| `api.ts` | 类型与请求封装 |
| `lib/bill.ts` | 微信账单解析、分类、日总额聚合 |
| `App.vue` | `/s/{token}` 分流，否则走主流程 |
| `components/ContractForm.vue` | 创建表单 + 额度预览 |
| `components/ContractDetail.vue` | 额度、统计、打卡、日历、对账入口、邀请监督者 |
| `components/SettlementPanel.vue` | 上传 → 复核剔除 → 对账结果 → 惩罚卡片 |
| `components/SuperviseView.vue` | 监督者只读页 |

## 七、设计里已有但本期未实现

- 严格模式（修改规则会被推送、和平退出）
- 未提交状态机（D+3 / D+7 / D+14）与一次延期权
- 多目标 UI（数据层只有一个合约显示）
- 手动记账
- 冷静期倒计时
- 真实推送（现在只有可复制的文案）
- 生产部署（Go `embed` 打包单二进制）

## 八、已知问题

- `App.vue` 只显示 `contracts[0]`，多合约无法切换
- 账单解析只支持微信 xlsx，支付宝与 CSV 未做
- 剔除类别靠关键词匹配，边界情况（药品网购）可能误判
- 部署时 `/s/*` 需要 SPA fallback 到 `index.html`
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

1. 人工打开浏览器走一遍完整流程，确认视觉与交互
2. 部署到 Linux 服务器（Go 单二进制 + nginx 反代 + SPA fallback）
3. 补严格模式与未提交状态机
4. 接入真实推送（邮件或站内信）
