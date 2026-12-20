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
!ifndef VERSION_NUMERIC
 !define VERSION_NUMERIC "0.0.0.0"
!endif
; The version resource says which version this installs: the app reads its
; ProductVersion before it runs an update, and refuses one that says another.
VIProductVersion "${VERSION_NUMERIC}"
VIFileVersion "${VERSION_NUMERIC}"
VIAddVersionKey /LANG=1033 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=1033 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=1033 "CompanyName" "Eldwick Software LLC"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Eldwick Software LLC"
!if "${CI_SERVER_HOST}" == "true"
 VIAddVersionKey /LANG=1033 "ProductName" "WatchMyMedia (CI host validation only)"
 VIAddVersionKey /LANG=1033 "FileDescription" "WatchMyMedia CI host validation installer"
!else
 VIAddVersionKey /LANG=1033 "ProductName" "WatchMyMedia"
 VIAddVersionKey /LANG=1033 "FileDescription" "WatchMyMedia installer"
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
ShowInstDetails show
ShowUninstDetails show
; StartMode: 1 at sign-in, 2 as the server's Windows service before anyone
; signs in (/SERVICE, or kept on update). The installer asks nothing: the
; app's first launch asks what the PC does, and its Settings how it starts.
Var StartMode
; Updating: the app was installed before, and its choices stay.
Var Updating
Var ServiceInstalled
; The worker's service: a PC that converts for a server elsewhere, before
; anyone signs in. It runs this app and the worker from these files.
Var WorkerInstalled
; What this install stopped or moved aside, for .onInstFailed to put back.
Var StoppedDesktop
Var StoppedServer
Var StoppedWorker
Var MovedAside
; OpenFolder: the PC's users could change the folder installed in, so it
; goes aside whole rather than being closed, and nothing in it starts
; again. Aside is where it went.
Var OpenFolder
Var Aside
; AfterStop is what each stop adds: what stayed stopped, and where the old
; folder is.
Var AfterStop
; WasDir is where WatchMyMedia was installed (InstallLocation); RunsFrom is
; where what this install stops runs from: WasDir when the install moves it
; to another folder, else INSTDIR.
Var WasDir
Var RunsFrom
; Told is what an install that finished says it left, for the update task.
Var Told
; ReasonFile is where a silent install, as the update task runs, writes why
; it stopped (/REASON=): the task keeps it with the installer's code.
Var ReasonFile
Var WelcomeText
Var FinishText
Var UninstallText
Var DeleteData
Var DeleteCheck
; NoLibrary: this PC never ran a server, so its uninstall has no library to
; keep or box to delete one.
Var NoLibrary
!define MUI_ABORTWARNING
!define MUI_ICON "../brand/export/windows/watchmymedia.ico"
!define MUI_UNICON "../brand/export/windows/watchmymedia.ico"
!define MUI_WELCOMEPAGE_TEXT "$WelcomeText"
!define MUI_FINISHPAGE_TEXT "$FinishText"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open WatchMyMedia"
!define MUI_FINISHPAGE_RUN_FUNCTION StartApp
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.DataPage un.DataLeave
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Stop ends an install that can't go on, saying why: in a window, and for
; the update task, which runs it silently, in its /REASON= file.
!macro Stop TEXT
 MessageBox MB_ICONSTOP "${TEXT}$AfterStop" /SD IDOK
 Push "${TEXT}$AfterStop"
 Call Said
 SetErrorLevel 1
 Abort
!macroend
; Tell says what an install that goes on, or finished, left to the person:
; in a window, in its details, and for the update task in its /REASON=
; file, which the task logs once the install has finished.
!macro Tell TEXT
 MessageBox MB_ICONINFORMATION "${TEXT}" /SD IDOK
 DetailPrint "${TEXT}"
 ${If} $Told != ""
  StrCpy $Told "$Told "
 ${EndIf}
 StrCpy $Told "$Told${TEXT}"
 Push "$Told"
 Call Said
