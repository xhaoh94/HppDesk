//go:build !(windows && amd64)

package core

import "errors"

// RunWindowsCoreHelper 仅在 Windows amd64 上提供。
func RunWindowsCoreHelper() error {
	return errors.New("组网内核助手仅支持 Windows amd64")
}
