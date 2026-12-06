//go:build !darwin

package video

import "errors"

func newFrameReader(string) (frameReader, error) {
	return nil, errors.Join(ErrUnsupported, errors.New("video: Reader reads videos on macOS and iOS only, so far"))
}
