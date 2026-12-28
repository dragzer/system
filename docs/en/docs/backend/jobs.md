# Complete solution to scheduled tasks

dragz's scheduled tasks and asynchronous queues use a combination of **Asynq (based on Redis) + robfig/cron v3**, and the core responsibilities are very clearly divided:

- **`admin-api` is only responsible for managing configuration and queue triggering**, and does not run Cron scheduling loops in the HTTP process (to avoid repeated scheduling under multi-copy deployment).
- **`jobs-runner` is an independent resident process** responsible for Cron trigger scheduling, leader election, consuming Asynq queues and executing whitelist processors.

## 1. Process and configuration

Entry: `backend/cmd/jobs-runner` (local configuration `backend/etc/jobs-runner.yaml`).

### 1.1 Startup sequence and shared configuration constraints

1. **Must be started after `admin-api`**: Plugin table structure migration is performed when `admin-api` starts. `jobs-runner` is not responsible for plugin table migration when starting. Early startup may cause an error because the table does not exist.
2. **`Asynq.Location` time zones must be consistent**: `admin-api` (enqueue manual execution/compute preview) and `jobs-runner` (scheduled trigger) must use the same IANA time zone name (e.g. `"Asia/Shanghai"`).
   - The configuration structure is `AsynqConf.Location` (`json:",optional"`) in `internal/config/config.go`.
   - When empty, `SchedulerLocation()` returns `nil` (falling back to the local time zone of the process), and an illegal time zone name reports an error at startup (`time.LoadLocation` fails).
3. **Local example configuration key values**:
   - `Host: 127.0.0.1`, `Port: 8890` (local default only listens to the loopback address, and the health/indicator port is separated from the business API)
   - `Asynq.Concurrency: 10`, `Asynq.Queues: { platform: 10 }`, `Asynq.ShutdownTimeoutSeconds: 60`
   - `Metrics.Enabled: true` (the default example opens the indicator for `jobs-runner`)

### 1.2 Built-in health and monitoring endpoints (jobs-runner’s own HTTP service)

The code is located at `backend/internal/jobs/runner/server.go`:

| endpoint | Description |
| --- | --- |
| `GET /api/health` | Process survival probe |
| `GET /api/ready` | Readiness probe, in addition to the basic status, the return body also contains **`schedulerLeader`** (whether this instance is currently the scheduling leader) and **`timezone`** (the time zone used for scheduling) |
| `GET /api/metrics` | Metrics endpoint (requires `Metrics.Enabled: true`), containing process/HTTP metrics and a rich set of scheduling and queuing metrics (see Section 6) |

## 2. Data tables and seed tasks

- **Task definition table**: `sys_scheduled_job` (`handler` name, `cron` expression, `payload` JSON parameters, `enabled` start and stop, timeout/concurrency policy fields, etc.).
- **Execution log table**: `sys_scheduled_job_log` (status of each trigger, output text, error message, time consumption, trigger mode manual/scheduled, etc.).

### 2.1 Seed tasks

The database is initialized with built-in tasks with IDs **1–5 and 7** (seed example):

| Seed ID | Processor `handler` | Default parameters (`payload`) | Default Cron / Description |
| --- | --- | --- | --- |
| 1–5 | Each `cleanup.*` cleanup processor (refresh token, audit log, failed upload, storage test file, orphan file) | See Section 4 for respective default retention periods | Clean up expired data |
| `7` | `notice.publish_due` | — | **`0` is omitted, the precise Cron is `* * * * *` (executed every minute)**, the task name is "Automatically publish due announcements", which is used to convert the draft announcements to be released to published. |

You can add, modify, start and stop Cron, manually "execute immediately" and view the execution log of each task on the "Platform Management → Scheduled Tasks" (`/platform/jobs`) page. All `/api/system/jobs` interfaces on the management side are `Platform: true` (exclusive for super management).

## 3. Cron expression and month-end `L` extension

The parsing logic is located at `backend/internal/jobs/cron.go`:

