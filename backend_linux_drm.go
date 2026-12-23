//go:build linux && !android && (arm || 386 || riscv64 || (mygo_drm && (amd64 || arm64 || loong64)))

package mygo

import (
	"github.com/egoist/mygo/internal/drm"
	"github.com/egoist/mygo/internal/platform"
)

func newBackend() platform.Backend { return drm.New(drm.Drivers{}) }

func systemFileManager() platform.FileManager { return nil }
