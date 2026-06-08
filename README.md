# todo

一个用 Go 写的小型任务执行服务。它从本地 CLI 逐步演进成了一个由 HTTP 控制的长运行时服务。

这个项目的目标不只是 CRUD，而是把“任务执行”做成一个真正有服务语义的系统：`submit` 请求会先被持久化，再由长运行时统一派发；遇到临时失败可以自动重试；服务中断后也能在重启时恢复。

当前阶段可以把它理解为：

- 一个单机版的任务执行服务原型
- 一个围绕状态机、重试、恢复、服务边界构建的后端训练项目
- 后续演进到 MySQL、缓存、消息队列之前的 runtime baseline

## 项目定位

- 目标不是做一个简单待办清单，而是练习“任务执行服务”在真实后端语境下的基本能力
- 当前版本聚焦单机 runtime、生命周期管理、失败重试、中断恢复、HTTP 控制面和可测试性
- 当前版本有意不引入数据库、缓存、消息队列，避免把多个问题混进同一个 checkpoint

## 当前能力

- 提供长运行的 `serve` 入口，负责 runtime ownership
- `serve` 之外的 CLI 命令通过 HTTP control plane 与服务交互
- 用明确的状态机管理任务生命周期
- 提供可配置的 worker pool，用于并发执行任务
- 支持按配置上限进行失败重试
- 服务重启后可以恢复中断任务
- 提供 runtime 配置、结构化日志，以及 `GET /healthz` 健康检查
- 提供基础 metrics 暴露与 request/trace id 透传
- 用 service tests 和 integration tests 验证生命周期行为

## 核心流程

```text
CLI / HTTP request
  -> server
  -> app
  -> service
  -> store / executor
```

`submit` 不等于“立刻开始执行”。它表示“接受一次执行请求并先持久化”。真正的执行派发由长运行的 `serve` runtime 负责。

## 项目结构

```text
.
├── app/             # 应用层，收敛 service 接口
├── client/          # CLI 侧 HTTP client
├── data/            # 本地持久化数据与 runtime lock
├── runner/          # 命令执行抽象与 shell runner
├── server/          # HTTP handler 与协议层
├── service/         # 生命周期、重试、恢复、派发语义
├── store/           # file-backed store
├── task/            # 任务模型与状态定义
├── main.go          # CLI 入口
└── runtime/         # serve runtime、事件循环、恢复与调度
```

## 任务生命周期

```text
ready -> pending -> queued -> running -> succeeded/failed
```

- `ready`：任务可以被编辑，也可以发起 `submit`
- `pending`：执行请求已经被接受并持久化，但还没有进入 executor
- `queued`：任务已经进入 executor queue
- `running`：executor 已经开始执行
- `succeeded`：命令执行成功
- `failed`：任务已耗尽重试次数，或无法恢复到可执行状态

当前版本的生命周期语义：

- `submit` 只接受 `ready` 状态的任务
- 失败但未达到重试上限的任务会自动重新入队
- 重启时会把中断遗留的 `queued` 和 `running` 任务恢复成 `pending`
- 启动恢复和 pending dispatch loop 会继续尝试派发已接受的 `pending` 任务
- 队列背压可能让任务暂时停留在 `pending`，直到成功派发或超时失败

## Runtime 特性

- 通过 `data/serve.lock` 保证单实例本地 runtime lock
- 对 `data/tasks.json` 采用原子文件写入
- 内置 worker pool，支持多个 worker 并发消费 executor queue
- 支持配置 worker 数量、queue 大小、task timeout、retry limit、pending dispatch 时序
- 通过 `slog` 输出结构化 runtime 日志
- 提供 `GET /healthz` 健康检查接口
- 提供 `GET /metrics` Prometheus 文本格式指标
- 每个 HTTP 请求都会返回 `X-Request-Id` / `X-Trace-Id`

## 命令

```text
go run . serve
go run . add "write readme" "echo hello"
go run . list
go run . get <task-id>
go run . update <task-id> "new title" [ready] [command]
go run . update <task-id> ready [command]
go run . delete <task-id>
go run . submit <task-id>
```

行为说明：

- `serve` 之外的 CLI 命令都会走 HTTP control plane
- 处于 `pending`、`queued`、`running` 的活跃任务不能被删除或修改
- `failed` 是终态；如需再次提交，必须先把任务重置回 `ready`

## 快速开始

环境要求：

- Go `1.22`

启动 runtime：

```bash
go run . serve
```

在另一个终端创建并提交任务：

```bash
go run . add "demo" "echo hello"
go run . list
go run . submit 1
go run . get 1
```

