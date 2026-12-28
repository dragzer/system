# Cross-plugin communication

In dragz, **plugins cannot directly import the Go package of another plugin** (`scripts/check-imports.sh` is forced to intercept `plugins/foo` referencing `plugins/bar`). If two plugins need to collaborate (for example, the "Mall plugin" notifies the "Member plugin" to add points after successful payment), the following three compliance methods can be used:

1. **In-process event bus `platform/eventbus`** (most commonly used, decoupling publishers and subscribers);
2. **`app.Context` Platform capabilities in shared context** (database connection, Redis, WebSocket, plugin enabled status query, public configuration, etc.);
3. **Directly read and write shared platform basic tables** (such as `sys_file`, `sys_notification` and other platform public infrastructure) or call the service interface exposed by the platform layer (`platform/...` package).

This article focuses on the engineering practice of event bus and cross-plugin asynchronous/synchronous collaboration.

## 1. `platform/eventbus` API reference

Source code: `backend/platform/eventbus/bus.go`. This is an **in-process synchronous pub/sub bus**, pure memory map + `sync.RWMutex` implementation, supporting the safe use of multiple goroutines concurrently.

### 1.1 Structure definition

```go
type Event struct {
	Name    string // Event type name, for example "mall.order.paid","member.points_changed"
	Source  string // The producer's plugin ID (or "platform" / "system")
	Payload any    // Opaque payload: Officially recommended to use map[string]any to pass JSON style fields
}

type Handler func(ctx context.Context, ev Event) error
```

### 1.2 Bus method

```go
bus := eventbus.New() // app.Context Automatically created during initialization:ctx.Bus = eventbus.New()

// Subscription (name is empty or h is nil, silently ignored; nil bus call is also safe no-op)
bus.Subscribe(name string, h Handler)

// Release (nil bus or empty name is no-op; all handlers are called synchronously)
err := bus.Publish(ctx, ev)
```

### 1.3 Three key semantics (must be remembered, otherwise the writing will be confusing)

#### ① Synchronous execution (not asynchronous queue!)

`bus.Publish` will call Handler one by one in the goroutine where the caller is located in the order of registration (`RUnlock` will traverse and execute immediately after copying the handler slice under `RLock`, so resubscribing/publishing inside the handler will not deadlock the read lock, but the long synchronization time will block the publisher!).

Corollary:
- If you adjust `ctx.Bus.Publish` in the HTTP request of `POST /api/orders/pay`, the execution time of the subscriber will be counted in the time taken by this HTTP request. When the subscriber reports an error, the error will be summarized into the return value of `Publish` (but whether the business is rolled back depends on how you handle it).
- **No shared memory across processes**: `admin-api` and `jobs-runner` are **two different processes**, each with its own independent instance of `ctx.Bus`! The events of `Publish` in `admin-api` memory will not directly trigger the `Subscribe` callback in the `jobs-runner` process (for asynchronous collaboration between the two processes, please use Asynq queue or database polling).

#### ② If a single Handler fails, other subscribers will not be blocked.

`Publish` traverses all subscribers. **Returning `err` from a certain Handler will not interrupt the execution of subsequent Handlers**. It will continue to call the remaining Handlers, and finally use `; ` to splice all errors into one `multiError` (a single error will directly return the original error, and 0 errors will return `nil`) and returned to the publisher.

#### ③ Subscription is a process-level registration without cancellation

`Subscribe` returns `void` (without unsubscribe handle). Repeated subscription to the same Handler will be appended to the list and called multiple times. Therefore, the subscription action should only be done in `Runner.Start` (called only once during the process life cycle), and do not repeat `Subscribe` in every HTTP request or `Start` loop.

## 2. Implement the standard posture of publishing and subscribing in the plugin

Refer to the actual writing method of the official `member` plugin (`dragzer/member` warehouse `backend/service.go`):

### 2.1 Subscription: Mount via `Runner.Start`

Implement `Start(ctx *app.Context) func()` in `plugin.go`:

```go
func (Plugin) Start(ctx *app.Context) func() {
	if ctx == nil {
		return nil // Return nil to indicate that no additional cleanup is required during shutdown
	}
	svc := NewService(ctx, ctx.DB)
	svc.SubscribeEvents()
	return nil
}
```

Centrally declare subscription relationships and event constants in `service.go`:

```go
const (
	EventOrderPaid     = "mall.order.paid"
	EventOrderRefunded = "mall.order.refunded"

	// The event name published by this plug-in
	EventUserCreated   = "member.user_created"
	EventTenantJoined  = "member.tenant_joined"
	EventLevelChanged  = "member.level_changed"
	EventPointsChanged = "member.points_changed"
)

func (s *Service) SubscribeEvents() {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	s.app.Bus.Subscribe(EventOrderPaid, s.onOrderPaid)
	s.app.Bus.Subscribe(EventOrderRefunded, s.onOrderRefunded)
}
```

### 2.2 Handling receive events: error isolation + explicit processing of multi-tenant transactions

`member`'s comment specifically addresses a very important design principle:

> "Eventbus calls handlers synchronously; they swallow their own errors so a member failure never breaks checkout or refund."
> (Eventbus calls handlers synchronously; they swallow their own errors and never let failures in the membership module interrupt the main mall checkout or refund process.)

**Subscriber Rules**:

1. **Business decoupling events should not be thrown up and disrupt the main process**: If a member fails to add points, the mall order has been paid successfully. The order payment interface should not report an error and rollback because the points addition fails (in this case, the user pays and the order fails). It is recommended to prevent panic in `defer recover()` within the subscription Handler. When an error occurs, record the reason for the persistence failure of `logx.Errorf(...)` and return `nil` (or use the compensation task/retry queue to find out). Only internal calls are recorded to the `Publish` caller for reference (the publisher itself decides to ignore the error returned by `Publish`).
2. **Correct parsing of `Payload`**: `eventbus.Payload` type is `any`. It is agreed between official plugins to use **`map[string]any`**. The numeric key may be `uint64`, `int`, `int64` or `float64` deserialized from JSON (such as when forwarding across RPC). Be sure to write a type switch compatible conversion (refer to the `eventUint(payload, key)` auxiliary function of `member/service.go`). Do not write `payload["tenant_id"].(uint64)` to cause type assertion. panic.
3. **Handle RLS transactions yourself**: Event handling may occur in the context of no HTTP `Tenant` transaction (e.g. from a background task or public callback publication). When processing multi-tenant data, use RLS bypass to explicitly start the transaction, and use `tenant_id` brought in the payload to limit the tenant range of this operation:

```go
func (s *Service) onOrderPaid(ctx context.Context, ev eventbus.Event) (err error) {
	// Defensive recover prevents subscriber bug panic from being transmitted to the main process call stack
	defer func() {
		if r := recover(); r != nil {
			logx.Errorf("member: onOrderPaid panic: %v", r)
			err = nil
		}
	}()

	payload, ok := ev.Payload.(map[string]any)
	if !ok {
		return nil
	}
	tenantID := eventUint(payload, "tenant_id")
	memberUserID := eventUint(payload, "member_user_id")
	payFen := eventUint(payload, "pay_amount_fen")
	if tenantID == 0 || memberUserID == 0 || payFen == 0 {
		return nil
	}

	// Explicitly enable transactions with RLS bypass, and explicitly include tenant_id conditions in business SQL
	return s.withTenantBypassTx(ctx, tenantID, func(txCtx context.Context) error {
		return s.applyOrderPaid(txCtx, tenantID, memberUserID, payFen)
	})
}
```

### 2.3 Release: Encapsulation of unified `publish` method

Also refer to the writing method of `member`: empty `Bus`, fill in `Source` (fixed as your own plugin ID to facilitate subscriber tracing and troubleshooting), record the log without panic:

```go
func (s *Service) publish(ctx context.Context, name string, payload map[string]any) {
	if s.app == nil || s.app.Bus == nil {
		return
	}
	if err := s.app.Bus.Publish(ctx, eventbus.Event{
		Name:    name,
		Source:  "member", // own plugin ID
		Payload: payload,
	}); err != nil {
		// The publisher chooses to only log or return an error based on the nature of the event.
		logx.Errorf("member: publish %s: %v", name, err)
	}
}
```

## 3. Official built-in event list

Cross-plugin/domain event names actually used in the project:

### `member` External events subscribed by the plugin

| Event name `Name` | publisher | `Payload` (`map[string]any`) key field | function |
| --- | --- | --- | --- |
| `mall.order.paid` | Mall plugin (reserved contract, the current warehouse does not have a built-in mall plugin) | `tenant_id`, `member_user_id`, `pay_amount_fen` (points) | Members earn points and growth points through consumption |
| `mall.order.refunded` | Mall plugin | `tenant_id`, `member_user_id`, `refund_amount_fen` (points) | Points deducted from refund |

### Events published by the `member` plugin

| event name | `Payload` example field | Trigger time |
| --- | --- | --- |
| `member.user_created` | Member user ID, etc. | Platform member account created successfully |
| `member.tenant_joined` | Tenant ID, member ID, level ID, etc. | Member joins a tenant |
| `member.level_changed` | `tenant_id`, `member_user_id`, changed levels, etc. | Growth value changes trigger level adjustment or manual level adjustment |
| `member.points_changed` | `tenant_id`, `member_user_id`, `points_delta`, `points_after`, `growth_after` | Points/growth value changes (manual `adjust` will also send it, for the payload, see the `adjust` call point in `handlers.go`) |

`Source` is unified into `"member"`. If other plugins want to subscribe to these events to expand their own business (for example, the notification center monitors `member.level_changed` to automatically push upgrade congratulatory messages), they only need to add `ctx.Bus.Subscribe("member.level_changed", ...)` to their own `Start`, with zero code coupling.

## 4. When should you not use Eventbus?

The event bus is only suitable for scenarios that are "loosely coupled, can tolerate eventual consistency, and do not require synchronous return results." Please choose other mechanisms in the following situations:

| Demand scenario | Recommended method |
| --- | --- |
| Cross-process background task (HTTP process delivery, hope `jobs-runner` process execution) | **Asynq Queue** or write `sys_scheduled_job`/custom task list for `jobs-runner` to process (see [Complete solution to scheduled tasks](/backend/jobs)) |
| Real-time push browser notifications (even if the `notice` plugin is stopped, the underlying connection is still there) | Use `app.Context.WS` WebSocket Hub or write the core `sys_notification` table (notification bells are sent and received through the core channel) |
| It is necessary to query the data of another module synchronously (such as verifying whether the department exists) | Use the platform repository shared on `app.Context` (such as core store services such as `ctx.Auth`), or provide a service interface without plugin dependencies under `platform/`; the plugin’s own cross-table query should be put into its own `queries/` + `sqlc` (see [Independent packaging and delivery](/plugin/package)) |
| Check if the target plugin is currently enabled | `ctx.Plugins` (`pluginstate.Runtime` snapshot), first determine whether to enable and then decide to push/send events to avoid creating dirty data for disabled plugins. |
