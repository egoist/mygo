package terminal

import "syscall"

// leaveConsole takes this process off its console, whose end then passes it by.
func leaveConsole() { syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole").Call() }
