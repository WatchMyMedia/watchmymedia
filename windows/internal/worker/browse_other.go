//go:build !windows

package worker

import (
	"context"
	"errors"
)

// Browse finds servers with Windows' DNS-SD; elsewhere there is none.
func Browse(context.Context, func([]Server)) error {
	return errors.New("finding servers is Windows only")
}
