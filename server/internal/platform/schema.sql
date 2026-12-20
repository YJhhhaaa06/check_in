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

-- 合约：同一用户同一时间只能有一个周期不重叠的合约
CREATE TABLE IF NOT EXISTS contracts (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id        BIGINT UNSIGNED NOT NULL,
  title          VARCHAR(128)    NOT NULL COMMENT '合约名，如「11 月自律」',
  period_days    INT             NOT NULL COMMENT '周期天数 N',
  start_date     DATE            NOT NULL COMMENT '周期起始日',
  initial_quota  BIGINT          NOT NULL COMMENT '初始额度 I，单位分，开局预支',
  status         VARCHAR(16)     NOT NULL DEFAULT 'active' COMMENT 'active/settled/abandoned/failed/archived',
  strict             TINYINT(1)  NOT NULL DEFAULT 0 COMMENT '1=严格模式，规则变更会通知监督者',
  extended_due_date  DATE        NULL COMMENT '一次延期后的提交截止日',
  abandoned_on       DATE        NULL COMMENT '和平退出日或认输后提前退出日；非空表示合约提前结束',
  failed_on          DATE        NULL COMMENT '主动认输日；非空表示已认输',
  failed_spent       BIGINT      NULL COMMENT '认输时的手记支出，单位分',
  failed_unlocked    BIGINT      NULL COMMENT '认输时的已解锁额度，单位分',
  failed_total_quota BIGINT      NULL COMMENT '认输时的合约总额度，单位分',
  failed_ceiling     BIGINT      NULL COMMENT '认输时的最终可解锁上限，单位分',
  created_at     DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_status (user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 目标版本：同一 goal_key 的多行是同一目标的历史版本，生效区间互不重叠
CREATE TABLE IF NOT EXISTS contract_goals (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id    BIGINT UNSIGNED NOT NULL,
  goal_key       CHAR(12)        NOT NULL COMMENT '同一目标的所有版本共享',
  name           VARCHAR(64)     NOT NULL,
  daily_quota    BIGINT          NOT NULL COMMENT '每日额度，单位分',
  effective_from DATE            NOT NULL,
  effective_to   DATE            NULL COMMENT 'NULL 表示仍然有效；删除目标即写入今天',
  created_at     DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_contract_key (contract_id, goal_key),
  KEY idx_contract_from (contract_id, effective_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 合约事件：里程碑去重 + 严格模式规则变更
CREATE TABLE IF NOT EXISTS contract_events (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  type        VARCHAR(32)     NOT NULL COMMENT 'due/overdue/missing/defaulted/rule_changed/strict_on/strict_exit/abandoned/failed/exited/extension_used',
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

-- 互相监督关系：两个严格模式合约的一对一审批协议；每合约同一时间最多一个 pending/active 关系
CREATE TABLE IF NOT EXISTS mutual_supervisions (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_a_id  BIGINT UNSIGNED NOT NULL,
  contract_b_id  BIGINT UNSIGNED NOT NULL,
  user_a_id      BIGINT UNSIGNED NOT NULL,
  user_b_id      BIGINT UNSIGNED NOT NULL,
  status         VARCHAR(16)     NOT NULL DEFAULT 'pending' COMMENT 'pending/active/ended/declined/cancelled',
  invited_by     BIGINT UNSIGNED NOT NULL COMMENT '发起邀请的用户 ID',
  effective_from DATE            NULL COMMENT '开始需要审批的日期（接受次日）',
  effective_to   DATE            NULL COMMENT '最后需要审批的日期（解除/结束当天）；NULL 表示仍有效',
  created_at     DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  accepted_at    DATETIME        NULL,
  ended_at       DATETIME        NULL,
  ended_by       BIGINT UNSIGNED NULL,
  end_reason     VARCHAR(32)     NOT NULL DEFAULT '',
  PRIMARY KEY (id),
  KEY idx_contract_a (contract_a_id, status),
  KEY idx_contract_b (contract_b_id, status),
  KEY idx_user_a (user_a_id, status),
  KEY idx_user_b (user_b_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 打卡：逐目标记录，quota 是打卡当时的额度快照，避免改额度后追溯历史
CREATE TABLE IF NOT EXISTS checkins (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id      BIGINT UNSIGNED NOT NULL,
  goal_key         CHAR(12)        NOT NULL,
  checkin_date     DATE            NOT NULL,
  quota            BIGINT          NOT NULL COMMENT '打卡当时的每日额度，单位分',
  status           VARCHAR(16)     NOT NULL DEFAULT 'approved' COMMENT 'approved/pending/rejected/expired',
  approver_id      BIGINT UNSIGNED NULL COMMENT '待确认时的审批人；关系结束后仍按此鉴权',
  submitted_at     DATETIME        NULL COMMENT '最近一次提交时间（UTC）',
  decided_at       DATETIME        NULL COMMENT '最近一次审批决定时间（UTC）',
  decided_by       BIGINT UNSIGNED NULL,
  resubmit_count   INT             NOT NULL DEFAULT 0 COMMENT '被拒绝后重新提交的次数',
  reminder_sent_at DATETIME        NULL COMMENT '最后确认日提醒发送时间（UTC）',
  created_at       DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_goal_date (contract_id, goal_key, checkin_date),
  KEY idx_approver_status (approver_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 手记：只记每日支出总额，仅所有者可见；只做反馈，不作为违约判据
CREATE TABLE IF NOT EXISTS contract_ledger (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  entry_date  DATE            NOT NULL,
  amount      BIGINT          NOT NULL COMMENT '当天手记支出，单位分',
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_date (contract_id, entry_date)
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

-- 站内通知：一条消息就是一次事件，会话按 actor_id 聚合
CREATE TABLE IF NOT EXISTS notifications (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_id     BIGINT UNSIGNED NOT NULL COMMENT '接收者',
  type        VARCHAR(32)     NOT NULL COMMENT 'friend_request/friend_accepted/contract_shared/contract_settled/contract_rule_changed/contract_supervisor_removed/contract_abandoned/contract_failed/contract_due 等',
  severity    VARCHAR(16)     NOT NULL DEFAULT 'info' COMMENT 'info/warn/critical；critical 需单独确认',
  actor_id    BIGINT UNSIGNED NOT NULL COMMENT '触发者，也就是会话的另一方；0 表示系统通知',
  contract_id BIGINT UNSIGNED NULL,
  rule_kind   VARCHAR(24)     NULL COMMENT '规则改动类别，用于当天的改动汇总',
  day         DATE            NOT NULL COMMENT '服务端自然日，会话内按这天分组',
  pledge_version INT UNSIGNED NULL COMMENT '随消息附带的承诺资料版本，NULL 表示不带',
  body        TEXT            NOT NULL COMMENT '生成时的文案快照',
  read_at     DATETIME        NULL,
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_read (user_id, read_at),
  KEY idx_user_id (user_id, id),
  KEY idx_user_actor (user_id, actor_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 承诺资料：每次修改追加一版，旧版本永久保留
CREATE TABLE IF NOT EXISTS contract_pledges (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  contract_id BIGINT UNSIGNED NOT NULL,
  version     INT UNSIGNED    NOT NULL,
  text        TEXT            NOT NULL,
  image       VARCHAR(128)    NULL COMMENT '本地文件名，空表示没有图片',
  created_at  DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_version (contract_id, version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 好友备注：单向，只有设置者自己可见；解除好友不删除
CREATE TABLE IF NOT EXISTS friend_remarks (
  owner_id   BIGINT UNSIGNED NOT NULL,
  target_id  BIGINT UNSIGNED NOT NULL,
  remark     VARCHAR(64)     NOT NULL,
  updated_at DATETIME        NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (owner_id, target_id),
  KEY idx_target (target_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 私聊会话：两人一条，user_low_id < user_high_id；不随解除好友删除
CREATE TABLE IF NOT EXISTS chat_conversations (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  user_low_id     BIGINT UNSIGNED NOT NULL,
  user_high_id    BIGINT UNSIGNED NOT NULL,
  last_message_id BIGINT UNSIGNED NULL COMMENT '最新一条消息 ID（按 ID 最大值维护），用于排序与预览',
  created_at      DATETIME        NOT NULL COMMENT 'UTC 时间',
  PRIMARY KEY (id),
  UNIQUE KEY uk_pair (user_low_id, user_high_id),
  KEY idx_high (user_high_id),
  CONSTRAINT chk_pair_order CHECK (user_low_id < user_high_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 会话成员：每会话固定两行，保存各自的已读位置
CREATE TABLE IF NOT EXISTS chat_members (
  conversation_id      BIGINT UNSIGNED NOT NULL,
  user_id              BIGINT UNSIGNED NOT NULL,
  last_read_message_id BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '已读到的最大消息 ID；0 表示从未读过',
  last_read_at         DATETIME        NULL COMMENT 'UTC 时间',
  joined_at            DATETIME        NOT NULL COMMENT 'UTC 时间',
  PRIMARY KEY (conversation_id, user_id),
  KEY idx_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 私聊消息：本期仅纯文本
CREATE TABLE IF NOT EXISTS chat_messages (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  conversation_id  BIGINT UNSIGNED NOT NULL,
  sender_id        BIGINT UNSIGNED NOT NULL,
  content          TEXT            NOT NULL,
  quote_message_id BIGINT UNSIGNED NULL COMMENT '引用的消息 ID，必须同会话；不存原文快照',
  recalled_at      DATETIME        NULL COMMENT 'UTC 时间；非空表示已撤回，此时 content 必为空串',
  client_msg_id    VARCHAR(64)     NULL COMMENT '客户端幂等 ID，可空',
  created_at       DATETIME        NOT NULL COMMENT 'UTC 时间',
  PRIMARY KEY (id),
  KEY idx_conversation_id (conversation_id, id),
  UNIQUE KEY uk_client_msg (conversation_id, sender_id, client_msg_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