!macroend
Function Said
 Exch $0
 ${If} $ReasonFile != ""
  ClearErrors
  FileOpen $9 "$ReasonFile" w
  ${IfNot} ${Errors}
   FileWriteUTF16LE /BOM $9 "$0"
   FileClose $9
  ${EndIf}
 ${EndIf}
 Pop $0
FunctionEnd
; MoveAside renames a file this install replaces to NAME.old, deleting an
; older one first; a file that can't be (another program has it open)
; stops the install, which .onInstFailed undoes.
!macro MoveAside NAME
 ${If} ${FileExists} "$INSTDIR\${NAME}"
  Delete "$INSTDIR\${NAME}.old"
  ClearErrors
  Rename "$INSTDIR\${NAME}" "$INSTDIR\${NAME}.old"
  ${If} ${Errors}
   !insertmacro Stop "Windows could not replace $INSTDIR\${NAME}, which another program has open. Close it, then run the installer again. Nothing was changed."
  ${EndIf}
  StrCpy $MovedAside 1
 ${EndIf}
!macroend
; PutBack undoes MoveAside, for an install that failed.
!macro PutBack NAME
 ${If} ${FileExists} "$INSTDIR\${NAME}.old"
  Delete "$INSTDIR\${NAME}"
  Rename "$INSTDIR\${NAME}.old" "$INSTDIR\${NAME}"
 ${EndIf}
!macroend
; Forget deletes what MoveAside kept, now or, while it runs, at restart.
!macro Forget NAME
 Delete /REBOOTOK "$INSTDIR\${NAME}.old"
!macroend
; An install that stops puts back what it changed and starts again what it
; stopped: the files, the services and the trays, from the installer's own
; copy. It stops nothing before it has checked the folder, so after a
; refusal nothing starts from it.
Function .onInstFailed
 ; From a folder the PC's users could change, nothing is put back or
 ; started again: what is in it may not be what was installed.
 ${If} $OpenFolder == 1
  Return
 ${EndIf}
 ${If} $MovedAside == 1
  !insertmacro PutBack "WatchMyMedia.exe"
  !insertmacro PutBack "watchmymedia-server.exe"
  !insertmacro PutBack "ffmpeg.exe"
  !insertmacro PutBack "ffprobe.exe"
  !insertmacro PutBack "WinSparkle.dll"
 ${EndIf}
 ${If} $StoppedServer == 1
  ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -service start' $0
 ${EndIf}
 ${If} $StoppedWorker == 1
  ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -service worker-start' $0
 ${EndIf}
 ${If} $StoppedDesktop == 1
  ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -install-dir "$RunsFrom" -desktop-action reopen' $0
 ${EndIf}
FunctionEnd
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
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/REASON=" $ReasonFile
 ${If} ${Errors}
  StrCpy $ReasonFile ""
 ${EndIf}
 ; This installer runs as SYSTEM or an administrator and empties the file it
 ; writes: it writes only the update task's, in a folder only SYSTEM and
 ; Administrators may change, and nowhere else anyone names.
 ${If} $ReasonFile != ""
  nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -check-reason "$ReasonFile"'
  Pop $0
  Pop $1
  ${If} $0 != 0
   StrCpy $ReasonFile ""
  ${EndIf}
 ${EndIf}
 ; An update installs where WatchMyMedia is, in the 64-bit registry, unless
 ; /D= names another folder. Where it is under a folder the PC's users could
 ; rename, which it no longer installs in, a person's run offers Program
 ; Files instead and moves it there; the update task's stops and says so.
 ReadRegStr $WasDir HKLM "Software\WatchMyMedia" "InstallLocation"
 ${If} $WasDir != ""
 ${AndIf} $INSTDIR == "$PROGRAMFILES64\WatchMyMedia"
  StrCpy $INSTDIR $WasDir
  ${If} $ReasonFile == ""
   nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -check-install-dir "$WasDir"'
   Pop $0
   Pop $1
   ${If} $0 != 0
    StrCpy $INSTDIR "$PROGRAMFILES64\WatchMyMedia"
   ${EndIf}
  ${EndIf}
 ${EndIf}
 StrCpy $StoppedDesktop 0
 StrCpy $StoppedServer 0
 StrCpy $StoppedWorker 0
 StrCpy $MovedAside 0
 StrCpy $OpenFolder 0
 StrCpy $Aside ""
 StrCpy $AfterStop ""
 StrCpy $Told ""
 StrCpy $StartMode 1
 StrCpy $WelcomeText "WatchMyMedia runs your media server, or converts video for one, from the notification area.$\r$\n$\r$\nAn update stops playback while files are replaced. Your library and settings stay in your Windows user account."
 StrCpy $FinishText "WatchMyMedia has been installed on this PC."
 ; An installed service keeps its choice: an update stops it, replaces the
 ; files and starts it again.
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
Function StartApp
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -desktop-action start' $1
 ${If} $1 != 0
  MessageBox MB_ICONEXCLAMATION "Windows could not open WatchMyMedia as the desktop user. Start it from the Start menu after closing this installer." /SD IDOK
 ${EndIf}
