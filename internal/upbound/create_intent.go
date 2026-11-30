package upbound

import "context"

type createIntentKey struct{}

func WithCreateIntent(ctx context.Context) context.Context {
	return context.WithValue(ctx, createIntentKey{}, true)
}

func IsCreateIntent(ctx context.Context) bool {
	create, _ := ctx.Value(createIntentKey{}).(bool)
	return create
}
