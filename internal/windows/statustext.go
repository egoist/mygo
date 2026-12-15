//go:build windows && (amd64 || arm64)

package windows

// statusText returns the reason text http.StatusText(status) gave, for
// the codes CreateWebResourceResponse is answered with here: net/http
// would link an HTTP client into what package ui links (it links this
// backend), as internal/linux already avoids it, and the same texts
// http.StatusText gives. Other codes give "", as http.StatusText does
// for a code it does not know.
func statusText(status int) string {
	switch status {
	case 200:
		return "OK"
	case 204:
		return "No Content"
	case 301:
		return "Moved Permanently"
	case 302:
		return "Found"
	case 303:
		return "See Other"
	case 307:
		return "Temporary Redirect"
	case 308:
		return "Permanent Redirect"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 500:
		return "Internal Server Error"
	case 501:
		return "Not Implemented"
	case 502:
		return "Bad Gateway"
	case 503:
		return "Service Unavailable"
	case 504:
		return "Gateway Timeout"
	}
	return ""
}
