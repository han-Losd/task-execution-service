# todo

一个用 Go 写的后台异步任务服务，面向“耗时操作不适合同步执行”的场景。

当前版本同时保留了两类任务：

- `command`：执行一条给定命令
- `export_tasks`：异步导出当前任务列表为 CSV

项目重点不是 CRUD，而是把“任务先接受、后执行”的后端语义做完整：任务状态持久化、后台调度、失败重试、服务重启恢复，以及结果查询。

## 项目定位

- 这是一个 HTTP 后台任务服务，不是单纯 CLI 工具
- 适合承载报表导出、批量处理等耗时操作的异步执行
- CLI 仍然保留，但主要作为本地调试和演示客户端

## 当前能力

- 提供长运行的 `serve` 入口，统一持有 runtime ownership
- 通过 HTTP 接收任务请求，并使用 MySQL 持久化任务状态
- 用显式状态机管理 `ready -> pending -> queued -> running -> succeeded/failed`
- 支持 worker pool 并发执行
- 支持失败重试、队列背压和重启恢复
- 支持异步导出任务，生成 CSV 结果文件
- 提供 `GET /healthz`、`GET /metrics`、结构化日志和 request/trace id

## 任务类型

### `command`

普通命令任务。系统会在 worker 中执行任务携带的 `command`。

示例：

```bash
go run . add "demo" "echo hello"
go run . submit 1
```

### `export_tasks`

内置导出任务。系统会在后台读取当前任务列表，并生成 CSV 文件到 `data/exports/task-<id>.csv`。

示例：

```bash
go run . export-tasks "daily export" --submit
```

## 核心流程

```text
CLI / HTTP request
  -> server
  -> app
  -> service
  -> store / executor
```

`submit` 不等于立刻执行完成。它表示任务请求已经被系统接受并持久化，后续由长运行的 runtime 异步调度。

## 项目结构

```text
.
├── app/             # 应用层，收敛 service 接口
├── client/          # CLI 侧 HTTP client
├── data/            # 导出结果与 runtime lock
├── migrations/      # MySQL schema
├── runner/          # 任务执行抽象，含 command / export 分流
├── runtime/         # serve runtime、恢复与调度
├── server/          # HTTP handler 与协议层
├── service/         # 生命周期、重试、恢复、派发语义
├── store/           # MySQL store + 内存测试 store
├── task/            # 任务模型与状态定义
└── main.go          # CLI 入口
```

## 任务生命周期

```text
ready -> pending -> queued -> running -> succeeded/failed
```

- `ready`：任务已创建，可编辑，也可发起 `submit`
- `pending`：执行请求已被接受并持久化，但还没稳定进入 executor
- `queued`：任务已进入 executor queue
- `running`：worker 已真正开始执行
- `succeeded`：任务执行成功
- `failed`：任务耗尽重试次数，或无法恢复为可执行状态

## 命令

```text
go run . serve
go run . add "write readme" "echo hello"
go run . export-tasks [title] [--submit]
go run . list
go run . get <task-id>
go run . update <task-id> "new title" [ready] [command]
go run . update <task-id> ready [command]
go run . delete <task-id>
go run . submit <task-id>
```

说明：

- `serve` 之外的 CLI 命令都会走 HTTP control plane
- `export-tasks` 不带 `--submit` 时只创建导出任务
- `export-tasks ... --submit` 会创建后立即自动提交
- 处于 `pending`、`queued`、`running` 的活跃任务不能删除或修改

## 快速开始

环境要求：

- Go `1.22+`
- 本机或容器化 MySQL

### 1. 准备 MySQL

初始化 `tasks` 表：

```bash
mysql -u <user> -p <database> < migrations/001_create_tasks_table.sql
```

复制本地环境文件：

```bash
cp .env.mysql.local.example .env.mysql.local
```

在 `.env.mysql.local` 中填写真实 DSN，例如：

```bash
TODO_MYSQL_DRIVER=mysql
TODO_MYSQL_DSN='todo_app:your-password@tcp(127.0.0.1:3306)/todo?parseTime=true'
```

### 2. 启动服务

推荐直接用脚本启动，它会自动加载 `.env.mysql.local`：

