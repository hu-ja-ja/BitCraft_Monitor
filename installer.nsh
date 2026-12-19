; The app registers this notification AppUserModelID (with its toast click
; activator) on each start; the uninstaller removes it.
!macro customUnInstall
  DeleteRegKey HKCU "Software\Classes\AppUserModelId\app.hu-ja-ja.bitcraft-monitor"
!macroend
