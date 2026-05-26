# 项目历史

这个项目是在一次工作区丢失之后，从更早的本地版本重新搭建起来的。

当前恢复过程最开始是一个很简单的第一版：

- 只有 CRUD 的 CLI
- file-backed 的任务存储
- 使用 `data/tasks.json` 作为 JSON 数据文件

下一轮迭代开始引入 `run`：

- 任务可以保存 command
- `todo run <task-id>` 会把任务提交给 executor
- 失败但未达到 retry limit 的任务会自动重新入队
- 任务状态开始经历 `ready -> pending -> queued -> running -> succeeded/failed`
- output 和 error 会通过 event handling 回写
- 启动恢复会把遗留在 `queued` / `running` 的任务改回 `pending` 并继续恢复执行
- 处于 `pending`、`queued`、`running` 的活跃任务不能删除
- `failed` 是终态；想重新提交必须先重置回 `ready`
- 派发失败时任务会退回 `pending`，等待后续恢复

后续迭代可以继续补 batch submission、可配置 worker concurrency、调度能力、worker coordination 和 shutdown handling。

当前这一轮迭代开始把 runtime ownership 从 CLI 命令中拆开：

- `todo serve` 成为明确的长运行 runtime 入口
- recovery、event processing 和 graceful shutdown 被统一收进 `serve`
- `run` 现在会先把任务持久化为 `pending`，只有 executor 真正接收后才推进到 `queued`
- `pending` 明确表示“请求已接受但尚未进入 executor queue”，`queued` 则只保留给已进入 executor 的任务
- store 写入改成原子 temp-file replacement
- `serve` 使用本地 lock file 防止多实例同时运行
- 当前执行仍然局限在本地 `serve` 进程内，网络传输和真正的 client/server 分离还没有实现

这个 checkpoint 被视为一个独立里程碑：

- service boundary 现在已经清晰为 `CLI -> HTTP -> app -> service -> store/executor`
- 项目仍然有意保持为单机、file-backed 的实现
- 后续版本应该以这个 runtime baseline 为起点继续演进，而不是把数据库、缓存、队列问题直接混进同一个 checkpoint
