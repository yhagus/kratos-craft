package data

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"example.com/starter/internal/telemetry"
)

// Asynq stays inside this file so its pre-v1 API reaches no other package.

const (
	deliverTask = "outbox:deliver"
	// queueRetries covers transient database errors while claiming. Delivery
	// retries are scheduled by the outbox itself.
	queueRetries = 3
	// queueTaskTimeout outlasts biz.DeliveryTimeout and stays below biz.ClaimLease.
	queueTaskTimeout = 2 * time.Minute
)

func queueRedis(addr string) asynq.RedisClientOpt {
	return asynq.RedisClientOpt{Addr: addr, DialTimeout: time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
}

// Queue hands outbox event IDs to workers through Redis.
type Queue struct{ client *asynq.Client }

// NewQueue connects lazily to Redis at addr. Close releases the connection.
func NewQueue(addr string) *Queue {
	return &Queue{client: asynq.NewClient(queueRedis(addr))}
}

func (q *Queue) Close() error { return q.client.Close() }

// Enqueue queues the event ID for delivery.
func (q *Queue) Enqueue(ctx context.Context, id string) error {
	task := asynq.NewTask(deliverTask, []byte(id), asynq.MaxRetry(queueRetries), asynq.Timeout(queueTaskTimeout))
	// Any error, even one raised after Redis stored the task, leaves the event
	// to the dispatcher. A duplicate task is harmless because claims are exclusive.
	if _, err := q.client.EnqueueContext(ctx, task); err != nil {
		return fmt.Errorf("enqueue outbox event: %w", err)
	}
	return nil
}

// QueueServer runs queued deliveries with bounded concurrency.
type QueueServer struct {
	server  *asynq.Server
	deliver func(context.Context, string) error
}

// NewQueueServer prepares a server that passes each queued event ID to deliver.
func NewQueueServer(addr string, concurrency int, logger *slog.Logger, deliver func(context.Context, string) error) *QueueServer {
	logger = logger.With("component", "queue")
	return &QueueServer{deliver: deliver, server: asynq.NewServer(queueRedis(addr), asynq.Config{
		Concurrency:     concurrency,
		Queues:          map[string]int{"default": 1},
		ShutdownTimeout: 10 * time.Second,
		Logger:          queueLogger{logger},
		LogLevel:        asynq.WarnLevel,
		ErrorHandler: asynq.ErrorHandlerFunc(func(_ context.Context, _ *asynq.Task, err error) {
			logger.Warn("queued delivery failed", "error", err)
		}),
	})}
}

// Start begins processing in the background. Redis outages are retried
// internally, so Start does not wait for Redis.
func (s *QueueServer) Start() error {
	return s.server.Start(asynq.HandlerFunc(func(ctx context.Context, t *asynq.Task) error {
		id := string(t.Payload())
		ctx, span := telemetry.Tracer().Start(ctx, "outbox.deliver", trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(attribute.String("messaging.system", "asynq"), attribute.String("outbox.event_id", id)))
		defer span.End()
		err := s.deliver(ctx, id)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "delivery not recorded")
		}
		return err
	}))
}

// Shutdown stops fetching tasks and waits for running ones up to its timeout.
func (s *QueueServer) Shutdown() { s.server.Shutdown() }

type queueLogger struct{ *slog.Logger }

func (l queueLogger) Debug(args ...any) { l.Logger.Debug(fmt.Sprint(args...)) }
func (l queueLogger) Info(args ...any)  { l.Logger.Info(fmt.Sprint(args...)) }
func (l queueLogger) Warn(args ...any)  { l.Logger.Warn(fmt.Sprint(args...)) }
func (l queueLogger) Error(args ...any) { l.Logger.Error(fmt.Sprint(args...)) }

// Fatal follows the asynq.Logger contract, which exits the process.
func (l queueLogger) Fatal(args ...any) {
	l.Logger.Error(fmt.Sprint(args...))
	os.Exit(1)
}
