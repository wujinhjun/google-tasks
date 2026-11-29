# gtasks — Google Tasks CLI 与 MCP 服务

[English README](README.md)

`gtasks` 是一个面向 **macOS** 的轻量 Go 二进制工具，同时提供命令行（CLI）与本地 stdio MCP 服务。两种入口共用同一份 Google OAuth 凭据，支持管理账号下的全部任务清单，以及对任意清单中的任务进行增删改查。

## 环境要求

- macOS
- Go 1.26 或更新版本
- 已启用 **Google Tasks API** 的 Google Cloud 项目

## 安装

使用 `go install` 直接安装：

```sh
go install github.com/wujinhjun/google-tasks/cmd/gtasks@latest
```

或从源码构建：

```sh
git clone https://github.com/wujinhjun/google-tasks.git
cd google-tasks
go build -o gtasks ./cmd/gtasks
```

## OAuth 授权配置

1. 在 Google Cloud 控制台中启用 **Google Tasks API**，并在 **Google Auth Platform** 中创建 **Desktop app** 类型的 OAuth 客户端。若应用处于 **External / Testing** 状态，请将自己的 Google 账号添加为测试用户。
2. 下载 OAuth 客户端 JSON 文件并保存到：

   ```text
   ~/Library/Application Support/gtasks/client.json
   ```

3. 在本机完成授权：

   ```sh
   gtasks login
   ```

工具使用的 OAuth scope 为 `https://www.googleapis.com/auth/tasks`，覆盖账号下的全部任务清单与任务。授权令牌会以原子写入方式保存在 `~/Library/Application Support/gtasks/token.json`（权限 `0600`），并通过本地文件锁（`token.lock`）避免 CLI 与 MCP 多进程并发刷新时互相覆盖。

> **如何避免 7 天过期：** Google OAuth 应用在 **External / Testing** 模式下签发的 refresh token 会在 7 天后过期。
> - **个人 `@gmail.com` 账号：** 在 **Google Auth Platform → Audience** 中点击 **Publish app** 切换为 **In Production**（个人自用无需提交 Google 审核，`auth/tasks` 属于 Sensitive scope 而非 Restricted scope），随后重新执行一次 `gtasks login`，在首次授权页点 **高级 → 转至应用（不安全）** 即可获得长期有效的 refresh token（未验证应用限制最多 100 名用户）。
> - **Google Workspace 账号：** 将应用类型设为 **Internal**，即可同时避免 7 天过期与“未经验证”提示。

## CLI 用法

所有命令默认输出缩进 JSON，传入 `--compact` 可输出单行紧凑 JSON。错误信息写入 `stderr` 并返回非零退出码。

### 清单管理

```sh
gtasks lists
gtasks lists add "项目"
gtasks lists get LIST_ID
gtasks lists rename LIST_ID "进行中的项目"
gtasks lists delete LIST_ID
```

删除清单会连同其中的任务一起删除。对于从 Google Docs 或 Chat 分派的任务，Google 也会一并删除原任务。默认清单（`@default`）无法删除。

### 任务管理

任务命令默认操作 `@default`（默认清单），传入 `--list LIST_ID` 可操作任意清单。

```sh
# 查看默认清单中的未完成任务
gtasks list

# 查看指定清单的全部任务（含已完成）
gtasks list --list LIST_ID --include-completed

# 新增、读取、更新、完成、恢复、删除任务
gtasks add "周五前发报价" --notes "附报价单" --due 2026-11-27
gtasks add "起草路线图" --list LIST_ID
gtasks get TASK_ID
gtasks update TASK_ID --title "发新版报价" --due 2026-11-30
gtasks complete TASK_ID
gtasks update TASK_ID --completed=false
gtasks update TASK_ID --notes="" --due=""
gtasks delete TASK_ID
```

- 截止日期输入格式为 `YYYY-MM-DD`，响应保留 Google 返回的 RFC 3339 字段（Google Tasks API 仅按日期粒度存储截止日期）。
- `gtasks list` 会自动分页拉取，默认仅返回未完成任务；传入 `--include-completed` 可包含已完成和隐藏任务。
- 删除从 Docs 或 Chat 分派的任务时，Google 也会同步删除原任务。

## 本地 MCP 服务

先通过 `gtasks login` 完成授权，再将以下配置加入支持 stdio 的 MCP 客户端（按客户端格式调整外层字段，替换二进制路径）：

```json
{
  "mcpServers": {
    "gtasks": {
      "command": "/absolute/path/to/gtasks",
      "args": ["mcp"]
    }
  }
}
```

无需配置任何环境变量。

### 提供的 MCP 工具

- **清单工具**：`list_task_lists`、`get_task_list`、`create_task_list`、`rename_task_list`、`delete_task_list`
- **任务工具**：`list_tasks`、`get_task`、`add_task`、`update_task`、`delete_task`
  - 所有任务工具均支持可选参数 `list_id`（不传时默认使用 `@default`）。
  - `list_tasks` 默认不返回已完成任务，传入 `include_completed: true` 可包含已完成任务。
  - 完成和恢复任务使用 `update_task` 的 `completed` 参数；清空备注或日期传空字符串 `""`。

## 参考文档

- [Google Tasks API 文档](https://developers.google.com/workspace/tasks/reference/rest)
- [Google OAuth 桌面应用授权](https://developers.google.com/identity/protocols/oauth2/native-app)

## 开源协议

[MIT](LICENSE)
