//go:build linux && !android

package drm

import (
	"encoding/binary"
	"errors"
	"image"
	"runtime"
	"syscall"
	"unsafe"
)

// The structs of the kernel's drm_mode.h. Every uint64 sits at a multiple of
// 8, so 32-bit and 64-bit builds lay them out alike.
type (
	drmModeCardRes struct {
		FbIDPtr, CrtcIDPtr, ConnectorIDPtr, EncoderIDPtr     uint64
		CountFbs, CountCrtcs, CountConnectors, CountEncoders uint32
		MinWidth, MaxWidth, MinHeight, MaxHeight             uint32
	}
	drmModeModeInfo struct {
		Clock                                         uint32
		Hdisplay, HsyncStart, HsyncEnd, Htotal, Hskew uint16
		Vdisplay, VsyncStart, VsyncEnd, Vtotal, Vscan uint16
		Vrefresh, Flags, Type                         uint32
		Name                                          [32]byte
	}
	drmModeGetConnector struct {
		EncodersPtr, ModesPtr, PropsPtr, PropValuesPtr  uint64
		CountModes, CountProps, CountEncoders           uint32
		EncoderID, ConnectorID, ConnectorType, TypeID   uint32
		Connection, MmWidth, MmHeight, Subpixel, Unused uint32
	}
	drmModeGetEncoder struct {
		EncoderID, EncoderType, CrtcID, PossibleCrtcs, PossibleClones uint32
	}
	drmModeCrtc struct {
		SetConnectorsPtr     uint64
		CountConnectors      uint32
		CrtcID, FbID, X, Y   uint32
		GammaSize, ModeValid uint32
		Mode                 drmModeModeInfo
	}
	drmModeCreateDumb struct {
		Height, Width, Bpp, Flags, Handle, Pitch uint32
		Size                                     uint64
	}
	drmModeMapDumb struct {
		Handle, Pad uint32
		Offset      uint64
	}
	drmModeDestroyDumb struct{ Handle uint32 }
	FBCmd              struct {
		FbID, Width, Height, Pitch, Bpp, Depth, Handle uint32
	}
	drmModeCrtcPageFlip struct {
		CrtcID, FbID, Flags, Reserved uint32
		UserData                      uint64
	}
	drmModeFBDirtyCmd struct {
		FbID, Flags, Color, NumClips uint32
		ClipsPtr                     uint64
	}
	drmClipRect    struct{ X1, Y1, X2, Y2 uint16 }
	drmModeCursor2 struct {
		Flags, CrtcID         uint32
		X, Y                  int32
		Width, Height, Handle uint32
		HotX, HotY            int32
	}
	drmAuth struct{ Magic uint32 }
)

const (
	ioctlSetMaster  = uintptr(iocNone<<30 | drmMagic<<8 | 0x1e)
	ioctlDropMaster = uintptr(iocNone<<30 | drmMagic<<8 | 0x1f)
)

// IOWR is _IOWR of the DRM magic.
func IOWR(nr, size uintptr) uintptr { return ioc(iocRead|iocWrite, drmMagic, nr, size) }

var (
	ioctlAuthMagic        = ioc(iocWrite, drmMagic, 0x11, unsafe.Sizeof(drmAuth{}))
	ioctlModeGetResources = IOWR(0xa0, unsafe.Sizeof(drmModeCardRes{}))
	ioctlModeGetCRTC      = IOWR(0xa1, unsafe.Sizeof(drmModeCrtc{}))
	ioctlModeSetCRTC      = IOWR(0xa2, unsafe.Sizeof(drmModeCrtc{}))
	ioctlModeGetEncoder   = IOWR(0xa6, unsafe.Sizeof(drmModeGetEncoder{}))
	ioctlModeGetConnector = IOWR(0xa7, unsafe.Sizeof(drmModeGetConnector{}))
	IoctlAddFB            = IOWR(0xae, unsafe.Sizeof(FBCmd{}))
	IoctlRmFB             = IOWR(0xaf, unsafe.Sizeof(uint32(0)))
	ioctlModePageFlip     = IOWR(0xb0, unsafe.Sizeof(drmModeCrtcPageFlip{}))
	ioctlModeDirtyFB      = IOWR(0xb1, unsafe.Sizeof(drmModeFBDirtyCmd{}))
	ioctlModeCreateDumb   = IOWR(0xb2, unsafe.Sizeof(drmModeCreateDumb{}))
	ioctlModeMapDumb      = IOWR(0xb3, unsafe.Sizeof(drmModeMapDumb{}))
	ioctlModeDestroyDumb  = IOWR(0xb4, unsafe.Sizeof(drmModeDestroyDumb{}))
	ioctlModeCursor2      = IOWR(0xbb, unsafe.Sizeof(drmModeCursor2{}))
)

