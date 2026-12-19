; The Windows installer. installer.sh --sign defines SIGN_SCRIPT: NSIS then has
; sign.ps1 sign the uninstaller before embedding it and keep a copy at
; SIGNED_UNINSTALLER for verify-installer.ps1; installer.sh signs this
; installer afterwards. Without it the installer and uninstaller are unsigned.
Unicode true
RequestExecutionLevel admin
SetCompressor /SOLID lzma
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"
!include "nsDialogs.nsh"
!ifndef APPDIR
 !error "APPDIR must name the packaged Windows app"
!endif
!ifndef VERSION
 !define VERSION "development"
!endif
!ifndef OUTPUT
 !error "OUTPUT must name the installer file"
!endif
Name "WatchMyMedia"
!ifndef CI_SERVER_HOST
 !define CI_SERVER_HOST "false"
!endif
!if "${CI_SERVER_HOST}" == "true"
 VIProductVersion "0.0.0.0"
 VIAddVersionKey /LANG=1033 "ProductName" "WatchMyMedia (CI host validation only)"
 VIAddVersionKey /LANG=1033 "FileDescription" "WatchMyMedia CI host validation installer"
 VIAddVersionKey /LANG=1033 "FileVersion" "development"
 VIAddVersionKey /LANG=1033 "LegalCopyright" "Eldwick Software LLC"
!endif
!ifdef SIGN_SCRIPT
 !if "${CI_SERVER_HOST}" == "true"
  !error "CI-only installers are never signed"
 !endif
 !ifndef SIGNED_UNINSTALLER
  !error "SIGNED_UNINSTALLER must name where to keep the signed uninstaller"
 !endif
 !uninstfinalize 'pwsh -NoProfile -NonInteractive -File "${SIGN_SCRIPT}" -Path "%1" -KeepCopy "${SIGNED_UNINSTALLER}"' = 0
!endif
OutFile "${OUTPUT}"
InstallDir "$PROGRAMFILES64\WatchMyMedia"
InstallDirRegKey HKLM "Software\WatchMyMedia" "InstallLocation"
ShowInstDetails show
ShowUninstDetails show
Var StartAtLogin
Var StartCheck
; StartMode: 0 only when the app is opened, 1 at sign-in (the default), 2 as
; the Windows service before anyone signs in (/SERVICE, or kept on update).
Var StartMode
Var ServiceInstalled
; The worker's service: a PC that converts for a server elsewhere, before
; anyone signs in. It runs this app and the worker from these files.
Var WorkerInstalled
Var RadioLogin
Var RadioService
Var RadioOpen
Var ServiceNote
Var WelcomeText
Var FinishText
Var UninstallText
Var DeleteData
Var DeleteCheck
!define MUI_ABORTWARNING
!define MUI_ICON "../brand/export/windows/watchmymedia.ico"
!define MUI_UNICON "../brand/export/windows/watchmymedia.ico"
!define MUI_WELCOMEPAGE_TEXT "$WelcomeText"
!define MUI_FINISHPAGE_TEXT "$FinishText"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
Page custom StartupPage StartupLeave
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open WatchMyMedia"
!define MUI_FINISHPAGE_RUN_FUNCTION StartApp
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.DataPage un.DataLeave
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
 ${IfNot} ${RunningX64}
  MessageBox MB_ICONSTOP "WatchMyMedia requires Windows 11 25H2 or later on an x64 PC.$\r$\n$\r$\nUpdate Windows or use a supported PC to run the desktop app." /SD IDOK
  SetErrorLevel 1633
  Quit
 ${EndIf}
 ; One policy implementation: run the packaged tray's headless native check
 ; before touching an existing installation, firewall, registry or user data.
 InitPluginsDir
 SetOutPath "$PLUGINSDIR"
 File /oname=platform-check.exe "${APPDIR}\WatchMyMedia.exe"
 ClearErrors
 ExecWait '"$PLUGINSDIR\platform-check.exe" -check-platform' $0
 ${If} ${Errors}
  StrCpy $0 1633
 ${EndIf}
 ${If} $0 != 0
  MessageBox MB_ICONSTOP "WatchMyMedia requires Windows 11 25H2 or later on an x64 PC.$\r$\n$\r$\nUpdate Windows or use a supported PC to run the desktop app." /SD IDOK
  SetErrorLevel 1633
  Quit
 ${EndIf}
 SetRegView 64
 SetShellVarContext all
 StrCpy $StartAtLogin 1
 StrCpy $StartMode 1
 StrCpy $WelcomeText "WatchMyMedia runs your media server from the notification area.$\r$\n$\r$\nAn update stops playback while files are replaced. Your library and settings stay in your Windows user account."
 StrCpy $FinishText "WatchMyMedia has been installed on this PC."
 ; An installed service keeps its choice: an update stops it, replaces the
 ; files and starts it again, with no Startup page.
 StrCpy $WorkerInstalled 0
 ReadRegStr $0 HKLM "SYSTEM\CurrentControlSet\Services\WatchMyMediaWorker" "ImagePath"
 ${If} $0 != ""
  StrCpy $WorkerInstalled 1
  StrCpy $WelcomeText "WatchMyMedia converts video for your server as a Windows service.$\r$\n$\r$\nThe worker will stop while the files are updated and start again by itself. Its plays move to another machine meanwhile."
 ${EndIf}
 StrCpy $ServiceInstalled 0
 ReadRegStr $0 HKLM "SYSTEM\CurrentControlSet\Services\WatchMyMedia" "ImagePath"
 ${If} $0 != ""
  StrCpy $ServiceInstalled 1
  StrCpy $StartMode 2
  StrCpy $WelcomeText "WatchMyMedia runs your media server as a Windows service.$\r$\n$\r$\nThe server will stop while the files are updated and start again by itself as a service. Playback stops for about a minute."
 ${Else}
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/SERVICE" $1
  ${IfNot} ${Errors}
   StrCpy $StartMode 2
  ${EndIf}
 ${EndIf}
