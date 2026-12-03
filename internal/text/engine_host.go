//go:build mygo_host

package text

func newEngine() engine {
	panic("mygo: host backend must install a font provider before text is used")
}
