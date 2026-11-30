package tenant

import (
	"context"
	"log/slog"
)

// LogKey is the attribute name every log line uses for the tenant.
const LogKey = "tenant_id"

// NewLogHandler wraps h so every record logged with a context (InfoContext,
// ErrorContext, ...) gets a top-level tenant_id attribute when the context
// has one, even from a logger made with WithGroup.
func NewLogHandler(h slog.Handler) slog.Handler {
	return logHandler{root: h, next: h}
}

// logHandler keeps the unwrapped root handler and the WithAttrs/WithGroup
// calls made since, so it can put tenant_id on the root (outside any group)
// and replay the rest on top.
type logHandler struct {
	root slog.Handler
	ops  []func(slog.Handler) slog.Handler
	next slog.Handler // root with ops applied, used when there is no tenant
}

func (l logHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return l.next.Enabled(ctx, level)
}

func (l logHandler) Handle(ctx context.Context, r slog.Record) error {
	id, err := FromContext(ctx)
	if err != nil {
		return l.next.Handle(ctx, r)
	}
	h := l.root.WithAttrs([]slog.Attr{slog.String(LogKey, id.String())})
	for _, op := range l.ops {
		h = op(h)
	}
	return h.Handle(ctx, r)
}

func (l logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return l.with(func(h slog.Handler) slog.Handler { return h.WithAttrs(attrs) })
}

func (l logHandler) WithGroup(name string) slog.Handler {
	return l.with(func(h slog.Handler) slog.Handler { return h.WithGroup(name) })
}

func (l logHandler) with(op func(slog.Handler) slog.Handler) slog.Handler {
	ops := make([]func(slog.Handler) slog.Handler, len(l.ops), len(l.ops)+1)
	copy(ops, l.ops)
	return logHandler{root: l.root, ops: append(ops, op), next: op(l.next)}
}
