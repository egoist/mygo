//go:build windows && (amd64 || arm64)

package windows

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// A page's file chooser on Windows: WebView2 exposes no native file chooser
// delegate, so when a page has Page.OnFileChooser listeners we enable CDP's
// Page.setInterceptFileChooserDialog on the main session (main document and
// same-process iframes) and subscribe to Page.fileChooserOpened.
//
// Answering with files calls DOM.setFileInputFiles, which binds the paths
// directly on disk without reading bytes into Go or JS memory. Answering
// with Default opens MyGo's own ShowOpenDialog off WebView2's COM callback
// stack and writes the chosen paths back through DOM.setFileInputFiles,
// guarding against navigation or window close while the dialog is open.
// Answering with Cancel leaves the input unchanged without calling
// DOM.setFileInputFiles (so any prior selection is kept, though Chromium
// does not fire a DOM cancel event).

// setFileChooserInterceptHook is (*window).setFileChooserIntercept once
// LinkFileChoosers linked it.
var setFileChooserInterceptHook func(*window, bool)

// LinkFileChoosers links the code of pages' file choosers, when the app
// first listens to them (Page.OnFileChooser).
func LinkFileChoosers() {
	if !webViewBuilt {
		return
	}
	setFileChooserInterceptHook = (*window).setFileChooserIntercept
}

// SetFileChooserIntercept toggles CDP file chooser interception for w's
// page (platform.FileChooserPage).
func (w *window) SetFileChooserIntercept(enabled bool) {
	if setFileChooserInterceptHook != nil {
		setFileChooserInterceptHook(w, enabled)
	}
}

func (w *window) setFileChooserIntercept(enabled bool) {
	w.fileChooserIntercept = enabled
	w.withWebView(w.syncFileChooserIntercept)
}

func (w *window) syncFileChooserIntercept() {
	if w.closed || w.webview == 0 || w.fileChooserIntercept == w.fileChooserActive {
		return
	}
	if w.fileChooserIntercept {
		if !w.fileChooserSubscribed {
			var receiver uintptr
			if hr := comCall(w.webview, wvGetDevToolsProtocolEventReceiver, uintptr(unsafe.Pointer(u16("Page.fileChooserOpened"))), uintptr(unsafe.Pointer(&receiver))); failed(hr) || receiver == 0 {
				log.Print(hresultError("subscribing to Page.fileChooserOpened", hr))
				return
			}
			var tok int64
			withHandler(w.fileChooserOpened, func(h uintptr) uintptr {
				return comCall(receiver, cdpReceiverAddEventReceived, h, uintptr(unsafe.Pointer(&tok)))
			})
			release(receiver)
			w.fileChooserSubscribed = true
		}
		logFailure := func(_ string, err error) {
			if err != nil {
				log.Printf("mygo: file chooser: %v", err)
			}
		}
		w.devtools("Page.enable", "{}", logFailure)
		w.devtools("Page.setInterceptFileChooserDialog", `{"enabled":true}`, logFailure)
		w.fileChooserActive = true
		return
	}
	// Never call Page.disable: webview_keys.go also relies on Page.enable.
	w.devtools("Page.setInterceptFileChooserDialog", `{"enabled":false}`, nil)
	w.fileChooserActive = false
}

func (w *window) fileChooserOpened(_, args uintptr) {
	var p uintptr
	if failed(comCall(args, cdpEventArgsGetParameterObjectAsJSON, uintptr(unsafe.Pointer(&p)))) {
		return
	}
	var ev struct {
		Mode          string `json:"mode"`
		BackendNodeID int    `json:"backendNodeId"`
	}
	if json.Unmarshal([]byte(takeWstr(p)), &ev) != nil || ev.BackendNodeID == 0 {
		return
	}
	multiple := ev.Mode == "selectMultiple"
	w.fileChooserGen++
	gen := w.fileChooserGen
	w.devtools("DOM.describeNode", fmt.Sprintf(`{"backendNodeId":%d}`, ev.BackendNodeID), func(res string, err error) {
		if w.closed || w.webview == 0 || w.fileChooserGen != gen {
			return
		}
		var dirs bool
		var accept string
		if err == nil {
			dirs, accept = parseFileInputNode(res)
		}
		w.dispatchFileChooser(ev.BackendNodeID, gen, multiple, dirs, accept)
	})
}

func (w *window) dispatchFileChooser(backendNodeID int, gen uint64, multiple, dirs bool, accept string) {
	resp := w.h.FileChooser(platform.FileChooserRequest{
		Multiple:    multiple,
		Directories: dirs,
	})
	if w.closed || w.webview == 0 || w.fileChooserGen != gen {
		return
	}
	switch resp.Decision {
	case platform.FileChooserFiles:
		w.setFileInputFiles(backendNodeID, resp.Paths)
	case platform.FileChooserCancel:
		// Do not call DOM.setFileInputFiles([]): clearing the input would
		// discard any prior selection and fire a change event.
	default:
		// Open the modal file dialog off WebView2's COM callback stack.
		w.b.post(func() {
			if w.closed || w.webview == 0 || w.fileChooserGen != gen {
				return
			}
			opts := &platform.OpenDialogOptions{
				OpenFiles:       !dirs,
				OpenDirectories: dirs,
				Multiple:        multiple,
			}
			if !dirs {
				opts.Filters = acceptFilters(accept)
			}
			w.b.Dialogs().ShowOpenDialog(w.top(), opts, func(paths []string, err error) {
				if err != nil || len(paths) == 0 || w.closed || w.webview == 0 || w.fileChooserGen != gen {
					return
				}
				w.setFileInputFiles(backendNodeID, paths)
			})
		})
	}
}

func (w *window) setFileInputFiles(backendNodeID int, paths []string) {
	payload, err := json.Marshal(struct {
		Files         []string `json:"files"`
		BackendNodeID int      `json:"backendNodeId"`
	}{
		Files:         paths,
		BackendNodeID: backendNodeID,
	})
	if err != nil {
		return
	}
	w.devtools("DOM.setFileInputFiles", string(payload), func(_ string, err error) {
		if err != nil {
			log.Printf("mygo: file chooser: %v", err)
		}
	})
}

func parseFileInputNode(res string) (directories bool, accept string) {
	var out struct {
		Node struct {
			Attributes []string `json:"attributes"`
		} `json:"node"`
	}
	if json.Unmarshal([]byte(res), &out) != nil {
		return false, ""
	}
	attrs := out.Node.Attributes
	for i := 0; i+1 < len(attrs); i += 2 {
		switch {
		case strings.EqualFold(attrs[i], "webkitdirectory"):
			directories = true
		case strings.EqualFold(attrs[i], "accept"):
			accept = attrs[i+1]
		}
	}
	return directories, accept
}

func acceptFilters(accept string) []platform.FileFilter {
	var exts, mimes []string
	for part := range strings.SplitSeq(accept, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
			continue
		case strings.HasPrefix(part, "."):
			if ext := strings.TrimPrefix(part, "."); ext != "" {
				exts = append(exts, ext)
			}
		case strings.Contains(part, "/"):
			mimes = append(mimes, part)
		}
	}
	if len(exts) == 0 && len(mimes) == 0 {
		return nil
	}
	return []platform.FileFilter{
		{Name: accept, Extensions: exts, MIMETypes: mimes},
		{Name: "*.*", Extensions: []string{"*"}},
	}
}
