//go:build !js && !android && !(linux && (amd64 || arm64))

package gl

func load() error {
	loadOnce.Do(func() {
		errLoad = loadHost()
	})
	return errLoad
}

func currentContext() uintptr       { return hostCurrentContext() }
func contextVersion() (int32, bool) { return hostContextVersion() }
func hasExtension(name string) bool { return hostHasExtension(name) }
func hasContext() bool              { return hostHasContext() }