FunctionEnd
Section "WatchMyMedia" Main
 SetRegView 64
 SetShellVarContext all
 StrCpy $Updating 0
 ; Installed in another folder before: what runs from there stops, and
 ; its services and sign-in move here (-release-starts).
 StrCpy $RunsFrom $INSTDIR
 ${If} $WasDir != ""
 ${AndIf} $WasDir != $INSTDIR
 ${AndIf} ${FileExists} "$WasDir\WatchMyMedia.exe"
  StrCpy $RunsFrom $WasDir
 ${EndIf}
 ; SYSTEM runs these files: only administrators may change the folder, and
 ; nothing another account made, or a link, is installed beside. Checked
 ; first, from the installer's own copy: until then nothing runs from the
 ; folder, which anyone may have put a program in. One the PC's users
 ; could change already (17) goes aside below, once nothing runs from it.
 nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -secure-install-dir "$INSTDIR"'
 Pop $0
 Pop $1
 ${If} $0 == 17
  StrCpy $OpenFolder 1
  StrCpy $AfterStop " Nothing in $INSTDIR was started again, as the PC's users could change it."
 ${ElseIf} $0 != 0
  !insertmacro Stop "$1"
 ${EndIf}
 IfFileExists "$RunsFrom\WatchMyMedia.exe" 0 stopped
  StrCpy $Updating 1
  ; The trays first, in every session when the update task runs this; then
  ; whether anything else still uses the files, before any service stops.
  ; Each user's tray quits itself; the rest runs from the installer's copy.
  StrCpy $StoppedDesktop 1
  ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -install-dir "$RunsFrom" -desktop-action stop' $0
  ${If} $0 != 0
   !insertmacro Stop "Could not stop WatchMyMedia. Quit the app in each signed-in user's notification area, then run the installer again."
  ${EndIf}
  ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -install-dir "$RunsFrom" -check-install-idle' $0
  ${If} $0 != 0
   !insertmacro Stop "WatchMyMedia is still running in another Windows session. Quit it there before updating."
  ${EndIf}
  ; The service runs the server from these files: stop it to replace them.
  ${If} $ServiceInstalled == 1
   StrCpy $StoppedServer 1
   ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -service stop' $0
   ${If} $0 != 0
    !insertmacro Stop "Could not stop the WatchMyMedia service. Stop it in the app's menu or in Services, then run the installer again."
   ${EndIf}
  ${EndIf}
  ${If} $WorkerInstalled == 1
   StrCpy $StoppedWorker 1
   ExecWait '"$PLUGINSDIR\platform-check.exe" -no-browser -service worker-stop' $0
   ${If} $0 != 0
    !insertmacro Stop "Could not stop the WatchMyMedia worker service. Stop it in Services, then run the installer again."
   ${EndIf}
  ${EndIf}
 stopped:
 ; A folder the PC's users could change is never closed in place: what
 ; they opened in it before would outlast the close. It goes aside whole,
 ; and every file is written new, in a new folder closed from its making.
 ; Until the install finishes nothing in it starts by itself either: not
 ; the services at the restart a stop may ask for, nor a tray at sign-in.
 ${If} $OpenFolder == 1
  nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -hold-starts "$INSTDIR"'
  Pop $0
  Pop $1
  ${If} $0 != 0
   !insertmacro Stop "$1"
  ${EndIf}
  StrCpy $AfterStop "$AfterStop WatchMyMedia's services, and its start at sign-in, stay off until the installer finishes."
  nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -move-install-dir-aside "$INSTDIR"'
  Pop $0
  Pop $1
  ${If} $0 != 0
   !insertmacro Stop "$1"
  ${EndIf}
  StrCpy $Aside $1
  StrCpy $AfterStop " WatchMyMedia's services, and its start at sign-in, stay off until the installer finishes."
  ${If} $Aside != ""
   StrCpy $AfterStop " The folder that was there, which the PC's users could change, is kept aside as $Aside, and nothing in it was started again.$AfterStop"
  ${EndIf}
 ${EndIf}
 ; A running program's file can be renamed, never replaced: the app that
 ; runs an update is still running it, and waits for this installer.
 !insertmacro MoveAside "WatchMyMedia.exe"
 !insertmacro MoveAside "watchmymedia-server.exe"
 !insertmacro MoveAside "ffmpeg.exe"
 !insertmacro MoveAside "ffprobe.exe"
 !insertmacro MoveAside "WinSparkle.dll"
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
  !insertmacro Stop "Windows could not replace the application files. Close WatchMyMedia in every signed-in session and run the installer again. Your library data has been kept."
 ${EndIf}
 ; An uninstaller that wasn't written leaves the one there before.
 ClearErrors
 WriteUninstaller "$INSTDIR\uninstall.exe"
 ${If} ${Errors}
  !insertmacro Stop "Windows could not replace $INSTDIR\uninstall.exe, which another program has open. Close it, then run the installer again."
 ${EndIf}
 ; Installed: what was moved aside goes, the running app's as it ends.
 StrCpy $MovedAside 0
 !insertmacro Forget "WatchMyMedia.exe"
 !insertmacro Forget "watchmymedia-server.exe"
 !insertmacro Forget "ffmpeg.exe"
 !insertmacro Forget "ffprobe.exe"
 !insertmacro Forget "WinSparkle.dll"
 ; And the folder moved aside, but for what isn't WatchMyMedia's or is
 ; still in use, which it names.
 ${If} $Aside != ""
  nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -remove-old-install-dir "$Aside"'
  Pop $0
  Pop $1
  ${If} $0 != 0
   !insertmacro Tell "$1"
  ${EndIf}
 ${EndIf}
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
 ; Where the approval page sends the browser once a worker is approved:
 ; WatchMyMedia, which brings setup forward (worker.ParseLink).
 WriteRegStr HKLM "Software\Classes\watchmymedia-worker" "" "URL:WatchMyMedia worker"
 WriteRegStr HKLM "Software\Classes\watchmymedia-worker" "URL Protocol" ""
 WriteRegStr HKLM "Software\Classes\watchmymedia-worker\DefaultIcon" "" '"$INSTDIR\WatchMyMedia.exe",0'
 WriteRegStr HKLM "Software\Classes\watchmymedia-worker\shell\open\command" "" '"$INSTDIR\WatchMyMedia.exe" -link "%1"'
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
 ; The task that updates a worker to its server's version, as SYSTEM.
 nsExec::ExecToStack '"$INSTDIR\WatchMyMedia.exe" -no-browser -service update-task'
 Pop $0
 Pop $1
 ${If} $0 != 0
  DetailPrint "The task that updates a worker wasn't added: $1"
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
 ; Each account's sign-in entry a stop kept out, or that started
 ; WatchMyMedia from the folder it was installed in before, starts it from
 ; here now.
 nsExec::ExecToStack '"$PLUGINSDIR\platform-check.exe" -no-browser -release-starts "$INSTDIR" -moved-from "$RunsFrom"'
 Pop $0
 Pop $1
 ${If} $0 != 0
  !insertmacro Tell "WatchMyMedia was installed, but couldn't start at sign-in again for everyone who had it start then: $1 Turn on Start at sign-in in its Settings."
 ${EndIf}
 ${If} $RunsFrom != $INSTDIR
  !insertmacro Tell "WatchMyMedia is now installed in $INSTDIR. Delete $RunsFrom, where it was before, when you like."
 ${EndIf}
 ; A new install starts at sign-in for the desktop user, even if Finish
 ; does not launch the app; an update keeps the choice made in Settings.
 ; With the service, the icon still starts at sign-in for the person who
 ; chose it.
 ${If} $Updating == 1
  Goto startupDone
 ${EndIf}
 IfSilent startupDone
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -desktop-action startup -enable-login' $1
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
 ; A PC that never ran a server: the app's own words, which say what goes
 ; and the server it stops converting for (-uninstall-words, exit 3).
 StrCpy $NoLibrary 0
 InitPluginsDir
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -uninstall-words "$PLUGINSDIR\uninstall-words.txt"' $0
 ${If} $0 == 3
  ClearErrors
  FileOpen $9 "$PLUGINSDIR\uninstall-words.txt" r
  ${IfNot} ${Errors}
   FileReadUTF16LE $9 $1
   FileClose $9
   ${If} $1 != ""
    StrCpy $UninstallText $1
    StrCpy $NoLibrary 1
   ${EndIf}
  ${EndIf}
 ${EndIf}