```bash
./scripts/run-mysql.sh
```

### 3. 创建并执行普通任务

另开一个终端：

```bash
set -a
source .env.mysql.local
set +a

go run . add "demo" "echo hello"
go run . submit 1
go run . get 1
```

### 4. 创建并执行导出任务

```bash
set -a
source .env.mysql.local
set +a

go run . add "demo1" "echo hello"
go run . add "demo2" "echo world"
go run . export-tasks "daily export" --submit
go run . list
go run . get 3
ls data/exports
cat data/exports/task-3.csv
```

实际导出任务 ID 以你的本地结果为准。

## HTTP API

### 创建普通任务

```bash
curl -X POST http://127.0.0.1:8080/tasks \
  -H 'Content-Type: application/json' \
  -d '{"title":"demo","command":"echo hello"}'
```

### 创建导出任务

手动模式：

```bash
curl -X POST http://127.0.0.1:8080/exports/tasks \
  -H 'Content-Type: application/json' \
  -d '{"title":"daily export","auto_submit":false}'
```

自动模式：

```bash
curl -X POST http://127.0.0.1:8080/exports/tasks \
  -H 'Content-Type: application/json' \
  -d '{"title":"daily export","auto_submit":true}'
```

### 查询任务

```bash
curl http://127.0.0.1:8080/tasks
curl http://127.0.0.1:8080/tasks/1
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/metrics
```

## 配置

| 变量 | 作用 | 默认值 |
| --- | --- | --- |
| `TODO_SERVER_ADDR` | HTTP 监听地址，同时也是 CLI 默认请求地址 | `127.0.0.1:8080` |
| `TODO_SERVE_LOCK_FILE` | 单实例运行锁文件路径 | `data/serve.lock` |
| `TODO_MYSQL_DRIVER` | MySQL driver 名称 | `mysql` |
| `TODO_MYSQL_DSN` | MySQL DSN | 无，必填 |
| `TODO_EXPORTS_DIR` | 导出结果目录 | `data/exports` |
| `TODO_DEFAULT_MAX_ATTEMPTS` | 新任务默认重试上限 | `3` |
| `TODO_WORKER_COUNT` | executor worker 数量 | `2` |
| `TODO_QUEUE_SIZE` | executor queue 大小 | `8` |
| `TODO_TASK_TIMEOUT` | 单个任务执行超时 | `30s` |
| `TODO_PENDING_DISPATCH_POLL_INTERVAL` | pending 重试轮询间隔 | `300ms` |
| `TODO_PENDING_DISPATCH_TIMEOUT` | pending 最大等待时长 | `6s` |
| `TODO_SHUTDOWN_TIMEOUT` | HTTP 优雅关闭超时 | `5s` |
| `TODO_CLIENT_TIMEOUT` | CLI HTTP client 超时 | `5s` |

## 测试

运行完整测试套件：

```bash
go test ./...
```

当前测试覆盖：

- service 层生命周期流转
- retry 和 queue backpressure 行为
- 中断恢复与 pending resume
- 导出任务创建与自动提交语义
- client -> server -> app -> service -> executor 的完整 integration flow

如果要单独跑 MySQL store 测试：

```bash
export TODO_MYSQL_TEST_DSN='todo_app:your-password@tcp(127.0.0.1:3306)/todo?parseTime=true'
go test ./store
```

## Docker

如果你想把本地 MySQL 和服务一起拉起来：

```bash
docker compose up --build
```

默认访问地址：

- API: `http://127.0.0.1:8080`
- healthz: `http://127.0.0.1:8080/healthz`
- metrics: `http://127.0.0.1:8080/metrics`
- MySQL: `127.0.0.1:3307`

常用命令：

```bash
docker compose up --build
docker compose down
docker compose down -v
```

## 当前范围

当前版本聚焦：

- 单机长运行 runtime
- MySQL 任务持久化
- 任务状态机
- 后台异步执行
- 失败重试与中断恢复
- 基于 CSV 的导出任务闭环

暂未包含：

- 分布式 worker 协调
- 缓存 / message queue 集成
- 用户身份与权限控制
- 复杂业务实体导出
