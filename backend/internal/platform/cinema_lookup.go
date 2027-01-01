package platform

import (
	"context"
)

type CatalogReader func(context.Context, string, int64) ([]byte, error)