const (
	connected         = 1
	modeTypePreferred = 1 << 3
	pageFlipEvent     = 1
	eventFlipComplete = 2
	cursorBO          = 1
	cursorMove        = 2
	maxDirtyClips     = 256
)

type resources struct{ crtcs, connectors []uint32 }

type connector struct {
	id, typ, typeID, connection, mmWidth, mmHeight, encoderID uint32
	encoders                                                  []uint32
	modes                                                     []drmModeModeInfo
}

type encoder struct{ id, crtcID, possibleCrtcs uint32 }

type crtcState struct {
	id, fbID, x, y uint32
	modeValid      bool
	mode           drmModeModeInfo
}

// dumbBuffer is a buffer in the kernel's memory, mapped into the process.
// Its pixels are XRGB8888 (ARGB8888 as a cursor), write-combined on much
// hardware: write it in order and never read it.
type dumbBuffer struct {
	handle, pitch uint32
	mem           []byte
}

// card is what the backend asks of a DRM device; tests use a fake one.
type card interface {
	// FD is readable while flip events wait.
	FD() int
	Resources() (resources, error)
	Connector(id uint32) (connector, error)
	Encoder(id uint32) (encoder, error)
	CRTC(id uint32) (crtcState, error)
	SetCRTC(s crtcState, connectors []uint32) error
	CreateDumb(w, h int) (dumbBuffer, error)
	DestroyDumb(b dumbBuffer) error
	AddFB(w, h int, pitch, handle uint32) (uint32, error)
	RemoveFB(id uint32) error
	// PageFlip shows fb at the next vertical blank; userData comes back
	// with its event.
	PageFlip(crtc, fb uint32, userData uint64) error
	DirtyFB(fb uint32, clips []image.Rectangle) error
	// SetCursor shows the cursor buffer on crtc, or none with handle 0.
	SetCursor(crtc, handle uint32, w, h int) error
	MoveCursor(crtc uint32, x, y int) error
	SetMaster() error
	DropMaster() error
	// FlipEvents returns the userData of the flips that completed.
	FlipEvents() ([]uint64, error)
	Close() error
}

type kmsCard struct {
	fd         int
	flips      []uint64
	dirtyClips [maxDirtyClips]drmClipRect
}

func openKMSCard(path string) (*kmsCard, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	return &kmsCard{fd: fd}, nil
}

// address pins s for the kernel to read or fill, and returns its address.
func address[T any](p *runtime.Pinner, s []T) uint64 {
	if len(s) == 0 {
		return 0
	}
	p.Pin(unsafe.SliceData(s))
	return uint64(uintptr(unsafe.Pointer(unsafe.SliceData(s))))
}

func (c *kmsCard) FD() int      { return c.fd }
func (c *kmsCard) Close() error { return syscall.Close(c.fd) }

func (c *kmsCard) Resources() (resources, error) {
	for {
		var count drmModeCardRes
		if err := Ioctl(c.fd, ioctlModeGetResources, unsafe.Pointer(&count)); err != nil {
			return resources{}, err
		}
		var pin runtime.Pinner
		out := resources{crtcs: make([]uint32, count.CountCrtcs), connectors: make([]uint32, count.CountConnectors)}
		res := drmModeCardRes{
			CrtcIDPtr: address(&pin, out.crtcs), CountCrtcs: count.CountCrtcs,
			ConnectorIDPtr: address(&pin, out.connectors), CountConnectors: count.CountConnectors,
		}
		err := Ioctl(c.fd, ioctlModeGetResources, unsafe.Pointer(&res))
		pin.Unpin()
		if err != nil {
			return resources{}, err
		}
		// Hotplug may have added some in between.
		if res.CountCrtcs <= count.CountCrtcs && res.CountConnectors <= count.CountConnectors {
			out.crtcs, out.connectors = out.crtcs[:res.CountCrtcs], out.connectors[:res.CountConnectors]
			return out, nil
		}
	}
}

