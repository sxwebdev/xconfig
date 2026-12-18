//go:build !cgo

package app

import (
	"context"

	sc "github.com/sxwebdev/xconfig/internal/securecli"
	local "github.com/sxwebdev/xconfig/sourcers/xconfiglocal"
)

func (protected) call(context.Context, context.Context, sc.Request) (sc.Result, error) {
	return sc.Result{}, local.ErrUnsupported
}
