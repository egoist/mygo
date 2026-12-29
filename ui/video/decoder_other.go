//go:build !darwin && !(linux && !android && (amd64 || arm64 || loong64))

package video

import "errors"

func newPacketDecoder(StreamConfig, *Decoder) (packetDecoder, error) {
	return nil, decoderSupported()
}

func decoderSupported() error {
	return errors.Join(ErrUnsupported, errors.New("video: Decoder decodes on macOS, iOS and Linux"))
}