func (c *kmsCard) Connector(id uint32) (connector, error) {
	for {
		// Asking for no modes has the kernel probe the connector.
		count := drmModeGetConnector{ConnectorID: id}
		if err := Ioctl(c.fd, ioctlModeGetConnector, unsafe.Pointer(&count)); err != nil {
			return connector{}, err
		}
		var pin runtime.Pinner
		modes := make([]drmModeModeInfo, max(count.CountModes, 1))
		encoders := make([]uint32, count.CountEncoders)
		get := drmModeGetConnector{
			ConnectorID: id,
			ModesPtr:    address(&pin, modes), CountModes: uint32(len(modes)),
			EncodersPtr: address(&pin, encoders), CountEncoders: count.CountEncoders,
		}
		err := Ioctl(c.fd, ioctlModeGetConnector, unsafe.Pointer(&get))
		pin.Unpin()
		if err != nil {
			return connector{}, err
		}
		if get.CountModes > uint32(len(modes)) || get.CountEncoders > count.CountEncoders {
			continue
		}
		return connector{
			id: id, typ: get.ConnectorType, typeID: get.TypeID, connection: get.Connection,
			mmWidth: get.MmWidth, mmHeight: get.MmHeight, encoderID: get.EncoderID,
			encoders: encoders[:get.CountEncoders], modes: modes[:get.CountModes],
		}, nil
	}
}

func (c *kmsCard) Encoder(id uint32) (encoder, error) {
	e := drmModeGetEncoder{EncoderID: id}
	err := Ioctl(c.fd, ioctlModeGetEncoder, unsafe.Pointer(&e))
	return encoder{id: id, crtcID: e.CrtcID, possibleCrtcs: e.PossibleCrtcs}, err
}

func (c *kmsCard) CRTC(id uint32) (crtcState, error) {
	s := drmModeCrtc{CrtcID: id}
	err := Ioctl(c.fd, ioctlModeGetCRTC, unsafe.Pointer(&s))
	return crtcState{id: id, fbID: s.FbID, x: s.X, y: s.Y, modeValid: s.ModeValid != 0, mode: s.Mode}, err
}

func (c *kmsCard) SetCRTC(s crtcState, connectors []uint32) error {
	var pin runtime.Pinner
	defer pin.Unpin()
	set := drmModeCrtc{CrtcID: s.id, FbID: s.fbID, X: s.x, Y: s.y, Mode: s.mode}
	if s.modeValid {
		set.ModeValid = 1
		set.SetConnectorsPtr, set.CountConnectors = address(&pin, connectors), uint32(len(connectors))
	}
	return Ioctl(c.fd, ioctlModeSetCRTC, unsafe.Pointer(&set))
}