FunctionEnd
Function StartupPage
 ${If} $ServiceInstalled == 1
  Abort
 ${EndIf}
 nsDialogs::Create 1018
 Pop $0
 ${NSD_CreateLabel} 0 0 100% 12u "When should the server start?"
 Pop $0
 ${NSD_CreateFirstRadioButton} 0 16u 100% 10u "When I sign in"
 Pop $RadioLogin
 ${NSD_CreateLabel} 12u 27u 95% 10u "The server runs while you're signed in to this PC. This is how it works today."
 Pop $0
 ${NSD_CreateRadioButton} 0 41u 100% 10u "Before anyone signs in"
 Pop $RadioService
 ${NSD_CreateLabel} 12u 52u 95% 18u "Windows runs the server as a service, so it's up after a restart or an update even when nobody signs in."
 Pop $0
 ${NSD_CreateRadioButton} 0 73u 100% 10u "Only when I open WatchMyMedia"
 Pop $RadioOpen
 ${NSD_CreateLabel} 12u 84u 95% 10u "Nothing starts by itself."
 Pop $0
 ${NSD_CreateLabel} 12u 98u 95% 42u "Windows makes an account for it, WatchMyMedia, that nobody signs in to. It can read only the folders it's given. Your library and settings move from your Windows account to C:\ProgramData\WatchMyMedia. Folders on another computer or a NAS need their \\computer\share path and a sign-in for that share: drive letters like Z: aren't seen by a service."
 Pop $ServiceNote
 ${NSD_OnClick} $RadioLogin StartupChoice
 ${NSD_OnClick} $RadioService StartupChoice
 ${NSD_OnClick} $RadioOpen StartupChoice
 ${If} $StartMode == 2
  ${NSD_Check} $RadioService
 ${ElseIf} $StartMode == 0
  ${NSD_Check} $RadioOpen
 ${Else}
  ${NSD_Check} $RadioLogin
 ${EndIf}
 Call StartupChoice
 nsDialogs::Show
FunctionEnd
Function StartupChoice
 Pop $0 ; the radio clicked, when called from a click
 ${NSD_GetState} $RadioService $1
 ${If} $1 == ${BST_CHECKED}
  ShowWindow $ServiceNote ${SW_SHOW}
 ${Else}
  ShowWindow $ServiceNote ${SW_HIDE}
 ${EndIf}