- **Standard 5-segment Cron**: minutes, hours, days, months, days of the week (`ParseSchedule` uses the robfig/cron standard 5-segment parser).
- **Support month-end `L`**: Support `L` (the last day of each month) in the "day" field.
  - Constraint: When using `L`, the other date-related field (week field) must be the wildcard `*`**, otherwise an ambiguity error will be reported (avoiding the never-hit semantics of "the last day is Monday").
  - `RequiresLastDay(expression)` determines whether the expression requires month-end special judgment.
  - `SchedulerCron(expression)` rewrites `L` into a **`28-31`** interval understandable by ordinary schedulers and returns it to robfig/cron for registration; then `jobs-runner` uses `IsLastDayOfMonth(t)` (to determine whether tomorrow is the 1st of the next month) to filter out the days that are not the end of the month at the moment of actual triggering.

## 4. 7 whitelist processors (`AllowedHandlers`)

Source code: `backend/internal/jobs/handlers.go`.

:::warning The processor name must hit the whitelist
Task rows are data in the database, so the `handler` column must not be used to reflect any function name. `HandlerAllowed` forces the `AllowedHandlers` whitelist to be verified, and values ​​not in the list are refused to be saved/executed to prevent unauthorized code execution in the background. All tasks are fixed into Asynq's **`platform` queue** through `QueueFor(handler)`.
:::

`payload` of all processors are parsed into a unified JSON structure (unused fields are ignored), and **server-side boundary clamping** is performed-even if someone manually changes the payload in the database to stuff extreme values, a single SQL will not delete the entire table:

- `retentionDays`: If `<= 0` falls back to `30`, if `> 3650` (10 years) directly returns an error and refuses to execute.

| Processor name | Function description | Parameters and default values/upper and lower limits | execution context |
| --- | --- | --- | --- |
| `cleanup.refresh_tokens` | Clean up expired/invalid Refresh Token | `retentionDays` seed default `7` | `runPlatformScope` (turn on RLS bypass transaction) |
| `cleanup.audit_logs` | Clean up expired operation logs and login logs | `retentionDays` seed default `180` | Same as above |
| `cleanup.failed_uploads` | Clean up the file records/objects remaining after upload failure | `retentionDays` seed default `7` | Same as above |
| `cleanup.storage_test_files` | Clean up the `_storage-test/` prefix files generated by the storage connectivity test | Use **`retentionHours`** (the seed defaults to `1` hours; if the code is empty, the default is `24`, and the upper limit is `168` hours) | Same as above |
| `cleanup.orphan_files` | Clean up orphan files without any business references | `maxFiles` Single upper limit `5000` (seed `1000`), `graceDays` (grace period, default `7` days), `recycleDays` (recycling retention days, default `30` days) | Same as above |
| `cleanup.job_logs` | Clean up the historical task execution log itself | `retentionDays` (clamped by global `30` / `3650` rules) | Same as above |
| `notice.publish_due` | Automatically publish announcements that have reached publishing time | No time parameter; check whether `notice` in `sys_plugin` is in `enabled = true` before execution, skip directly if not enabled (disabling the plugin will not work) | Same as above |

`runPlatformScope` Why wrap a layer of `ctxkey.WithRLSBypass`? Because the cleanup statement does not have a specific individual tenant ID, and the target table has FORCE RLS enabled; a normal join without bypass will match 0 rows during cleanup (appearing to be successful, but actually cleaning nothing).

### Extend custom processor (secondary development)

Currently `RunHandler` is a centralized dispatcher with hardcoded `switch job.Handler` (receives `ctx`, `env HandlerEnv{DB, Repo, Secrets, Tenants}` and `job store.ScheduledJob`, returns `(output string, err error)`). If you want to write a new clean/sync task:

1. Register your new processor name in the `AllowedHandlers` list (`<domain>.<verb>` format recommended).
2. Add `case` to `switch` of `RunHandler`, reuse `runPlatformScope` or open a transaction as specified `tenant_id`, parse and verify the `payload` parameters, and return a concise Chinese/English summary text as `output` (will be written to the execution log table).

## 5. Scheduler operating mechanism (`internal/jobs/runner`)

