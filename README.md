# Google Tasks CLI 与 MCP

`gtasks` 是一个 Go 二进制，提供命令行和本地 MCP 服务。两种入口使用同一份 Google OAuth 凭据，可管理账号里的任务清单，也可对指定清单内的任务进行增删改查。

## 安装与授权

需要 Go 1.26 或更新版本。

```sh
go build -o gtasks .
```

1. 在 Google Cloud 项目中启用 **Google Tasks API**，在 Google Auth Platform 中创建 **Desktop app** 类型的 OAuth 客户端。若应用处于 **External / Testing**，把自己的 Google 账号加为测试用户。
2. 下载 OAuth 客户端 JSON，保存为配置目录中的 `gtasks/client.json`。macOS 默认用 `~/Library/Application Support/gtasks/client.json`，Linux 默认用 `${XDG_CONFIG_HOME:-$HOME/.config}/gtasks/client.json`，Windows 默认用 `%AppData%\gtasks\client.json`。
3. 在运行工具的机器上执行：

   ```sh
   ./gtasks login
   ./gtasks lists --json
   export GTASKS_LIST_ID='从 lists 输出中复制清单 ID'
   ```

也可以显式设为 `GTASKS_LIST_ID=@default`。工具使用的 OAuth scope 是 `https://www.googleapis.com/auth/tasks`，它覆盖账号全部任务。任务操作使用配置中的清单 ID。清单管理命令和 MCP 工具可以直接按 ID 操作账号里的清单，无需设置 `GTASKS_LIST_ID`。授权后的令牌保存在同一配置目录的 `token.json`，在 Unix 上文件权限为 `0600`。External / Testing 签发的 Tasks refresh token 七天后过期，届时需要重新运行 `gtasks login`。

## CLI

### 清单管理

```sh
./gtasks lists --json
./gtasks lists add "项目" --json
./gtasks lists get LIST_ID --json
./gtasks lists rename LIST_ID "进行中的项目" --json
./gtasks lists delete LIST_ID --json
```

删除清单会连同其中的任务一起删除。对 Docs 或 Chat 分派任务，Google 也会删除原任务。默认清单无法删除。

### 任务管理

```sh
./gtasks add "周五前发报价" --notes "附报价单" --due 2026-11-27 --json
./gtasks list --json
./gtasks get TASK_ID --json
./gtasks update TASK_ID --title "发新版报价" --due 2026-11-30 --json
./gtasks complete TASK_ID --json
./gtasks update TASK_ID --completed=false --json
./gtasks update TASK_ID --notes="" --due="" --json
./gtasks delete TASK_ID --json
```

输出默认为缩进 JSON，`--json` 输出紧凑 JSON。错误写入 stderr，进程返回非零状态。日期输入采用 `YYYY-MM-DD`，响应保留 Google 的 RFC 3339 字段。列表会分页读取，并包含已完成任务。删除从 Docs 或 Chat 分派的任务时，Google 也会删除原任务。

## 本地 MCP

先用 CLI 完成授权。把以下配置加入支持 stdio 的 MCP 客户端，按客户端格式调整外层字段，并替换二进制路径和清单 ID。

```json
{
  "mcpServers": {
    "gtasks": {
      "command": "/absolute/path/to/gtasks",
      "args": ["mcp"],
      "env": {
        "GTASKS_LIST_ID": "your-task-list-id"
      }
    }
  }
}
```

MCP 客户端以运行过 `gtasks login` 的同一系统用户启动进程。清单工具包括 `list_task_lists`、`get_task_list`、`create_task_list`、`rename_task_list` 和 `delete_task_list`。任务工具包括 `add_task`、`list_tasks`、`get_task`、`update_task` 和 `delete_task`。完成和恢复任务使用 `update_task` 的 `completed` 参数，清空备注或日期传空字符串。

[Google Tasks API 文档](https://developers.google.com/workspace/tasks/reference/rest) · [Google OAuth 桌面应用授权](https://developers.google.com/identity/protocols/oauth2/native-app)
