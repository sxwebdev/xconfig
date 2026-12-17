//go:build (!darwin && !linux) || (darwin && !cgo)

package xconfiglocal

import "context"

func (systemRing) authorize(context.Context, string) error      { return ErrUnsupported }
func (systemRing) add(context.Context, string, []byte) error    { return ErrUnsupported }
func (systemRing) remove(context.Context, string) error         { return ErrUnsupported }
func (systemRing) load(context.Context, string) ([]byte, error) { return nil, ErrUnsupported }
