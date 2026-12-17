//go:build linux && !android && (amd64 || arm64) && mygo_gtk3

package linux

import "github.com/egoist/mygo/internal/linuxgtk3"

// Under the mygo_gtk3 tag the app runs on internal/linuxgtk3, whose test
// hooks answer the same calls as the GTK 4 backend's. They are forwarded
// here so tests and plugins/automation need not know which backend is
// linked.
type Decorations = linuxgtk3.Decorations
type TestAccessNode = linuxgtk3.TestAccessNode

var TestAccessibility = linuxgtk3.TestAccessibility
var TestAccessibilityPerform = linuxgtk3.TestAccessibilityPerform
var TestActivateAccelerator = linuxgtk3.TestActivateAccelerator
var TestActivateMenuItem = linuxgtk3.TestActivateMenuItem
var TestActivateTray = linuxgtk3.TestActivateTray
var TestAddUserCSS = linuxgtk3.TestAddUserCSS
var TestBackgroundThrottlingOff = linuxgtk3.TestBackgroundThrottlingOff
var TestCancelDataDrag = linuxgtk3.TestCancelDataDrag
var TestChoosePageMenuItem = linuxgtk3.TestChoosePageMenuItem
var TestChoosePopupItem = linuxgtk3.TestChoosePopupItem
var TestClickPage = linuxgtk3.TestClickPage
var TestClickSurface = linuxgtk3.TestClickSurface
var TestCloseMenuBar = linuxgtk3.TestCloseMenuBar
var TestComposeOver = linuxgtk3.TestComposeOver
var TestConnectedFuncs = linuxgtk3.TestConnectedFuncs
var TestDataDragReady = linuxgtk3.TestDataDragReady
var TestDataDragResources = linuxgtk3.TestDataDragResources
var TestDecorations = linuxgtk3.TestDecorations
var TestDefaultURLHandler = linuxgtk3.TestDefaultURLHandler
var TestDismissPageMenu = linuxgtk3.TestDismissPageMenu
var TestDismissPopups = linuxgtk3.TestDismissPopups
var TestDragSurface = linuxgtk3.TestDragSurface
var TestDropFiles = linuxgtk3.TestDropFiles
var TestEndModals = linuxgtk3.TestEndModals
var TestFocusStates = linuxgtk3.TestFocusStates
var TestGTKCriticals = linuxgtk3.TestGTKCriticals
var TestHasRecentItem = linuxgtk3.TestHasRecentItem
var TestHoldClipboardRead = linuxgtk3.TestHoldClipboardRead
var TestHoldKey = linuxgtk3.TestHoldKey
var TestHoveredTitleButtonColor = linuxgtk3.TestHoveredTitleButtonColor
var TestInputPending = linuxgtk3.TestInputPending

type TestKeyboard = linuxgtk3.TestKeyboard

var TestKeyboardState = linuxgtk3.TestKeyboardState
var TestMenuBarState = linuxgtk3.TestMenuBarState
var TestMenuItemEnabled = linuxgtk3.TestMenuItemEnabled
var TestMenuItemIcon = linuxgtk3.TestMenuItemIcon
var TestMenuItemShownEnabled = linuxgtk3.TestMenuItemShownEnabled
var TestMiddleClickSurface = linuxgtk3.TestMiddleClickSurface
var TestMockCaptureDevices = linuxgtk3.TestMockCaptureDevices
var TestModals = linuxgtk3.TestModals
var TestMovePointer = linuxgtk3.TestMovePointer
var TestMoveSurfacePointer = linuxgtk3.TestMoveSurfacePointer
var TestNotifyActive = linuxgtk3.TestNotifyActive
var TestPageGestures = linuxgtk3.TestPageGestures
var TestPageMenu = linuxgtk3.TestPageMenu
var TestPinchPage = linuxgtk3.TestPinchPage
var TestPinchSurface = linuxgtk3.TestPinchSurface
var TestPopupItemEnabled = linuxgtk3.TestPopupItemEnabled
var TestPopups = linuxgtk3.TestPopups
var TestPressButton = linuxgtk3.TestPressButton
var TestPressKeys = linuxgtk3.TestPressKeys
var TestPressMenuBar = linuxgtk3.TestPressMenuBar
var TestPressTitleButton = linuxgtk3.TestPressTitleButton
var TestProgramName = linuxgtk3.TestProgramName
var TestResizeCursor = linuxgtk3.TestResizeCursor
var TestResolvedDark = linuxgtk3.TestResolvedDark
var TestRestoreKeyboard = linuxgtk3.TestRestoreKeyboard
var TestRightClickPage = linuxgtk3.TestRightClickPage
var TestRightClickSurface = linuxgtk3.TestRightClickSurface
var TestSetDroppedFiles = linuxgtk3.TestSetDroppedFiles
var TestSetProgramName = linuxgtk3.TestSetProgramName
var TestSideButton = linuxgtk3.TestSideButton
var TestStartSerializedDrag = linuxgtk3.TestStartSerializedDrag
var TestSurfaceOnScreen = linuxgtk3.TestSurfaceOnScreen
var TestSurrounding = linuxgtk3.TestSurrounding
var TestTitleBarStyle = linuxgtk3.TestTitleBarStyle
var TestTitleButtonBoxes = linuxgtk3.TestTitleButtonBoxes
var TestTitleButtonSizes = linuxgtk3.TestTitleButtonSizes
var TestTitleButtons = linuxgtk3.TestTitleButtons
var TestTrayID = linuxgtk3.TestTrayID
var TestTrayPixmaps = linuxgtk3.TestTrayPixmaps
var TestUsePortalShortcuts = linuxgtk3.TestUsePortalShortcuts
var TestWatchMenuItem = linuxgtk3.TestWatchMenuItem
var TestWheelSurface = linuxgtk3.TestWheelSurface
var TestWindowTitle = linuxgtk3.TestWindowTitle
var TestX11Hints = linuxgtk3.TestX11Hints
var TestX11Primary = linuxgtk3.TestX11Primary
var TestX11Selection = linuxgtk3.TestX11Selection
var TestX11StuckOwner = linuxgtk3.TestX11StuckOwner

type TitleBarStyle = linuxgtk3.TitleBarStyle
type TrayPixmap = linuxgtk3.TrayPixmap
type X11Hints = linuxgtk3.X11Hints