检查服务健康状态：

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/metrics
```

## 配置

服务内置了一组默认配置，也可以通过环境变量覆盖。

| 变量 | 作用 | 默认值 |
| --- | --- | --- |
| `TODO_SERVER_ADDR` | HTTP 监听地址，同时也是 CLI 默认请求地址 | `127.0.0.1:8080` |
| `TODO_TASKS_FILE` | 任务持久化文件路径 | `data/tasks.json` |
| `TODO_SERVE_LOCK_FILE` | 单实例运行锁文件路径 | `data/serve.lock` |
| `TODO_DEFAULT_MAX_ATTEMPTS` | 新任务默认重试上限 | `3` |
| `TODO_WORKER_COUNT` | executor worker 数量 | `2` |
| `TODO_QUEUE_SIZE` | executor queue 大小 | `8` |
| `TODO_TASK_TIMEOUT` | 单个任务的执行超时 | `30s` |
| `TODO_PENDING_DISPATCH_POLL_INTERVAL` | pending 派发重试轮询间隔 | `300ms` |
| `TODO_PENDING_DISPATCH_TIMEOUT` | 任务在 pending 状态等待派发的最大时长 | `6s` |
| `TODO_SHUTDOWN_TIMEOUT` | HTTP 服务优雅关闭超时 | `5s` |
| `TODO_CLIENT_TIMEOUT` | CLI HTTP client 超时 | `5s` |

示例：

```bash
TODO_SERVER_ADDR=127.0.0.1:9090 \
TODO_WORKER_COUNT=2 \
TODO_TASK_TIMEOUT=45s \
go run . serve
```

## 测试

运行完整测试套件：

```bash
go test ./...
```

当前测试覆盖：

- service 层生命周期流转
- retry 和 queue backpressure 行为
- 中断恢复与 pending resume
- 配置加载与校验
- health endpoint 行为
- client -> server -> app -> service -> executor 的完整 integration flow

## 文档

- [项目历史记录](./docs/history.md)
- [MySQL store 草案](./docs/mysql.md)
- `docs/reference/`：保留的早期参考笔记，不作为当前版本的权威说明

## Migration

当前仓库先使用朴素的 SQL migration 文件记录 schema。

初始化 MySQL `tasks` 表：

```bash
mysql -u <user> -p <database> < migrations/001_create_tasks_table.sql
```

## MySQL Runbook

本地走 MySQL backend 的最小步骤：

1. 启动本机 MySQL 服务
2. 创建数据库与应用用户
3. 执行 `migrations/001_create_tasks_table.sql`
4. 从 `.env.mysql.local.example` 复制出 `.env.mysql.local`
5. 在 `.env.mysql.local` 里填写真实 `TODO_MYSQL_DSN`
6. 执行 `./scripts/run-mysql.sh`

如果要跑 `MySQLStore` 测试，可以设置：

```bash
export TODO_MYSQL_TEST_DSN='todo_app:your-password@tcp(127.0.0.1:3306)/todo?parseTime=true'
go test ./store
```

## Docker

如果你想把本地 MySQL 和服务一起拉起来，最简单的方式是：

```bash
docker compose up --build
```

默认行为：

- `mysql` 服务会自动创建 `todo` 数据库
- 会创建应用用户 `todo_app`
- `migrations/001_create_tasks_table.sql` 会在 MySQL 首次初始化时自动执行
- `app` 服务会自动使用 MySQL backend 启动

默认访问地址：

- API: `http://127.0.0.1:8080`
- healthz: `http://127.0.0.1:8080/healthz`
- metrics: `http://127.0.0.1:8080/metrics`
- MySQL: `127.0.0.1:3306`

默认 compose 凭据：

- database: `todo`
- user: `todo_app`
- password: `todo_app_password`

常用命令：

```bash
docker compose up --build
docker compose down
docker compose down -v
```

说明：

- `docker compose down -v` 会连同 MySQL 数据卷一起删除，适合重置本地环境
- `migrations/` 挂载到了 MySQL 的 `/docker-entrypoint-initdb.d`，只会在新数据卷首次初始化时执行

## 当前范围

这个版本有意保持为单机、file-backed 的服务实现，重点放在 service boundary、生命周期管理、中断恢复，以及可测试的 runtime 语义，而不是分布式基础设施。

当前版本边界：

- 已包含：单机 `serve` runtime、HTTP control plane、可靠的 `pending -> queued -> running` 生命周期、retry/recovery 机制、原子文件持久化，以及 integration coverage
- 暂未包含：数据库持久化、分布式 worker 协调、缓存 / message queue 集成，以及高并发压测优化
- runtime 运行过程中产生的数据不视为源码资产；当前提交的 `data/tasks.json` 保持为空

下一步比较自然的升级方向：

- 容器化运行时打包
- 数据库持久化
- 更明确的 metrics / tracing 暴露
- 更深入的稳定性和负载验证
