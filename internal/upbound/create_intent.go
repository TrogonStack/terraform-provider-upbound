package upbound

import "context"

func WithCreateIntent(ctx context.Context) context.Context { return ctx }

func IsCreateIntent(context.Context) bool { return false }