FunctionEnd
Function StartupLeave
 ${NSD_GetState} $RadioService $0
 ${NSD_GetState} $RadioOpen $1
 ${If} $0 == ${BST_CHECKED}
  StrCpy $StartMode 2
 ${ElseIf} $1 == ${BST_CHECKED}
  StrCpy $StartMode 0
 ${Else}
  StrCpy $StartMode 1
 ${EndIf}
FunctionEnd
Function StartApp
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -desktop-action start' $1
 ${If} $1 != 0
  MessageBox MB_ICONEXCLAMATION "Windows could not open WatchMyMedia as the desktop user. Start it from the Start menu after closing this installer." /SD IDOK
 ${EndIf}
FunctionEnd
Section "WatchMyMedia" Main
 SetRegView 64
 SetShellVarContext all
 IfFileExists "$INSTDIR\WatchMyMedia.exe" 0 stopped
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -desktop-action stop' $0
  ${If} $0 != 0
   MessageBox MB_ICONSTOP "Could not stop WatchMyMedia. Quit the app in each signed-in user's notification area, then run the installer again." /SD IDOK
   SetErrorLevel 1
   Abort
  ${EndIf}
  ; The service runs the server from these files: stop it to replace them.
  ${If} $ServiceInstalled == 1
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service stop' $0
   ${If} $0 != 0
    MessageBox MB_ICONSTOP "Could not stop the WatchMyMedia service. Stop it in the app's menu or in Services, then run the installer again." /SD IDOK
    SetErrorLevel 1
    Abort
   ${EndIf}
  ${EndIf}
  ${If} $WorkerInstalled == 1
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service worker-stop' $0
   ${If} $0 != 0
    MessageBox MB_ICONSTOP "Could not stop the WatchMyMedia worker service. Stop it in Services, then run the installer again." /SD IDOK
    SetErrorLevel 1
    Abort
   ${EndIf}
  ${EndIf}
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -check-install-idle' $0
  ${If} $0 != 0
   MessageBox MB_ICONSTOP "WatchMyMedia is still running in another Windows session. Quit it there before updating." /SD IDOK
   SetErrorLevel 1
   Abort
  ${EndIf}
 stopped:
 SetOutPath "$INSTDIR"
 SetOverwrite on
 ClearErrors
 File "${APPDIR}\WatchMyMedia.exe"
 File "${APPDIR}\watchmymedia-server.exe"
 File "${APPDIR}\ffmpeg.exe"
 File "${APPDIR}\ffprobe.exe"
 File "${APPDIR}\VERSION"
 File "${APPDIR}\FFMPEG-LICENSE.md"
 File "${APPDIR}\WinSparkle.dll"
 File "${APPDIR}\WINSPARKLE-LICENSE.txt"
 File "${APPDIR}\WINSPARKLE-VERSION"
 ${If} ${Errors}
  MessageBox MB_ICONSTOP "Windows could not replace the application files. Close WatchMyMedia in every signed-in session and run the installer again. Your library data has been kept." /SD IDOK
  SetErrorLevel 1
  Abort
 ${EndIf}
 WriteUninstaller "$INSTDIR\uninstall.exe"
 WriteRegStr HKLM "Software\WatchMyMedia" "InstallLocation" "$INSTDIR"
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "DisplayName" "WatchMyMedia"
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "DisplayVersion" "${VERSION}"
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "Publisher" "Eldwick Software LLC"
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "UninstallString" '$\"$INSTDIR\uninstall.exe$\"'
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "QuietUninstallString" '$\"$INSTDIR\uninstall.exe$\" /S'
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "InstallLocation" "$INSTDIR"
 WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "DisplayIcon" "$INSTDIR\WatchMyMedia.exe"
 WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "NoModify" 1
 WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia" "NoRepair" 1
 CreateDirectory "$SMPROGRAMS\WatchMyMedia"
 CreateShortcut "$SMPROGRAMS\WatchMyMedia\WatchMyMedia.lnk" "$INSTDIR\WatchMyMedia.exe"
 CreateShortcut "$SMPROGRAMS\WatchMyMedia\Uninstall WatchMyMedia.lnk" "$INSTDIR\uninstall.exe"
 ; Program-scoped inbound rules: never allow Public networks.
 nsExec::ExecToStack '"$SYSDIR\netsh.exe" advfirewall firewall delete rule name="WatchMyMedia server"'
 Pop $0
 Pop $1
 nsExec::ExecToStack '"$SYSDIR\netsh.exe" advfirewall firewall add rule name="WatchMyMedia server" dir=in action=allow program="$INSTDIR\watchmymedia-server.exe" protocol=TCP profile=private,domain'
 Pop $0
 Pop $1
 ${If} $0 != 0
  MessageBox MB_ICONEXCLAMATION "Windows could not add the private-network firewall rule. Other devices may not reach the server until the rule is added." /SD IDOK
 ${EndIf}
 ; The service: an update brings it up to date with its data and port and
 ; starts it; a new choice of it moves the desktop user's server into it.
 ${If} $ServiceInstalled == 1
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service install' $0
  ${If} $0 == 0
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service start' $0
  ${EndIf}
  ${If} $0 != 0
   MessageBox MB_ICONEXCLAMATION "The files were updated, but the WatchMyMedia service didn't start again. Choose Start server in the app's menu, or see the logs in C:\ProgramData\WatchMyMedia\Logs." /SD IDOK
  ${EndIf}
  StrCpy $FinishText "The server is running as a service and will start with Windows."
 ${ElseIf} $StartMode == 2
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service switch -from-desktop' $0
  ${If} $0 == 0
   StrCpy $FinishText "The server is running as a service and will start with Windows. Open WatchMyMedia to see it in the notification area."
  ${Else}
   MessageBox MB_ICONEXCLAMATION "Couldn't switch to a service. Nothing was lost: the server runs from your account and starts when you sign in, as before. The logs in C:\ProgramData\WatchMyMedia\Logs say why." /SD IDOK
   StrCpy $StartMode 1
  ${EndIf}
 ${EndIf}
 ; The worker's service: brought up to date and started again.
 ${If} $WorkerInstalled == 1
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service worker-install' $0
  ${If} $0 == 0
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service worker-start' $0
  ${EndIf}
  ${If} $0 != 0
   MessageBox MB_ICONEXCLAMATION "The files were updated, but the WatchMyMedia worker service didn't start again. Choose Try now in the app's menu, or see the logs in C:\ProgramData\WatchMyMedia Worker\Logs." /SD IDOK
  ${EndIf}
 ${EndIf}
 ; Save the choice in the desktop user's registry even if Finish does not
 ; launch the app. With the service, the icon still starts at sign-in for
 ; the person who chose it.
 ${If} $StartMode == 0
  StrCpy $StartAtLogin 0
 ${Else}
  StrCpy $StartAtLogin 1
 ${EndIf}
 IfSilent startupDone
 StrCpy $0 ""
 ${If} $StartAtLogin == 1
  StrCpy $0 "-enable-login"
 ${EndIf}
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -desktop-action startup $0' $1
 ${If} $1 != 0
  MessageBox MB_ICONEXCLAMATION "Windows could not save the startup choice. You can change Start at sign-in from the app's menu." /SD IDOK
 ${EndIf}
 startupDone:
 ; Discovery's UDP rule waits for W0's real Windows mDNS check.
 ${GetParameters} $0
 ${GetOptions} $0 "/START" $1
 ${IfNot} ${Errors}
  Call StartApp
 ${EndIf}