func (c *kmsCard) CreateDumb(w, h int) (dumbBuffer, error) {
	create := drmModeCreateDumb{Width: uint32(w), Height: uint32(h), Bpp: 32}
	if err := Ioctl(c.fd, ioctlModeCreateDumb, unsafe.Pointer(&create)); err != nil {
		return dumbBuffer{}, err
	}
	b := dumbBuffer{handle: create.Handle, pitch: create.Pitch}
	mapping := drmModeMapDumb{Handle: b.handle}
	err := Ioctl(c.fd, ioctlModeMapDumb, unsafe.Pointer(&mapping))
	if err == nil {
		b.mem, err = syscall.Mmap(c.fd, int64(mapping.Offset), int(create.Size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	}
	if err != nil {
		c.DestroyDumb(b)
		return dumbBuffer{}, err
	}
	return b, nil
}

func (c *kmsCard) DestroyDumb(b dumbBuffer) error {
	if b.mem != nil {
		if err := syscall.Munmap(b.mem); err != nil {
			return err
		}
	}
	d := drmModeDestroyDumb{Handle: b.handle}
	return Ioctl(c.fd, ioctlModeDestroyDumb, unsafe.Pointer(&d))
}

func (c *kmsCard) AddFB(w, h int, pitch, handle uint32) (uint32, error) {
	// Depth 24 in 32 bits is XRGB8888.
	f := FBCmd{Width: uint32(w), Height: uint32(h), Pitch: pitch, Bpp: 32, Depth: 24, Handle: handle}
	err := Ioctl(c.fd, IoctlAddFB, unsafe.Pointer(&f))
	return f.FbID, err
}

func (c *kmsCard) RemoveFB(id uint32) error {
	return Ioctl(c.fd, IoctlRmFB, unsafe.Pointer(&id))
}

func (c *kmsCard) PageFlip(crtc, fb uint32, userData uint64) error {
	f := drmModeCrtcPageFlip{CrtcID: crtc, FbID: fb, Flags: pageFlipEvent, UserData: userData}
	return Ioctl(c.fd, ioctlModePageFlip, unsafe.Pointer(&f))
}

func (c *kmsCard) DirtyFB(fb uint32, clips []image.Rectangle) error {
	var pin runtime.Pinner
	defer pin.Unpin()
	n := min(len(clips), maxDirtyClips)
	rects := c.dirtyClips[:n]
	for i := range rects {
		r := clips[i]
		rects[i] = drmClipRect{uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Max.X), uint16(r.Max.Y)}
	}
	d := drmModeFBDirtyCmd{FbID: fb, NumClips: uint32(len(rects)), ClipsPtr: address(&pin, rects)}
	return Ioctl(c.fd, ioctlModeDirtyFB, unsafe.Pointer(&d))
}

func (c *kmsCard) cursor(cur drmModeCursor2) error {
	return Ioctl(c.fd, ioctlModeCursor2, unsafe.Pointer(&cur))
}

func (c *kmsCard) SetCursor(crtc, handle uint32, w, h int) error {
	return c.cursor(drmModeCursor2{Flags: cursorBO, CrtcID: crtc, Width: uint32(w), Height: uint32(h), Handle: handle})
}

func (c *kmsCard) MoveCursor(crtc uint32, x, y int) error {
	return c.cursor(drmModeCursor2{Flags: cursorMove, CrtcID: crtc, X: int32(x), Y: int32(y)})
}

// isMaster reports whether c already holds DRM master using libdrm's
// DRM_IOCTL_AUTH_MAGIC(0) probe: master fds return EINVAL (magic 0 is
// invalid), while non-master fds fail earlier with EACCES.
func (c *kmsCard) isMaster() bool {
	var auth drmAuth
	err := Ioctl(c.fd, ioctlAuthMagic, unsafe.Pointer(&auth))
	return err == nil || errors.Is(err, syscall.EINVAL)
}

func (c *kmsCard) SetMaster() error {
	err := ioctlInt(c.fd, ioctlSetMaster, 0)
	if errors.Is(err, syscall.EACCES) && c.isMaster() {
		return nil
	}
	return err
}

func (c *kmsCard) DropMaster() error { return ioctlInt(c.fd, ioctlDropMaster, 0) }

func (c *kmsCard) FlipEvents() ([]uint64, error) {
	var buf [1024]byte
	out := c.flips[:0]
	for {
		n, err := syscall.Read(c.fd, buf[:])
		switch {
		case err == syscall.EINTR:
			continue
		case err == syscall.EAGAIN || err == nil && n == 0:
			c.flips = out
			return out, nil
		case err != nil:
			c.flips = out
			return out, err
		}
		// Whole events, each headed by its type and length.
		for b := buf[:n]; len(b) >= 8; {
			typ, size := binary.NativeEndian.Uint32(b), int(binary.NativeEndian.Uint32(b[4:]))
			if size < 8 || size > len(b) {
				break
			}
			if typ == eventFlipComplete && size >= 16 {
				out = append(out, binary.NativeEndian.Uint64(b[8:]))
			}
			b = b[size:]
		}
	}
}
