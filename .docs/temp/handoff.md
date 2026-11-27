# 交接文档

> 写于 2026-11-27。MVP 完成 3/6，剩余部分从此处继续。

## 一、当前状态

### 已完成且验证通过

| 模块 | 状态 |
| --- | --- |
| Go 后端骨架 | MySQL 连接、自动建库建表、health |
| 身份 | cookie `ck_uid` 自动创建用户，无需登录 |
| 合约 | 创建 / 列表 / 详情，额度按公式计算 |
| 打卡 | 只能打今天，重复打卡返回 409 |
| 前端骨架 | Vite + Vue 3 + TS + Tailwind，移动优先 |
| 创建页 | 表单 + 额度实时预览 |
| 详情页 | 额度大字、进度条、三项统计、打卡按钮、日历网格 |

### 未完成

| 编号 | 模块 |
| --- | --- |
| MVP-4 | 账单上传与 CSV 解析 |
| MVP-5 | 对账页与违约判定 |
| MVP-6 | 监督者只读页 + 惩罚卡片 |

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

访问 http://localhost:5173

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

后端所有连接参数都可用环境变量覆盖：`DB_USER` / `DB_PASS` / `DB_ADDR` / `DB_NAME` / `PORT`。

## 四、已验证的事实

- 创建合约 `B=3000, N=30` → `I=700`，`U=76.67`
- 打卡一次 → `unlocked` 从 `700` 变为 `776.67`
- 同一天重复打卡 → HTTP 409，`{"error":"今天已经打过卡了"}`
- `npm run build` 通过（含 `vue-tsc` 类型检查）
- Vite proxy 转发 `/api/health` 正常

## 五、代码地图

### server/

| 文件 | 职责 |
| --- | --- |
| `main.go` | 入口、路由注册、`writeJSON` / `envOr` 工具 |
| `db.go` | `dsn()`、`initDB()`，用 `embed` 执行 `schema.sql` |
| `quota.go` | `newQuota()` / `Unlocked()` / `Lost()`，纯函数 |
| `handlers.go` | 身份中间件 `withUser`、`loadContractView`、合约与打卡接口 |
| `schema.sql` | `users` / `contracts` / `checkins` / `settlements` 四张表 |

### web/src/

| 文件 | 职责 |
| --- | --- |
| `api.ts` | `Contract` / `DayCell` 类型、`request()`、`api` 对象 |
| `App.vue` | 加载合约列表，无合约显示表单，有则显示详情 |
| `components/ContractForm.vue` | 创建表单 + 额度实时预览 |
| `components/ContractDetail.vue` | 额度进度、统计、打卡、日历网格 |

## 六、下一步

### MVP-4 账单解析（纯前端，不接后端）

新建 `web/src/lib/csv.ts`，输出 `{ date, amount, merchant, direction }[]`。

必须处理的三个坑：

1. **GBK 编码**：`new TextDecoder('gbk').decode(arrayBuffer)`
2. **表头偏移**：微信 CSV 前几行是说明文字，表头不在第一行
3. **收支两列**：`收/支` 是独立列，不能只看金额正负

建议先写一个本地页面/脚本用真实文件调通，再接 UI。

### MVP-5 对账

后端新增 `POST /api/contracts/{id}/settlement`，请求体 `{ "dailyTotals": number[] }`。

计算逻辑：

```
actual     = sum(dailyTotals)
unlocked   = 合约当前解锁额度
completion = checkinDays / elapsed * 100
verdict    = overspend | low_completion | both | pass
```

写入 `settlements` 表（字段已建好），并把合约 `status` 改为 `settled`。

完成率阈值建议先写死 `60`，作为常量放 `quota.go` 或新建 `rules.go`。

### MVP-6 监督者页

- 新建 `supervisors` 表：`id / contract_id / token / created_at`
- 访问路径 `/s/{token}`，只读展示日历与额度，不显示金额明细
- 惩罚卡片：违约后生成一段可复制的文本，不做真实推送

## 七、未决问题

| 问题 | 说明 |
| --- | --- |
| 产品名 | 现在用「打卡」占位 |
| 完成率阈值 | 建议 60，需上线后调 |
| 剔除类别自动识别 | 需要关键词库，如「医院」「药房」「诊所」 |
| 多合约切换 | 现在 `App.vue` 只显示 `contracts[0]` |
| 结算后状态流转 | `active → settled` 的触发时机与 UI 表现 |

## 八、已知坑

- 金额用 `float64` + `round2()`，生产环境应改成整数「分」
- 打卡日期由**服务端**取今天，不要信任前端传参
- 浏览器自动化在本地不可用（沙箱网络隔离），UI 只能人工验证
- `web/server.log`、`web/dev.log` 等已被 `.gitignore` 忽略，不要提交