FunctionEnd
Function un.DataPage
 nsDialogs::Create 1018
 Pop $0
 ${NSD_CreateLabel} 0 0 100% 35u "$UninstallText"
 Pop $0
 ${If} $NoLibrary == 0
  ${NSD_CreateCheckbox} 0 45u 100% 25u "Delete my library data and settings (cannot be undone)"
  Pop $DeleteCheck
  ${NSD_SetState} $DeleteCheck 0
 ${EndIf}
 nsDialogs::Show
FunctionEnd
Function un.DataLeave
 ${If} $NoLibrary == 0
  ${NSD_GetState} $DeleteCheck $DeleteData
 ${EndIf}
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
 ; Its folder goes too when there's no service, as after switching back or
 ; a switch that failed, which kept its logs (only a folder that is the
 ; worker's: one a standard user made at its name stays theirs).
 ExecWait '"$INSTDIR\WatchMyMedia.exe" -no-browser -service worker-remove -remove-data' $1
 ${If} $WorkerInstalled == 1
 ${AndIf} $1 != 0
  MessageBox MB_ICONSTOP "Could not remove the WatchMyMedia worker service. Stop it in Services and try uninstalling again. Your data has been kept." /SD IDOK
  SetErrorLevel 1
  Abort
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
 ; The worker's update task, its event source and its folder.
 nsExec::ExecToStack '"$INSTDIR\WatchMyMedia.exe" -no-browser -service update-task-remove'
 Pop $0
 Pop $1
 Delete "$SMPROGRAMS\WatchMyMedia\WatchMyMedia.lnk"
 Delete "$SMPROGRAMS\WatchMyMedia\Uninstall WatchMyMedia.lnk"
 RMDir "$SMPROGRAMS\WatchMyMedia"
 DeleteRegKey HKLM "Software\WatchMyMedia"
 DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia"
 DeleteRegKey HKLM "Software\Classes\watchmymedia-worker"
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
 !insertmacro Forget "WatchMyMedia.exe"
 !insertmacro Forget "watchmymedia-server.exe"
 !insertmacro Forget "ffmpeg.exe"
 !insertmacro Forget "ffprobe.exe"
 !insertmacro Forget "WinSparkle.dll"
 RMDir "$INSTDIR"
SectionEnd
