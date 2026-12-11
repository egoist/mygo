//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"
)

func TestOpenPortalURIAndFile(t *testing.T) {
	oldSessionBus := sessionBus
	oldCB := cbPortalSignal
	oldReg, oldListen := portalRegistered, portalListening
	oldRequests := portalRequests
	oldTokens := portalTokens
	oldBackend := theBackend

	oldBusGetSync := gBusGetSync
	oldUniqueName := gDBusConnectionGetUniqueName
	oldSignalSub := gDBusConnectionSignalSubscribe
	oldCallSync := gDBusConnectionCallSync
	oldCallFDSync := gDBusConnectionCallWithUnixFDListSync
	oldLaunchDefault := gAppInfoLaunchDefaultForURI
	oldSchemeApp := gAppInfoGetDefaultForURIScheme
	oldTypeApp := gAppInfoGetDefaultForType
	oldDisplayDefault := gdkDisplayGetDefault
	oldLaunchCtx := gdkDisplayGetAppLaunchContext
	oldStartupID := gAppLaunchContextGetStartupID
	oldLaunchFailed := gAppLaunchContextLaunchFailed
	oldObjUnref := gObjectUnref
	oldFileNew := gFileNewForPath
	oldFileGetURI := gFileGetURI
	oldFilenameFromURI := gFilenameFromURI

	oldVarStr := gVariantNewString
	oldVarHandle := gVariantNewHandle
	oldVarTuple := gVariantNewTuple
	oldVarArray := gVariantNewArray
	oldVarDictEntry := gVariantNewDictEntry
	oldVarVariant := gVariantNewVariant
	oldVarTypeNew := gVariantTypeNew
	oldVarTypeFree := gVariantTypeFree
	oldVarGetChild := gVariantGetChildValue
	oldVarGetStr := gVariantGetString
	oldVarGetUint32 := gVariantGetUint32
	oldVarUnref := gVariantUnref
	oldFDListNew := gUnixFDListNew
	oldFDListAppend := gUnixFDListAppend
	oldFree := gFree
	oldErrNew := gErrorNewLiteral
	oldErrFree := gErrorFree

	t.Cleanup(func() {
		sessionBus = oldSessionBus
		cbPortalSignal = oldCB
		portalRegistered, portalListening = oldReg, oldListen
		portalRequests = oldRequests
		portalTokens = oldTokens
		theBackend = oldBackend

		gBusGetSync = oldBusGetSync
		gDBusConnectionGetUniqueName = oldUniqueName
		gDBusConnectionSignalSubscribe = oldSignalSub
		gDBusConnectionCallSync = oldCallSync
		gDBusConnectionCallWithUnixFDListSync = oldCallFDSync
		gAppInfoLaunchDefaultForURI = oldLaunchDefault
		gAppInfoGetDefaultForURIScheme = oldSchemeApp
		gAppInfoGetDefaultForType = oldTypeApp
		gdkDisplayGetDefault = oldDisplayDefault
		gdkDisplayGetAppLaunchContext = oldLaunchCtx
		gAppLaunchContextGetStartupID = oldStartupID
		gAppLaunchContextLaunchFailed = oldLaunchFailed
		gObjectUnref = oldObjUnref
		gFileNewForPath = oldFileNew
		gFileGetURI = oldFileGetURI
		gFilenameFromURI = oldFilenameFromURI

		gVariantNewString = oldVarStr
		gVariantNewHandle = oldVarHandle
		gVariantNewTuple = oldVarTuple
		gVariantNewArray = oldVarArray
		gVariantNewDictEntry = oldVarDictEntry
		gVariantNewVariant = oldVarVariant
		gVariantTypeNew = oldVarTypeNew
		gVariantTypeFree = oldVarTypeFree
		gVariantGetChildValue = oldVarGetChild
		gVariantGetString = oldVarGetStr
		gVariantGetUint32 = oldVarGetUint32
		gVariantUnref = oldVarUnref
		gUnixFDListNew = oldFDListNew
		gUnixFDListAppend = oldFDListAppend
		gFree = oldFree
		gErrorNewLiteral = oldErrNew
		gErrorFree = oldErrFree
	})

	// Keep C-strings alive for the duration of the test so goStr() reads safely.
	var pinned [][]byte
	cstr := func(s string) ptr {
		b := append([]byte(s), 0)
		pinned = append(pinned, b)
		return ptr(unsafe.Pointer(&b[0]))
	}
	uniqueName := append([]byte(":1.42"), 0)

	var (
		dbusMethods    []string
		fdMethods      []string
		directURIs     []string
		failedTokens   []string
		unreffedObjs   []ptr
		portalErr      error
		responseCode   uint32
		nextHandlePath string
		directOK       bool
	)

	reset := func() {
		sessionBus = 0x100
		cbPortalSignal = 0x200
		portalRegistered = true // skip Registry.Register in unit tests
		portalListening = false
		portalRequests = map[string]func(code uint32, results ptr){}
		portalTokens = 0
		theBackend = nil

		dbusMethods = nil
		fdMethods = nil
		directURIs = nil
		failedTokens = nil
		unreffedObjs = nil
		portalErr = nil
		responseCode = 0
		nextHandlePath = ""
		directOK = true
	}

	gDBusConnectionGetUniqueName = func(conn ptr) ptr { return ptr(unsafe.Pointer(&uniqueName[0])) }
	gDBusConnectionSignalSubscribe = func(conn ptr, sender, iface, member, path, arg0 *byte, flags int32, cb ptr, data ptr, free ptr) uint32 {
		return 1
	}
	gVariantNewString = func(s *byte) ptr { return 0x300 }
	gVariantNewHandle = func(v int32) ptr { return 0x301 }
	gVariantNewTuple = func(children unsafe.Pointer, n uintptr) ptr { return 0x302 }
	gVariantNewArray = func(typ ptr, children unsafe.Pointer, n uintptr) ptr { return 0x303 }
	gVariantNewDictEntry = func(key, value ptr) ptr { return 0x304 }
	gVariantNewVariant = func(v ptr) ptr { return 0x305 }
	gVariantTypeNew = func(s *byte) ptr { return 0x306 }
	gVariantTypeFree = func(typ ptr) {}
	gVariantGetChildValue = func(v ptr, i uintptr) ptr { return 0x400 + i }
	gVariantGetString = func(v ptr, length *uintptr) ptr { return cstr(nextHandlePath) }
	gVariantGetUint32 = func(v ptr) uint32 { return responseCode }
	gVariantUnref = func(v ptr) {}
	gFree = func(p ptr) {}
	gErrorFree = func(e ptr) {}

	gdkDisplayGetDefault = func() ptr { return 0x500 }
	gdkDisplayGetAppLaunchContext = func(d ptr) ptr { return 0x501 }
	gAppInfoGetDefaultForURIScheme = func(scheme *byte) ptr { return 0x502 }
	gAppInfoGetDefaultForType = func(ct *byte, mustSupportURIs bool) ptr { return 0x503 }
	gAppLaunchContextGetStartupID = func(ctx, info, files ptr) ptr { return cstr("kwin-99") }
	gAppLaunchContextLaunchFailed = func(ctx ptr, id *byte) {
		failedTokens = append(failedTokens, goStr(ptr(unsafe.Pointer(id))))
	}
	gObjectUnref = func(obj ptr) { unreffedObjs = append(unreffedObjs, obj) }

	gFileNewForPath = func(path *byte) ptr { return 0x600 }
	gFileGetURI = func(file ptr) ptr { return cstr("file:///tmp/sample.md") }
	gFilenameFromURI = func(uri string, hostname, gerr ptr) ptr {
		if len(uri) > len("file://") {
			return cstr(uri[len("file://"):])
		}
		return 0
	}

	gUnixFDListNew = func() ptr { return 0x700 }
	gUnixFDListAppend = func(list ptr, fd int32, err *ptr) int32 { return 0 }

	fakeErrMsg := append([]byte("mock error"), 0)
	type fakeGError struct {
		domain  uint32
		code    int32
		message ptr
	}
	fakeGerr := fakeGError{domain: 1, code: 1, message: ptr(unsafe.Pointer(&fakeErrMsg[0]))}
	gErrPtr := func() ptr { return ptr(unsafe.Pointer(&fakeGerr)) }

	gDBusConnectionCallSync = func(conn ptr, name, path, iface, method *byte, params, replyType ptr, flags, timeout int32, cancellable ptr, err *ptr) ptr {
		m := goStr(ptr(unsafe.Pointer(iface))) + "." + goStr(ptr(unsafe.Pointer(method)))
		dbusMethods = append(dbusMethods, m)
		if portalErr != nil {
			if err != nil {
				*err = gErrPtr()
			}
			return 0
		}
		return 0x800
	}
	gDBusConnectionCallWithUnixFDListSync = func(conn ptr, name, path, iface, method *byte, params, replyType ptr, flags, timeout int32, fdList ptr, outFDList *ptr, cancellable ptr, err *ptr) ptr {
		m := goStr(ptr(unsafe.Pointer(iface))) + "." + goStr(ptr(unsafe.Pointer(method)))
		fdMethods = append(fdMethods, m)
		if portalErr != nil {
			if err != nil {
				*err = gErrPtr()
			}
			return 0
		}
		return 0x801
	}
	gAppInfoLaunchDefaultForURI = func(uri *byte, ctx ptr, err *ptr) bool {
		directURIs = append(directURIs, goStr(ptr(unsafe.Pointer(uri))))
		if !directOK && err != nil {
			*err = gErrPtr()
		}
		return directOK
	}

	t.Run("OpenExternal https uses OpenURI portal", func(t *testing.T) {
		reset()
		nextHandlePath = "/org/freedesktop/portal/desktop/request/1_42/mygo1"
		if err := (shell{}).OpenExternal("https://example.com/page"); err != nil {
			t.Fatalf("OpenExternal: %v", err)
		}
		if !slices.Equal(dbusMethods, []string{openURIPortal + ".OpenURI"}) {
			t.Fatalf("dbus methods = %v", dbusMethods)
		}
		if len(directURIs) != 0 {
			t.Fatalf("unexpected direct fallback: %v", directURIs)
		}
		// Successful Response (0) does not fall back.
		responseCode = 0
		portalSignal(0, 0, cstr(nextHandlePath), 0, cstr("Response"), 1, 0)
		if len(directURIs) != 0 {
			t.Fatalf("unexpected fallback on success: %v", directURIs)
		}
	})

	t.Run("OpenURI user cancel does not fall back, error falls back", func(t *testing.T) {
		reset()
		nextHandlePath = "/org/freedesktop/portal/desktop/request/1_42/mygo1"
		if err := (shell{}).OpenExternal("https://example.com/cancel"); err != nil {
			t.Fatalf("OpenExternal: %v", err)
		}
		responseCode = 1
		portalSignal(0, 0, cstr(nextHandlePath), 0, cstr("Response"), 1, 0)
		if len(directURIs) != 0 {
			t.Fatalf("user cancel triggered fallback: %v", directURIs)
		}

		nextHandlePath = "/org/freedesktop/portal/desktop/request/1_42/mygo2"
		if err := (shell{}).OpenExternal("https://example.com/fail"); err != nil {
			t.Fatalf("OpenExternal: %v", err)
		}
		responseCode = 2
		portalSignal(0, 0, cstr(nextHandlePath), 0, cstr("Response"), 1, 0)
		if !slices.Equal(directURIs, []string{"https://example.com/fail"}) {
			t.Fatalf("expected fallback on portal failure, got %v", directURIs)
		}
	})

	t.Run("synchronous portal error cancels token and falls back", func(t *testing.T) {
		reset()
		portalErr = errors.New("no portal")
		if err := (shell{}).OpenExternal("https://example.com/noportal"); err != nil {
			t.Fatalf("OpenExternal fallback failed: %v", err)
		}
		if !slices.Equal(failedTokens, []string{"kwin-99"}) {
			t.Fatalf("failed tokens = %v", failedTokens)
		}
		if !slices.Equal(directURIs, []string{"https://example.com/noportal"}) {
			t.Fatalf("direct URIs = %v", directURIs)
		}
		if len(portalRequests) != 0 {
			t.Fatalf("leaked pending portalRequests: %d", len(portalRequests))
		}
	})

	t.Run("OpenPath and file URI use OpenFile with UnixFDList", func(t *testing.T) {
		reset()
		p := filepath.Join(t.TempDir(), "doc.md")
		if err := os.WriteFile(p, []byte("# hi"), 0o644); err != nil {
			t.Fatal(err)
		}
		nextHandlePath = "/org/freedesktop/portal/desktop/request/1_42/mygo1"
		if err := (shell{}).OpenPath(p); err != nil {
			t.Fatalf("OpenPath: %v", err)
		}
		if !slices.Equal(fdMethods, []string{openURIPortal + ".OpenFile"}) {
			t.Fatalf("fd methods = %v", fdMethods)
		}
		if !slices.Contains(unreffedObjs, ptr(0x700)) {
			t.Fatalf("expected fdList (0x700) to be unreffed, got %v", unreffedObjs)
		}

		reset()
		nextHandlePath = "/org/freedesktop/portal/desktop/request/1_42/mygo1"
		if err := (shell{}).OpenExternal("file://" + p); err != nil {
			t.Fatalf("OpenExternal file URI: %v", err)
		}
		if !slices.Equal(fdMethods, []string{openURIPortal + ".OpenFile"}) {
			t.Fatalf("expected OpenFile for file:// URI, got %v", fdMethods)
		}
	})

	t.Run("OpenPath on missing file falls back directly", func(t *testing.T) {
		reset()
		directOK = false
		err := (shell{}).OpenPath("/nonexistent/path/file.md")
		if err == nil {
			t.Fatal("expected error from direct fallback")
		}
		if len(fdMethods) != 0 {
			t.Fatalf("unexpected OpenFile call for missing path: %v", fdMethods)
		}
	})

	t.Run("portal uninitialized falls back directly", func(t *testing.T) {
		reset()
		cbPortalSignal = 0
		if err := (shell{}).OpenExternal("https://example.com/noinit"); err != nil {
			t.Fatalf("OpenExternal: %v", err)
		}
		if len(dbusMethods) != 0 {
			t.Fatalf("unexpected dbus call when cbPortalSignal == 0: %v", dbusMethods)
		}
		if !slices.Equal(directURIs, []string{"https://example.com/noinit"}) {
			t.Fatalf("direct URIs = %v", directURIs)
		}
	})
}
