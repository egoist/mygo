//go:build !(darwin && !ios) && !(linux && !android && (amd64 || arm64 || loong64 || arm || 386 || riscv64)) && !(windows && (amd64 || arm64)) && !js && !ios && !android

package mygo

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/unsupported"
)

func newBackend() platform.Backend { return unsupported.New() }

func systemFileManager() platform.FileManager { return nil }
