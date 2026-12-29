; The app registers this notification AppUserModelID (with its toast click
; activator) on each start; the uninstaller removes it.
!macro customUnInstall
  DeleteRegKey HKCU "Software\Classes\AppUserModelId\app.hu-ja-ja.bitcraft-monitor"
!macroend

; Remove BitCraft's Steam launch option while the app is still present so it
; never points at a deleted executable. This is a no-op when Steam is closed
; and auto-launch is not set. If Steam cannot be closed, stop the uninstall
; instead of deleting the app behind a launch option that points at it.
!macro customUnInstallBefore
  bitcraft_remove_loop:
    ExecWait '"$INSTDIR\BitCraft Monitor.exe" --remove-steam-launch' $0
    StrCmp $0 0 bitcraft_remove_done
    IfSilent bitcraft_remove_abort
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "SteamとBitCraftを完全に終了してから「再試行」を押してください。「キャンセル」を選ぶとアンインストールを中止します。$\n$\nClose Steam and BitCraft completely, then choose Retry. Cancel stops the uninstall." IDRETRY bitcraft_remove_loop IDCANCEL bitcraft_remove_abort
  bitcraft_remove_abort:
    SetErrorLevel 1
    Quit
  bitcraft_remove_done:
!macroend