SectionEnd
Function un.onInit
 SetRegView 64
 SetShellVarContext all
 StrCpy $DeleteData 0
 StrCpy $ServiceInstalled 0
 StrCpy $UninstallText "The app, shortcuts and firewall rule will be removed. Your library data, accounts and history are kept unless you choose to delete them below."
 ReadRegStr $0 HKLM "SYSTEM\CurrentControlSet\Services\WatchMyMedia" "ImagePath"
 ${If} $0 != ""
  StrCpy $ServiceInstalled 1
  StrCpy $UninstallText "The app, the WatchMyMedia service and its account (NT SERVICE\WatchMyMedia), shortcuts and firewall rule will be removed. Your library data in C:\ProgramData\WatchMyMedia is kept unless you choose to delete it below; a later install picks it up."
 ${EndIf}
 StrCpy $WorkerInstalled 0
 ReadRegStr $0 HKLM "SYSTEM\CurrentControlSet\Services\WatchMyMediaWorker" "ImagePath"
 ${If} $0 != ""
  StrCpy $WorkerInstalled 1
  StrCpy $UninstallText "$UninstallText The WatchMyMedia worker service is removed too."
 ${EndIf}
FunctionEnd
Function un.DataPage
 nsDialogs::Create 1018
 Pop $0
 ${NSD_CreateLabel} 0 0 100% 35u "$UninstallText"
 Pop $0
 ${NSD_CreateCheckbox} 0 45u 100% 25u "Delete my library data and settings (cannot be undone)"
 Pop $DeleteCheck
 ${NSD_SetState} $DeleteCheck 0
 nsDialogs::Show
