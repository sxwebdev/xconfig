//go:build !darwin && !linux

package xconfiglocal

import "context"

const noFollow = 0

func (*Manager) lock(context.Context, func() error) error { return ErrUnsupported }
