package video

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/ui/video/internal/remux"
)

// remuxed is a Matroska or WebM file, which AVFoundation does not read, as
// the MP4 file it is told to load: the same frames, for its own decoders.
// AVFoundation asks for the MP4 file's bytes as it needs them, which are
// made then, from the file's.
//
// The requests come on the queue that every video in memory answers on.
// Theirs wait for the file's index, and then for a disk, so each is
// answered on a goroutine of its own.
type remuxed struct {
	src   io.ReaderAt
	size  int64
	close func() error // of src, or nil

	indexed chan struct{} // closed once file, or err, is there
	file    *remux.File
	err     error

	closed atomic.Bool
	mu     sync.Mutex
	uses   int // what reads src: it closes once closed is set and none does
}

// matroska is the file of a source that AVFoundation needs remuxed, or nil
// for one it reads itself, or cannot open, which it says why of. Files of
// a server are not read whole for an index: AVFoundation fails them.
func matroska(s source, path string) *remuxed {
	magic := func(b []byte) bool { return len(b) >= 4 && string(b[:4]) == "\x1a\x45\xdf\xa3" }
	if s.data != nil {
		if !magic(s.data) {
			return nil
		}
		return &remuxed{src: bytes.NewReader(s.data), size: int64(len(s.data))}
	}
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	var b [4]byte
	st, err := f.Stat()
	if err == nil && st.Mode().IsRegular() {
		if _, err := f.ReadAt(b[:], 0); err == nil && magic(b[:]) {
			return &remuxed{src: f, size: st.Size(), close: f.Close}
		}
	}
	f.Close()
	return nil
}

// index reads the file's index, on a goroutine: a film's takes a second or
// two from a disk.
func (r *remuxed) index() {
	r.indexed = make(chan struct{})
	r.use()
	go func() {
		defer r.done()
		defer close(r.indexed)
		r.file, r.err = remux.Matroska(r.src, r.size, r.closed.Load)
	}()
}

// use has src stay open until done, unless it is closed already.
func (r *remuxed) use() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed.Load() {
		return false
	}
	r.uses++
	return true
}

func (r *remuxed) done() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.uses--
	r.release()
}

// Close ends what reads the file, and closes it once that has.
func (r *remuxed) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed.Swap(true) {
		r.release()
	}
}

func (r *remuxed) release() {
	if r.closed.Load() && r.uses == 0 && r.close != nil {
		r.close()
		r.close = nil
	}
}

// fault is why the file could not be remuxed, or nil.
func (r *remuxed) fault() error {
	select {
	case <-r.indexed:
	default:
		return nil
	}
	if codec, ok := errors.AsType[*remux.CodecError](r.err); ok {
		return errors.New("video: the system has no decoder for the video (" + codec.Codec + ")")
	}
	if r.err != nil {
		return fmt.Errorf("video: %w", r.err)
	}
	return nil
}

// answer answers a request for the MP4 file's bytes, and what it is.
func (r *remuxed) answer(req objc.ID) bool {
	if !r.use() {
		return false
	}
	send(req, "retain")
	go func() {
		defer r.done()
		<-r.indexed
		defer pooled()()
		defer send(req, "release")
		if err := r.respond(req); err != nil {
			send(req, "finishLoadingWithError:", objc.ID(0))
		} else if !msgBool(req, sel("isCancelled")) {
			send(req, "finishLoading")
		}
	}()
	return true
}

func (r *remuxed) respond(req objc.ID) error {
	if r.err != nil {
		return r.err
	}
	size := r.file.Size()
	if info := send(req, "contentInformationRequest"); info != 0 {
		send(info, "setContentType:", nsString("public.mpeg-4"))
		send(info, "setContentLength:", size)
		msgSetBool(info, sel("setByteRangeAccessSupported:"), true)
		// Its bytes are here for the asking: AVFoundation asks for what it
		// plays next, and not for the rest of the file to keep.
		if objc.Send[bool](info, sel("respondsToSelector:"), sel("setEntireLengthAvailableOnDemand:")) {
			msgSetBool(info, sel("setEntireLengthAvailableOnDemand:"), true)
		}
	}
	dr := send(req, "dataRequest")
	if dr == 0 {
		return nil
	}
	off := int64(send(dr, "currentOffset"))
	end := int64(send(dr, "requestedOffset")) + int64(send(dr, "requestedLength"))
	if msgBool(dr, sel("requestsAllDataToEndOfResource")) {
		end = size
	}
	off, end = max(off, 0), min(end, size)
	b := make([]byte, min(max(end-off, 0), 256<<10))
	for off < end && !r.closed.Load() && !msgBool(req, sel("isCancelled")) {
		n, err := r.file.ReadAt(b[:min(end-off, int64(len(b)))], off)
		if n == 0 {
			return err
		}
		pool := poolPush()
		send(dr, "respondWithData:", send(class("NSData"), "dataWithBytes:length:", unsafe.Pointer(&b[0]), uint(n)))
		poolPop(pool)
		off += int64(n)
	}
	return nil
}
