---
name: new-api-audit
version: 1.0.0
description: "New API 操作审计：查谁改了渠道/令牌/用户/系统设置，登录与访问令牌安全事件，按类别、令牌指纹、请求 ID、成功与否与时间过滤。当用户问「谁改的」「这个操作有没有记录」「最近有没有异常登录/令牌使用」时使用。"
metadata:
  requires:
    bins: ["new-api-cli"]
  cliHelp: "new-api-cli audit --help"
---

# audit — 操作审计日志

**开始前先读 [`../new-api-shared/SKILL.md`](../new-api-shared/SKILL.md)（认证、JSON 契约、分页）。**

审计日志记录的是**管理动作与安全事件**，不是模型调用明细。调用明细去 [`../new-api-log/SKILL.md`](../new-api-log/SKILL.md)。

## 命令

| 命令 | 权限 | 说明 |
|---|---|---|
| `audit list` | 管理员 | 全站审计记录 |
| `audit self` | 已登录 | 自己的审计记录 |

两者都是只读（`read`）。

## 常用查询

```bash
# 最近一天的审计
new-api-cli audit list --since 24h --format table

# 令牌相关事件，只看失败的
new-api-cli audit list --category access_token --success false --since 7d

# 追一个请求
new-api-cli audit list --request-id abc123

# 某人做了什么
new-api-cli audit list --username alice --since 30d

# 某个访问令牌的使用记录（token_ref 是令牌指纹，不是明文）
new-api-cli audit list --token-ref <token_ref>
new-api-cli audit list --exclude-token-ref <token_ref>

# 自己最近的安全事件
new-api-cli audit self --since 7d
```

## 过滤参数

| 参数 | `list` | `self` | 说明 |
|---|---|---|---|
| `--category` | ✅ | ✅ | 审计类别，如 `access_token`、`channel`、`user` |
| `--token-ref` | ✅ | ✅ | 访问令牌指纹 |
| `--exclude-token-ref` | ✅ | ✅ | 排除指定令牌指纹 |
| `--request-id` | ✅ | ✅ | 请求 ID |
| `--success` | ✅ | ✅ | `true` / `false` |
| `--since` / `--start` / `--end` | ✅ | ✅ | 时间范围（互斥规则同 log） |
| `--username` | ✅ | ❌ | 按用户过滤 |

## 关键字段

`created_at`、`username`、`actor_role`、`category`、`action`、`success`、`status`、`auth_method`（`session` / `access_token` / …）、`ip`、`user_agent`、`method`、`route`、`request_id`、`token_ref`、`content`、`other`。

`token_ref` 是访问令牌的 SHA-256 指纹，**不是令牌明文**，可以安全地用于对账。

## 权限与作用域

- `audit list` 需要管理员；`audit self` 任何已登录用户都能看自己的记录。
- 使用 `nap_` 作用域令牌时，分别需要 `audit:read` 作用域（self 视角）或对应管理作用域。

## 不在本 skill 范围

- 模型调用日志与用量 → [`../new-api-log/SKILL.md`](../new-api-log/SKILL.md)
- 令牌本身的管理 → [`../new-api-token/SKILL.md`](../new-api-token/SKILL.md)
- 用户与权限 → [`../new-api-user/SKILL.md`](../new-api-user/SKILL.md)
