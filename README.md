# gtasks — Google Tasks CLI & MCP Server

[中文文档](README.zh-CN.md)

`gtasks` is a lightweight Go binary for **macOS** that provides both a CLI and a local stdio MCP server for Google Tasks. Both interfaces share a single Google OAuth token and support managing task lists as well as creating, reading, updating, completing, and deleting tasks across any list.

## Requirements

- macOS
- Go 1.26 or later
- A Google Cloud project with the **Google Tasks API** enabled

## Installation

Install directly with Go:

```sh
go install github.com/wujinhjun/google-tasks/cmd/gtasks@latest
```

Or build from source:

```sh
git clone https://github.com/wujinhjun/google-tasks.git
cd google-tasks
go build -o gtasks ./cmd/gtasks
```

## OAuth Setup

1. In Google Cloud Console, enable the **Google Tasks API** and create a **Desktop app** OAuth client under **Google Auth Platform**. If your consent screen is in **External / Testing** mode, add your Google account as a test user.
2. Download the OAuth client JSON file and save it to:

   ```text
   ~/Library/Application Support/gtasks/client.json
   ```

3. Authorize `gtasks` locally:

   ```sh
   gtasks login
   ```

`gtasks` requests the `https://www.googleapis.com/auth/tasks` scope, which covers all Google Tasks lists in the account. The resulting OAuth token is saved atomically to `~/Library/Application Support/gtasks/token.json` with `0600` permissions, and concurrent token refreshes across CLI and MCP processes are serialized with a local file lock (`token.lock`).

> **Avoiding 7-day token expiration:** Google OAuth apps in **External / Testing** mode issue refresh tokens that expire after 7 days.
> - **Personal `@gmail.com` accounts:** Switch the app's publishing status to **In Production** under **Google Auth Platform → Audience** (no need to submit for Google verification for personal use; `auth/tasks` is a sensitive scope, not a restricted scope). Then re-run `gtasks login` once and click **Advanced → Go to \<app\> (unsafe)** on the one-time unverified-app prompt. Refresh tokens will remain long-lived (subject to Google's 100-user cap for unverified apps).
> - **Google Workspace accounts:** Set the audience type to **Internal** to avoid both 7-day expiration and the unverified-app warning.

## CLI Usage

All commands output indented JSON by default. Pass `--compact` for single-line JSON. Errors are written to `stderr` with a non-zero exit code.

### Task Lists

```sh
gtasks lists
gtasks lists add "Projects"
gtasks lists get LIST_ID
gtasks lists rename LIST_ID "Active Projects"
gtasks lists delete LIST_ID
```

Deleting a task list removes all tasks in it. For tasks assigned from Google Docs or Chat, Google also deletes the original assigned tasks. The default list (`@default`) cannot be deleted.

### Tasks

Task commands operate on your default list (`@default`) unless `--list <LIST_ID>` is specified.

```sh
# List open tasks in the default list
gtasks list

# List all tasks (including completed) in a specific list
gtasks list --list LIST_ID --include-completed

# Create, read, update, complete, reopen, and delete tasks
gtasks add "Send quote by Friday" --notes "Attach pricing sheet" --due 2026-11-27
gtasks add "Draft roadmap" --list LIST_ID
gtasks get TASK_ID
gtasks update TASK_ID --title "Send updated quote" --due 2026-11-30
gtasks complete TASK_ID
gtasks update TASK_ID --completed=false
gtasks update TASK_ID --notes="" --due=""
gtasks delete TASK_ID
```

- Due dates use `YYYY-MM-DD` input and preserve Google's RFC 3339 format in responses. (Google Tasks API stores due dates at date granularity only.)
- `gtasks list` paginates automatically and excludes completed tasks by default; pass `--include-completed` to include them.
- Deleting a task assigned from Google Docs or Chat also deletes the original task in Docs or Chat.

## Local MCP Server

Run `gtasks login` first so `token.json` is stored under your macOS user account, then register `gtasks` in any stdio-compatible MCP client:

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

No environment variables are required.

### Available MCP Tools

| Category | Tool | Description |
| --- | --- | --- |
| Task lists | `list_task_lists` | List all Google Tasks lists in the account (read-only) |
| Task lists | `get_task_list` | Get a task list by `id` (read-only) |
| Task lists | `create_task_list` | Create a new task list |
| Task lists | `rename_task_list` | Rename a task list by `id` |
| Task lists | `delete_task_list` | Delete a task list and its tasks (destructive; `@default` disallowed) |
| Tasks | `list_tasks` | List tasks in `list_id` (defaults to `@default`; set `include_completed: true` to include completed tasks; read-only) |
| Tasks | `get_task` | Get one task by `id` in `list_id` (read-only) |
| Tasks | `add_task` | Create a task in `list_id` (defaults to `@default`) |
| Tasks | `update_task` | Update, complete (`completed: true`), or reopen (`completed: false`) a task; pass `""` for `notes` or `due` to clear |
| Tasks | `delete_task` | Delete a task by `id` in `list_id` (destructive) |

## References

- [Google Tasks API Reference](https://developers.google.com/workspace/tasks/reference/rest)
- [Google OAuth 2.0 for Desktop Apps](https://developers.google.com/identity/protocols/oauth2/native-app)

## License

[MIT](LICENSE)
