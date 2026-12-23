//go:build !(linux && !android)

package text

func newGoText() engine            { return &stubEngine{} }
func validateAppFont([]byte) error { return nil }
