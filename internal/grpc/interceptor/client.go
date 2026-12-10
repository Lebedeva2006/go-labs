package interceptor

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func UnaryClient(log *slog.Logger) (grpc.UnaryClientInterceptor, error) {
	tracer := otel.Tracer("trip-service/grpc-client")
	dur, err := otel.Meter("trip-service/grpc").Float64Histogram("rpc.client.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx, span := tracer.Start(ctx, method,
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(attribute.String("rpc.system", "grpc"), attribute.String(attrMethod, method)))
		defer span.End()

		md, ok := metadata.FromOutgoingContext(ctx)
		if ok {
			md = md.Copy()
		} else {
			md = metadata.MD{}
		}
		otel.GetTextMapPropagator().Inject(ctx, metadataCarrier(md))
		ctx = metadata.NewOutgoingContext(ctx, md)

		start := time.Now()
		err := invoker(ctx, method, req, reply, cc, opts...)
		code := status.Code(err)

		dur.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
			attribute.String(attrMethod, method),
			attribute.Int(attrCode, int(code)),
		))
		span.SetAttributes(attribute.Int(attrCode, int(code)))

		if err != nil {
			span.RecordError(err)
			span.SetStatus(otelcodes.Error, code.String())
			log.WarnContext(ctx, "grpc call failed",
				"method", method, "code", code.String(),
				"unavailable", code == codes.Unavailable,
				"deadline_exceeded", code == codes.DeadlineExceeded,
				"resource_exhausted", code == codes.ResourceExhausted,
				"error", err)
		}
		return err
	}, nil
}
