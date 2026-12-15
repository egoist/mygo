//go:build js || mygo_noinspector

package mygo

func isGeneratingTSX() bool { return false }

func maybeGenerateTSX() (bool, error) { return false, nil }
