//go:build !(windows && (amd64 || arm64)) && !darwin && !(linux && !android) && !js && !android

package text

func newEngine() engine { return &stubEngine{} }