### 5.1 Leader Election

`jobs-runner` supports multi-copy deployment, but there can only be one Cron scheduler at the same time responsible for delivering periodic tasks to Asynq to avoid repeated execution:

- The leader lock is implemented through `leader.go`; non-Leader replicas are only on standby and periodically participate in the election/reconcile (reconcile).
- You can observe who is the current leader through the `schedulerLeader` and Prometheus indicators `dragz_job_scheduler_leader` returned by `/api/ready`.
- `reconcile` (reconciliation cycle) regularly aligns the expected Cron set of enabled tasks in database `sys_scheduled_job` with the tasks actually registered in the memory Cron scheduler (configuration changes can take effect without restarting the process).

### 5.2 Concurrency and execution strategies

- **Overlap Prevention**: The same task has not been executed last time. The next trigger will be skipped and counted (indicator `dragz_job_overlap_skipped_total`). `policy_test.go` covers this strategy.
- **Manual execution and immediate execution**: The frontend clicks "Execute" to call `POST /api/system/jobs/:id/run` (authority `system:job:run`). `admin-api` only inserts a task message into the Asynq `platform` queue and returns it. The real Handler execution occurs in the consumer worker of `jobs-runner`.
- **Output Truncated with Errors**:
  - Successful output (`output`) can save up to **64 KiB**, and the super long truncation prevents the TEXT column from bursting.
  - Error messages can be stored up to **4000 characters**.
- **Graceful shutdown**: After receiving the exit signal, press `Asynq.ShutdownTimeoutSeconds` (example 60 seconds) to wait for the running task to end and no longer receive new tasks.

## 6. Scheduler and queue monitoring indicators

`jobs-runner`'s `/api/metrics` additionally exposes the following Prometheus text format indicators in addition to standard HTTP indicators (self-developed text format output, does not rely on prometheus client SDK):

| Indicator name | Type/Tag | meaning |
| --- | --- | --- |
| `dragz_job_executions_total` | counter, `handler`, `trigger`, `result` | Statistics of execution times by processor, trigger source (cron/manual), and result |
| `dragz_job_duration_seconds_sum` / `_count` | summary count pairs | Total time and number of task executions (can be calculated as average time) |
| `dragz_job_executions_in_flight` | gauge | Number of tasks currently being executed |
| `dragz_job_scheduler_leader` | gauge | Whether this instance is the scheduling leader (1 yes 0 no) |
| `dragz_job_scheduler_reconciles_total` / `dragz_job_scheduler_reconcile_failures_total` | counter | Number of task definition reconciliations and number of failures |
| `dragz_job_overlap_skipped_total` | counter | The number of times skipped because the last execution was not completed |
| `dragz_asynq_queue_tasks` | gauge, `queue`, `state` | The number of tasks in each status in the Asynq queue: `pending`, `active`, `retry`, `scheduled`, `archived` (entering archived indicates that retry exhaustion requires manual attention) |
| `dragz_asynq_queue_latency_seconds` | gauge | Processing delays for tasks waiting in the queue |
| `dragz_asynq_queue_scrape_error` | gauge | Whether there is an error in the collection queue indicator itself (1 means Redis/Asynq query exception) |

## 7. Troubleshooting common problems

- **The task never runs when Cron is configured**: Confirm that the `jobs-runner` process has been started and started after `admin-api`; check whether `schedulerLeader` of `/api/ready` is true (it is normal for non-leaders to not be scheduled in a multi-instance cluster); confirm that the task line is `enabled = true` and the Handler is in the whitelist; check whether the time zone of `Asynq.Location` is consistent with your expectation.
- **No response when clicking the manual execution button**: `admin-api` only joins the queue. If `jobs-runner` is not started or the Redis connection configuration is inconsistent with `admin-api`, tasks will be piled in the queue and no one will consume them. Check if `dragz_asynq_queue_tasks{state="pending"}` continues to rise.
- **The announcement was not automatically released after expiration**: Check whether the `notice` plugin is enabled (`notice.publish_due` will check the plugin activation status), and whether the announcement status is in draft to be released.
