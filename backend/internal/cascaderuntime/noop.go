package cascaderuntime

import (
	"context"

	"github.com/OstKost/avari-cluster/backend/internal/cascade"
)

// noopDriver is used for proxy protocols where routing is performed at the
// application dialer (Hy2/Mieru) rather than kernel policy routing.
type noopDriver struct{}

func (noopDriver) Apply(context.Context, string, ExitConfig, cascade.Policy) error { return nil }
func (noopDriver) FailClosed(context.Context, cascade.Policy) error                { return nil }
func (noopDriver) Close() error                                                    { return nil }
