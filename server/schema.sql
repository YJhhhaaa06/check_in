-- 金额字段单位统一为「分」，整数存储。

-- 用户
CREATE TABLE IF NOT EXISTS users (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  owner_key     CHAR(36)        NOT NULL COMMENT '客户端 cookie 中的身份标识',
  account       VARCHAR(128)    NULL COMMENT '邮箱格式的应用内账号，仅用于登录与好友查找',
  password_hash VARCHAR(255)    NOT NULL DEFAULT '',
  name          VARCHAR(64)     NOT NULL DEFAULT '',
  monthly_budget BIGINT         NOT NULL DEFAULT 0 COMMENT '用户月度总预算，单位分；0 表示未设置',
  created_at    DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_owner_key (owner_key),
  UNIQUE KEY uk_account (account)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 登录会话，过期时间统一按 UTC 存取
CREATE TABLE IF NOT EXISTS sessions (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id    BIGINT UNSIGNED NOT NULL,
  token_hash CHAR(64)        NOT NULL COMMENT '会话 token 的 SHA-256 十六进制',
  expires_at DATETIME        NOT NULL COMMENT 'UTC 时间',
  created_at DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_token_hash (token_hash),
  KEY idx_user (user_id),
  KEY idx_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 好友申请，pending / accepted / declined
CREATE TABLE IF NOT EXISTS friend_requests (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  from_user_id BIGINT UNSIGNED NOT NULL,
  to_user_id   BIGINT UNSIGNED NOT NULL,
  status       VARCHAR(16)     NOT NULL DEFAULT 'pending' COMMENT 'pending/accepted/declined',
  created_at   DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  responded_at DATETIME        NULL,
  PRIMARY KEY (id),
  KEY idx_to_status (to_user_id, status),
  KEY idx_from_status (from_user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 好友关系，双向各存一行，方便「我的好友」直接查询
CREATE TABLE IF NOT EXISTS friendships (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id    BIGINT UNSIGNED NOT NULL,
  friend_id  BIGINT UNSIGNED NOT NULL,
  created_at DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_pair (user_id, friend_id),
  KEY idx_friend (friend_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 好友邀请链接，一次性，7 天有效
CREATE TABLE IF NOT EXISTS friend_invites (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  from_user_id BIGINT UNSIGNED NOT NULL,
  token        CHAR(36)        NOT NULL,
  accepted_by  BIGINT UNSIGNED NULL,
  accepted_at  DATETIME        NULL,
  expires_at   DATETIME        NOT NULL COMMENT 'UTC 时间',
  created_at   DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_token (token),
  KEY idx_from (from_user_id),
  KEY idx_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 合约
CREATE TABLE IF NOT EXISTS contracts (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id        BIGINT UNSIGNED NOT NULL,
  title          VARCHAR(128)    NOT NULL COMMENT '目标名，如「戒外卖」',
  monthly_budget BIGINT          NOT NULL COMMENT '月度预算 B，单位分',
  period_days    INT             NOT NULL COMMENT '周期天数 N',
  start_date     DATE            NOT NULL COMMENT '周期起始日',
  initial_quota  BIGINT          NOT NULL COMMENT '初始额度 I，单位分，预支自 B',
  daily_unlock   BIGINT          NOT NULL COMMENT '每日解锁 U，单位分',
  status         VARCHAR(16)     NOT NULL DEFAULT 'active' COMMENT 'active/settled/abandoned',
  strict             TINYINT(1)  NOT NULL DEFAULT 0 COMMENT '1=严格模式，规则变更会通知监督者',
  extended_due_date  DATE        NULL COMMENT '一次延期后的提交截止日',
  created_at     DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_status (user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 合约事件：里程碑去重 + 严格模式规则变更
CREATE TABLE IF NOT EXISTS contract_events (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  type        VARCHAR(32)     NOT NULL COMMENT 'due/overdue/missing/defaulted/rule_changed/strict_exit/extension_used',
  dedupe_key  VARCHAR(64)     NULL COMMENT '里程碑去重键；规则变更留空可多条',
  detail      VARCHAR(512)    NOT NULL DEFAULT '',
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_dedupe (contract_id, dedupe_key),
  KEY idx_contract (contract_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 合约分享给好友，只读监督
CREATE TABLE IF NOT EXISTS contract_shares (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  user_id     BIGINT UNSIGNED NOT NULL COMMENT '被分享的好友',
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_user (contract_id, user_id),
  KEY idx_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 打卡
CREATE TABLE IF NOT EXISTS checkins (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id  BIGINT UNSIGNED NOT NULL,
  checkin_date DATE            NOT NULL,
  created_at   DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_date (contract_id, checkin_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 结算
CREATE TABLE IF NOT EXISTS settlements (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id     BIGINT UNSIGNED NOT NULL,
  total_spent     BIGINT          NOT NULL COMMENT '账单实际支出，单位分',
  unlocked_quota  BIGINT          NOT NULL COMMENT '已解锁额度，单位分',
  completion_rate INT             NOT NULL COMMENT '完成率百分比，0-100',
  verdict         VARCHAR(24)     NOT NULL COMMENT 'pass/overspend/low_completion/both',
  created_at      DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract (contract_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 监督者分享链接
CREATE TABLE IF NOT EXISTS supervisors (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  token       CHAR(36)        NOT NULL,
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_token (token),
  KEY idx_contract (contract_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 站内通知
CREATE TABLE IF NOT EXISTS notifications (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id     BIGINT UNSIGNED NOT NULL COMMENT '接收者',
  type        VARCHAR(32)     NOT NULL COMMENT 'friend_request/friend_accepted/contract_shared/contract_settled',
  actor_id    BIGINT UNSIGNED NOT NULL COMMENT '触发者',
  contract_id BIGINT UNSIGNED NULL,
  body        VARCHAR(512)    NOT NULL COMMENT '生成时的文案快照',
  read_at     DATETIME        NULL,
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_read (user_id, read_at),
  KEY idx_user_id (user_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
