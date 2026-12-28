package main

import "github.com/egoist/mygo/internal/toastid"

// A toast may launch the app after exit, so only uninstall removes the
// protocol. A moved installation or a replacement handler must survive.
func nsisUnregisterToasts(c *Config, exe string) string {
	app, class := toastid.Identity(c.Identifier)
	key := nsisString(`Software\Classes\AppUserModelId\` + app)
	scheme := `Software\Classes\` + app
	path := `$INSTDIR\` + nsisEscape(exe)
	return `  Push $0
  Push $1
  StrCpy $1 0
  IfErrors 0 +2
  StrCpy $1 1
  ReadRegStr $0 HKCU ` + key + ` "MyGoExecutable"
  StrCmp $0 "` + path + `" 0 toastDone
  ReadRegStr $0 HKCU ` + key + ` "CustomActivator"
  StrCmp $0 "{` + class + `}" 0 toastDone
  ReadRegStr $0 HKCU ` + nsisString(scheme+`\shell\open\command`) + ` ""
  StrCmp $0 "$\"` + path + `$\" -- mygo-toast $\"%1$\"" 0 toastIdentity
  DeleteRegKey HKCU ` + nsisString(scheme) + `
toastIdentity:
  DeleteRegKey HKCU ` + key + `
  Delete "$LOCALAPPDATA\` + app + `\ToastActions\*.toast"
  RMDir "$LOCALAPPDATA\` + app + `\ToastActions"
toastDone:
  ClearErrors
  StrCmp $1 0 +2
  SetErrors
  Pop $1
  Pop $0
`
}
