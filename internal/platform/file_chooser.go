package platform

// FileChooserRequest describes a page's request to choose files for an
// <input type="file"> element (WindowHandler.FileChooser).
type FileChooserRequest struct {
	// Multiple is true when the input allows choosing more than one file
	// (<input type="file" multiple>).
	Multiple bool
	// Directories is true when the input allows choosing directories
	// (such as <input type="file" webkitdirectory>). macOS and Windows
	// report it; WebKitGTK exposes no API for it and leaves it false.
	Directories bool
}

// FileChooserDecision tells the backend how to answer a file chooser
// request.
type FileChooserDecision int

const (
	// FileChooserDefault shows the system file chooser dialog.
	FileChooserDefault FileChooserDecision = iota
	// FileChooserFiles supplies Paths directly to the file input.
	FileChooserFiles
	// FileChooserCancel cancels the file chooser without showing a dialog.
	FileChooserCancel
)

// FileChooserResponse answers a FileChooserRequest.
type FileChooserResponse struct {
	Decision FileChooserDecision
	Paths    []string
}

// FileChooserPage is a Page whose backend toggles file chooser interception
// on demand (Windows WebView2 through the DevTools protocol). Apart from
// Page, so that only apps calling Page.OnFileChooser link it.
type FileChooserPage interface {
	SetFileChooserIntercept(enabled bool)
}
