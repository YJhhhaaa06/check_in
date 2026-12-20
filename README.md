# check_in

> 你的自律，是你消费的许可证。

把自律行为变成可兑换的消费资格：默认额度为零，逐日打卡解锁；平时用手记对比额度和支出，月末用真实账单对账。追不回时，可以选择主动认输。
一个合约装多个目标，朋友订阅合约、只读监督。

- 后端：Go 1.27 + `net/http` + MySQL
- 前端：Vite + Vue 3 + TypeScript；账单在浏览器本地解析，明细不上传

## 快速开始

```powershell
# MySQL（复用已有容器）
docker start mysql8.4

# 后端
cd server
go run ./cmd/server

# 前端（另开终端）
cd web
npm install
npm run dev
```

打开 http://localhost:5173。数据库地址、端口、环境变量与启动时迁移见 [.docs/ops.md](.docs/ops.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [.docs/handoff.md](.docs/handoff.md) | 当前状态、最近改动、未验证项、下一步 |
| [.docs/architecture.md](.docs/architecture.md) | 数据模型、额度模型、代码组织与包结构 |
| [.docs/prd/01-product.md](.docs/prd/01-product.md) | 产品定义：是什么、为什么 |
| [.docs/prd/02-decisions.md](.docs/prd/02-decisions.md) | 决策日志：选了什么、放弃了什么 |
| [.docs/prd/03-mvp.md](.docs/prd/03-mvp.md) | 历史规划（已冻结） |
| [.docs/api.md](.docs/api.md) | 接口清单与请求体约定 |
| [.docs/mutual-supervision.md](.docs/mutual-supervision.md) | 互相监督：审批状态机、额度/对账联动与通知 |
| [.docs/ops.md](.docs/ops.md) | 环境事实、启动、迁移、部署 |

## 目录

- `server/`：Go 后端（Go 单模块 `checkin`）
  - `cmd/server/`：进程入口与路由注册表
  - `internal/platform/`：数据库连接与启动迁移、通用响应 / 时间 / 限流工具
  - `internal/{auth,profile,notify,quota,chat,social,mutual,contract}/`：按领域拆分的业务包
- `web/`：Vue 前端
- `.docs/`：产品、决策、接口、运维与会话交接文档

后端包职责与依赖关系见 [.docs/architecture.md](.docs/architecture.md)。
