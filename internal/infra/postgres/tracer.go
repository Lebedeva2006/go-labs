package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

var (
	reInsert = regexp.MustCompile(`(?i)^\s*insert\s+into\s+"?(\w+)"?`)
	reUpdate = regexp.MustCompile(`(?i)^\s*update\s+"?(\w+)"?`)
	reFrom   = regexp.MustCompile(`(?i)\bfrom\s+"?(\w+)"?`)
)

func parseSQL(sql string) (op, collection string) {
	fields := strings.Fields(sql)
	if len(fields) == 0 {
		return "unknown", ""
	}
	op = strings.ToUpper(fields[0])
	var m []string
	switch op {
	case "INSERT":
		m = reInsert.FindStringSubmatch(sql)
	case "UPDATE":
		m = reUpdate.FindStringSubmatch(sql)
	case "SELECT", "DELETE":
		m = reFrom.FindStringSubmatch(sql)
	}
	if len(m) == 2 {
		collection = m[1]
	}
	return op, collection
}

func errorType(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return fmt.Sprintf("%T", err)
}

type startKey struct{}

type queryStart struct {
	at         time.Time
	op, collec string
}

type metricsTracer struct {
	dur metric.Float64Histogram
}

func (t *metricsTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	op, coll := parseSQL(data.SQL)
	attrs := []attribute.KeyValue{attribute.String("db.operation.name", op)}
	if coll != "" {
		attrs = append(attrs, attribute.String("db.collection.name", coll))
	}
	trace.SpanFromContext(ctx).SetAttributes(attrs...)
	return context.WithValue(ctx, startKey{}, queryStart{at: time.Now(), op: op, collec: coll})
}

func (t *metricsTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	qs, ok := ctx.Value(startKey{}).(queryStart)
	if !ok {
		return
	}
	attrs := []attribute.KeyValue{attribute.String("db.operation.name", qs.op)}
	if qs.collec != "" {
		attrs = append(attrs, attribute.String("db.collection.name", qs.collec))
	}
	if data.Err != nil {
		et := errorType(data.Err)
		attrs = append(attrs, attribute.String("error.type", et))
		span := trace.SpanFromContext(ctx)
		span.SetAttributes(attribute.String("error.type", et))
		span.SetStatus(codes.Error, "db error")
	}
	t.dur.Record(ctx, time.Since(qs.at).Seconds(), metric.WithAttributes(attrs...))
}

type multiTracer []pgx.QueryTracer

func (m multiTracer) TraceQueryStart(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	for _, t := range m {
		ctx = t.TraceQueryStart(ctx, c, d)
	}
	return ctx
}

func (m multiTracer) TraceQueryEnd(ctx context.Context, c *pgx.Conn, d pgx.TraceQueryEndData) {
	for i := len(m) - 1; i >= 0; i-- {
		m[i].TraceQueryEnd(ctx, c, d)
	}
}

func newTracer() (pgx.QueryTracer, error) {
	dur, err := otel.Meter("trip-service/db").Float64Histogram(
		"db.client.operation.duration", metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}
	return multiTracer{otelpgx.NewTracer(), &metricsTracer{dur: dur}}, nil
}