FunctionEnd
Function un.DataLeave
 ${NSD_GetState} $DeleteCheck $DeleteData
FunctionEnd
Section "Uninstall"
 SetRegView 64
 SetShellVarContext all
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -desktop-action uninstall' $1
 ${If} $1 != 0
  MessageBox MB_ICONSTOP "Could not stop WatchMyMedia or clear its startup setting. Close the app and try uninstalling again. Your data has been kept." /SD IDOK
  SetErrorLevel 1
  Abort
 ${EndIf}
 ; The service goes; its data stays unless asked.
 ${If} $ServiceInstalled == 1
  ${If} $DeleteData == 1
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service remove -remove-data' $1
  ${Else}
   ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service remove' $1
  ${EndIf}
  ${If} $1 != 0
   MessageBox MB_ICONSTOP "Could not remove the WatchMyMedia service. Stop it in Services and try uninstalling again. Your data has been kept." /SD IDOK
   SetErrorLevel 1
   Abort
  ${EndIf}
 ${EndIf}
 ; The worker's service keeps nothing worth keeping: its key goes with it.
 ${If} $WorkerInstalled == 1
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service worker-remove -remove-data' $1
  ${If} $1 != 0
   MessageBox MB_ICONSTOP "Could not remove the WatchMyMedia worker service. Stop it in Services and try uninstalling again. Your data has been kept." /SD IDOK
   SetErrorLevel 1
   Abort
  ${EndIf}
 ${EndIf}
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -check-install-idle' $1
 ${If} $1 != 0
  MessageBox MB_ICONSTOP "WatchMyMedia is still running in another Windows session. Quit it there before uninstalling." /SD IDOK
  SetErrorLevel 1
  Abort
 ${EndIf}
 ${If} $DeleteData == 1
  ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -desktop-action remove-data' $1
  ${If} $1 != 0
   MessageBox MB_ICONSTOP "Could not remove your data. The application is still installed." /SD IDOK
   SetErrorLevel 1
   Abort
  ${EndIf}
 ${EndIf}
 nsExec::ExecToStack '"$SYSDIR\netsh.exe" advfirewall firewall delete rule name="WatchMyMedia server"'
 Pop $0
 Pop $1
 Delete "$SMPROGRAMS\WatchMyMedia\WatchMyMedia.lnk"
 Delete "$SMPROGRAMS\WatchMyMedia\Uninstall WatchMyMedia.lnk"
 RMDir "$SMPROGRAMS\WatchMyMedia"
 DeleteRegKey HKLM "Software\WatchMyMedia"
 DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia"
 Delete "$INSTDIR\WatchMyMedia.exe"
 Delete "$INSTDIR\watchmymedia-server.exe"
 Delete "$INSTDIR\ffmpeg.exe"
 Delete "$INSTDIR\ffprobe.exe"
 Delete "$INSTDIR\VERSION"
 Delete "$INSTDIR\FFMPEG-LICENSE.md"
 Delete "$INSTDIR\WinSparkle.dll"
 Delete "$INSTDIR\WINSPARKLE-LICENSE.txt"
 Delete "$INSTDIR\WINSPARKLE-VERSION"
 Delete "$INSTDIR\uninstall.exe"
 RMDir "$INSTDIR"
SectionEnd
