# 运行与运维

> 只记录「怎么跑起来」与「环境事实」。产品定义见 [prd/01-product.md](prd/01-product.md)，接口见 [api.md](api.md)，后端包结构见 [architecture.md](architecture.md)。

## 启动

```powershell
# MySQL（复用已有容器，不要新建）
docker start mysql8.4

# 后端（首次运行：从模板生成本地配置并填写 MySQL 连接信息，.env 不入库）
Copy-Item server/.env.example server/.env
cd server
go build -o bin/checkin-server.exe ./cmd/server
.\bin\checkin-server.exe

# 前端（另开终端）
cd web
npm run dev
```

- 开发时也可直接 `cd server && go run ./cmd/server`。
- 测试：`cd server && go test ./...`（各领域包测试随包放置）。

- 用户界面：http://localhost:5173
- 监督者页面：http://localhost:5173/s/{token}
- 后端健康检查：http://localhost:8080/api/health

后台跑服务时注意：shell 退出会回收子进程，必须用后台任务方式启动。

## 环境事实

| 项 | 值 |
| --- | --- |
| MySQL 地址 | `server/.env` 的 `DB_ADDR`（本机容器端口是 3307，**不是 3306**，3306 被 Windows 本地 MySQL 占用） |
| MySQL 账号 | `server/.env` 的 `DB_USER` / `DB_PASS`（模板见 `server/.env.example`） |
| 容器名 | `mysql8.4` |
| 库名 | `server/.env` 的 `DB_NAME`（不存在时自动创建） |
| 后端端口 | `8080`（可用 `PORT` 环境变量覆盖） |
| 前端端口 | `5173`（可用 `DEV_PORT` 覆盖），proxy `/api` → `API_PROXY_TARGET`（默认 `http://localhost:8080`） |
| Go 模块名 | `checkin` |
| Go 版本 | 1.27.3 |
| 里程碑扫描 | `MILESTONE_INTERVAL`，默认 `5m`；启动时先扫一次，测试状态机时可用 `2s` |
| 互相监督扫描 | `MUTUAL_INTERVAL`，默认 `5m`；启动时先扫一次，处理超时失效、D+2 提醒与关系自动结束 |
| 承诺图片目录 | `UPLOAD_DIR`，默认 `data/uploads`（相对后端工作目录），已在 `.gitignore` 里 |

后端启动时自动加载工作目录（`server/`）下的 `.env`，进程环境变量优先于 `.env`；`DB_USER` / `DB_PASS` / `DB_ADDR` / `DB_NAME` 必填，缺失时启动报错。全部可配置项见 `server/.env.example` 与 `web/.env.example`。

## 启动时迁移

`initDB()` 在启动时自动执行迁移，不需要手动跑 SQL。已验证的行为（2026-11-29）：

| 项 | 行为 |
| --- | --- |
| 旧合约补目标版本 | 每个旧 `contracts` 行在 `contract_goals` 生成一条，额度取旧 `daily_unlock` |
| 旧打卡回填 | `goal_key` 与 `quota` 按所属合约的单目标补齐 |
| 唯一键重建 | 删 `uk_contract_date`，建 `uk_contract_goal_date` |
| 旧列删除 | `contracts.monthly_budget`、`contracts.daily_unlock` 已删除 |
| 多合约历史 | 相互重叠的活跃合约只保留最新的一个，其余置为 `archived`（不在列表显示） |
| 月预算回填 | 从未设置过月预算的用户，按现有合约的月度占用峰值回填 |
| 消息会话补列 | `notifications` 增加 `severity` / `rule_kind` / `day` / `pledge_version`，`body` 扩成 TEXT；首次加 `severity` 时按类型回填一次（历史对账结果无法还原，一律 info）；上一版按天合并留下的 `group_key` / `item_count` / `counts` / `last_detail` 会被删除 |
| 承诺资料 | 新建 `contract_pledges`，每次修改追加一版；图片落在 `UPLOAD_DIR` |
| 好友与私聊表 | 新建 `friend_remarks` / `chat_conversations` / `chat_members` / `chat_messages`；只新增表，无旧数据回填 |
| 互相监督表与打卡审批列 | 新建 `mutual_supervisions`；`checkins` 增加 `status`（默认 `approved`）、`approver_id`、`submitted_at`、`decided_at`、`decided_by`、`resubmit_count`、`reminder_sent_at` 与 `idx_approver_status`；旧打卡默认视为 `approved` |

## 部署（未完成）

- 目标形态：Go 单二进制 + nginx 反代；前端产物尚未 embed 进二进制（目前只 embed 了 `server/internal/platform/schema.sql`）。
- nginx 需要为 `/s/*` 与 `/f/*` 配置 SPA fallback 到 `index.html`，否则刷新监督页 / 邀请页会 404。
- 私聊 SSE 走 `/api/events`：nginx 必须关闭缓冲并放长读超时，否则事件会被缓冲或空闲断开；开发环境 Vite proxy 已实测可透传 SSE。

```nginx
location /api/events {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    proxy_read_timeout 3600s;
    add_header X-Accel-Buffering no;
}
```

- SSE hub 为**单实例进程内内存**实现：仅支持单个 Go 进程，多实例部署时事件不会跨实例广播；心跳 20 秒同时重新校验登录态，退出或改密后旧连接会在下一次心跳断开；慢连接缓冲满会被服务端关闭，由前端自动重连并补拉。

## 本地工具链

| 工具 | 状态 |
| --- | --- |
| Go | 1.27.3 |
| Node | 24.15.0 |
| npm | 11.12.1 |
| Docker | 29.9.2（MySQL 走容器） |
| Git | 2.55.0 |
| MySQL CLI | 不需要，用 `docker exec` 进容器 |
| pnpm | 不需要，用 npm |
