package release

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func readInstaller(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// outsideIf: line is in the script whatever it is built for, not inside
// an !if.
func outsideIf(script, line string) bool {
	i := strings.Index(script, "\n"+line+"\n")
	if i < 0 {
		return false
	}
	depth := 0
	for _, l := range strings.Split(script[:i], "\n") {
		switch l = strings.TrimSpace(l); {
		case strings.HasPrefix(l, "!if"):
			depth++
		case l == "!endif":
			depth--
		}
	}
	return depth == 0
}

// Every installer says the version it installs, which the app checks before
// it runs one (SaysVersion), and installer.sh numbers it from the tag.
func TestTheInstallerSaysItsVersion(t *testing.T) {
	nsi := readInstaller(t, "installer.nsi")
	for _, line := range []string{`VIProductVersion "${VERSION_NUMERIC}"`, `VIAddVersionKey /LANG=1033 "ProductVersion" "${VERSION}"`} {
		if !outsideIf(nsi, line) {
			t.Errorf("installer.nsi doesn't always say %s", line)
		}
	}
	sh := readInstaller(t, "installer.sh")
	if !strings.Contains(sh, `-DVERSION_NUMERIC="$numeric"`) {
		t.Error("installer.sh doesn't pass the version's numbers")
	}
	numbering := regexp.MustCompile(`(?s)\nnumeric=0\.0\.0\.0\n.*?\nfi\n`).FindString(sh)
	if numbering == "" {
		t.Fatal("installer.sh doesn't number the version")
	}
	for version, want := range map[string]string{"3.3.1": "3.3.1.0", "3.3.1-beta.2": "3.3.1.0", "12.0.4+ci": "12.0.4.0", "development": "0.0.0.0"} {
		out, err := exec.Command("bash", "-c", "version="+version+numbering+`echo "$numeric"`).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(out)); got != want {
			t.Errorf("%s is numbered %s, not %s", version, got, want)
		}
	}
}

// An update installs where WatchMyMedia is, read from the 64-bit registry
// (InstallDirRegKey reads the 32-bit one); checks the folder before it runs
// anything from it, from its own copy; asks whether anything else uses the
// files before it stops a service; and, if it stops, starts again what it
// stopped, from its own copy too.
func TestTheInstallerChecksBeforeItStopsAndPutsBackWhenItFails(t *testing.T) {
	nsi := readInstaller(t, "installer.nsi")
	if strings.Contains(nsi, "InstallDirRegKey") {
		t.Error("InstallDirRegKey reads the 32-bit registry")
	}
	main := nsi[strings.Index(nsi, `Section "WatchMyMedia" Main`):]
	main = main[:strings.Index(main, "SectionEnd")]
	order := []string{"-secure-install-dir", "-desktop-action stop", "-check-install-idle", "-service stop", "-service worker-stop", "-hold-starts", "-move-install-dir-aside",
		`MoveAside "WatchMyMedia.exe"`, `File "${APPDIR}\WatchMyMedia.exe"`, "WriteUninstaller", "-remove-old-install-dir", "-service update-task",
		"-service install", "-service worker-install", "-release-starts"}
	at := 0
	for _, step := range order {
		i := strings.Index(main[at:], step)
		if i < 0 {
			t.Fatalf("%q isn't where it should be, after %q", step, main[:at][max(0, at-40):])
		}
		at += i
	}
	// Each stop says why, where the update task, which runs it silently,
	// reads it (/REASON=): no stop goes around Stop.
	if strings.Count(main, "Abort") != 0 || strings.Count(main, "!insertmacro Stop ") < 5 ||
		!strings.Contains(nsi, `${GetOptions} $0 "/REASON=" $ReasonFile`) || !strings.Contains(nsi, `FileWriteUTF16LE /BOM $9 "$0"`) {
		t.Error("an install that stops doesn't say why to the update task")
	}
	// A PC that never ran a server uninstalls with the app's words, which
	// say nothing of a library, and no box to delete one.
	page := nsi[strings.Index(nsi, "Function un.DataPage"):]
	page = page[:strings.Index(page, "FunctionEnd")]
	if !strings.Contains(nsi, `-uninstall-words "$PLUGINSDIR\uninstall-words.txt"' $0`) || !strings.Contains(nsi, "StrCpy $NoLibrary 1") ||
		!strings.Contains(page, "${If} $NoLibrary == 0\n  ${NSD_CreateCheckbox}") {
		t.Error("the uninstaller offers to delete a library a PC never had")
	}
	failed := nsi[strings.Index(nsi, "Function .onInstFailed"):]
	failed = failed[:strings.Index(failed, "FunctionEnd")]
	for _, undo := range []string{`PutBack "WatchMyMedia.exe"`, "-service start", "-service worker-start", "-desktop-action reopen"} {
		if !strings.Contains(failed, undo) {
			t.Errorf(".onInstFailed doesn't %s", undo)
		}
	}
	// Until the folder is checked, anyone may have put a program in it:
	// nothing runs from it before, and what stops and starts again around
	// the install runs from the installer's own copy, naming the folder.
	own := `"$PLUGINSDIR\platform-check.exe" -no-browser `
	before := main[:strings.Index(main, "-secure-install-dir")]
	if strings.Contains(before, "$INSTDIR\\") || !strings.Contains(before, own) {
		t.Error("the installer runs something from its folder before checking it")
	}
	for _, step := range []string{"-install-dir \"$RunsFrom\" -desktop-action stop", "-install-dir \"$RunsFrom\" -check-install-idle", "-service stop", "-service worker-stop",
		"-hold-starts \"$INSTDIR\"", "-move-install-dir-aside \"$INSTDIR\"", "-remove-old-install-dir \"$Aside\"", "-release-starts \"$INSTDIR\" -moved-from \"$RunsFrom\""} {
		if !strings.Contains(main, own+step) {
			t.Errorf("the installer doesn't run %s from its own copy", step)
		}
	}
	for _, step := range []string{"-service start", "-service worker-start", "-install-dir \"$RunsFrom\" -desktop-action reopen"} {
		if !strings.Contains(failed, own+step) || strings.Contains(failed, "$INSTDIR\\WatchMyMedia.exe") {
			t.Errorf(".onInstFailed doesn't run %s from the installer's own copy", step)
		}
	}
	// An uninstaller it couldn't write stops the install, rather than
	// leaving the one there before.
	written := main[strings.Index(main, "WriteUninstaller"):]
	if !strings.HasPrefix(written[strings.Index(written, "\n")+1:], " ${If} ${Errors}\n  !insertmacro Stop ") ||
		!strings.Contains(main, "ClearErrors\n WriteUninstaller") {
		t.Error("an uninstaller the installer couldn't write doesn't stop it")
	}
}

// A folder the PC's users could change already (-secure-install-dir's
// 17, a code Go never uses) is never closed in place: once nothing runs
// from it, its services start only when asked and no one's sign-in starts
// it, then it goes aside whole and the files are written into a new
// folder. If the install then stops, nothing is put back and nothing
// starts again, and every stop says so, naming the folder aside once there
// is one. Once it has finished, it puts the starts back, and says what it
// couldn't remove of the folder aside.
func TestAFolderThePCsUsersCouldChangeIsMovedAsideAndNothingInItStarts(t *testing.T) {
	nsi := readInstaller(t, "installer.nsi")
	main := nsi[strings.Index(nsi, `Section "WatchMyMedia" Main`):]
	main = main[:strings.Index(main, "SectionEnd")]
	held := " WatchMyMedia's services, and its start at sign-in, stay off until the installer finishes."
	for _, want := range []string{"${If} $0 == 17\n  StrCpy $OpenFolder 1\n  StrCpy $AfterStop \" Nothing in $INSTDIR was started again, as the PC's users could change it.\"\n ${ElseIf} $0 != 0",
		"${If} $OpenFolder == 1\n  nsExec::ExecToStack '\"$PLUGINSDIR\\platform-check.exe\" -no-browser -hold-starts \"$INSTDIR\"'\n  Pop $0\n  Pop $1\n  ${If} $0 != 0\n   !insertmacro Stop \"$1\"\n  ${EndIf}\n  StrCpy $AfterStop \"$AfterStop" + held + "\"",
		"-move-install-dir-aside \"$INSTDIR\"'\n  Pop $0\n  Pop $1\n  ${If} $0 != 0\n   !insertmacro Stop \"$1\"\n  ${EndIf}\n  StrCpy $Aside $1\n  StrCpy $AfterStop \"" + held + "\"\n  ${If} $Aside != \"\"\n   StrCpy $AfterStop \" The folder that was there, which the PC's users could change, is kept aside as $Aside, and nothing in it was started again.$AfterStop\"\n  ${EndIf}",
		"${If} $Aside != \"\"\n  nsExec::ExecToStack '\"$PLUGINSDIR\\platform-check.exe\" -no-browser -remove-old-install-dir \"$Aside\"'\n  Pop $0\n  Pop $1\n  ${If} $0 != 0\n   !insertmacro Tell \"$1\"\n  ${EndIf}\n ${EndIf}"} {
		if !strings.Contains(main, want) {
			t.Errorf("the install doesn't %q", want)
		}
	}
	if strings.Contains(main, "$0 == 2") {
		t.Error("the install reads Go's own exit code 2, a panic or a flag error, as a folder to move aside")
	}
	for file, want := range map[string]string{"internal/service/installdir_windows.go": "const ExitOpenInstallDir = 17\n",
		"cmd/tray/main_windows.go": "os.Exit(service.ExitOpenInstallDir)"} {
		if !strings.Contains(readInstaller(t, file), want) {
			t.Errorf("%s doesn't have %q", file, want)
		}
	}
	// Held once everything that runs from it has stopped, then moved, before
	// any file is written; put back once the services are set up again.
	if strings.Index(main, "-hold-starts") < strings.LastIndex(main, "-service worker-stop") ||
		strings.Index(main, "-move-install-dir-aside") < strings.Index(main, "-hold-starts") ||
		strings.Index(main, "-move-install-dir-aside") > strings.Index(main, `File "${APPDIR}`) {
		t.Error("the folder goes aside while something may still run or start from it, or after files are written")
	}
	if strings.Index(main, `-release-starts "$INSTDIR"`) < strings.LastIndex(main, "-service worker-start") {
		t.Error("the starts are put back before the services are set up again")
	}
	// What an install that goes on, or finished, says: in a window that a
	// silent install passes, its details, and the update task's file.
	tell := nsi[strings.Index(nsi, "!macro Tell TEXT"):]
	tell = tell[:strings.Index(tell, "!macroend")]
	for _, want := range []string{`MessageBox MB_ICONINFORMATION "${TEXT}" /SD IDOK`, `DetailPrint "${TEXT}"`, `StrCpy $Told "$Told${TEXT}"`, "Push \"$Told\"\n Call Said"} {
		if !strings.Contains(tell, want) {
			t.Errorf("Tell doesn't %q", want)
		}
	}
	stop := nsi[strings.Index(nsi, "!macro Stop TEXT"):]
	stop = stop[:strings.Index(stop, "!macroend")]
	if strings.Count(stop, `"${TEXT}$AfterStop"`) != 2 {
		t.Error("a stop doesn't say what stayed stopped")
	}
	failed := nsi[strings.Index(nsi, "Function .onInstFailed"):]
	failed = failed[:strings.Index(failed, "FunctionEnd")]
	if !strings.HasPrefix(failed[strings.Index(failed, "\n ${If}"):], "\n ${If} $OpenFolder == 1\n  Return\n ${EndIf}") {
		t.Error(".onInstFailed puts back or starts something from a folder the PC's users could change")
	}
	if !strings.Contains(nsi, " StrCpy $OpenFolder 0\n StrCpy $Aside \"\"\n StrCpy $AfterStop \"\"\n StrCpy $Told \"\"") {
		t.Error("the installer doesn't start out with nothing moved aside or said")
	}
}

// An install in another folder than WatchMyMedia's (InstallLocation), as
// the words for one it refuses now ask, stops what runs from the old one
// as an update does, puts back what it stopped there if it stops, and once
// it has finished moves the sign-in entries here and says the old folder
// may go. A person's run offers Program Files for one under a folder the
// PC's users could rename; the update task's never moves it.
func TestAMovedInstallStopsWhatRunsFromTheOldFolder(t *testing.T) {
	nsi := readInstaller(t, "installer.nsi")
	main := nsi[strings.Index(nsi, `Section "WatchMyMedia" Main`):]
	main = main[:strings.Index(main, "SectionEnd")]
	for _, want := range []string{"ReadRegStr $WasDir HKLM \"Software\\WatchMyMedia\" \"InstallLocation\"\n ${If} $WasDir != \"\"\n ${AndIf} $INSTDIR == \"$PROGRAMFILES64\\WatchMyMedia\"\n  StrCpy $INSTDIR $WasDir\n  ${If} $ReasonFile == \"\"\n   nsExec::ExecToStack '\"$PLUGINSDIR\\platform-check.exe\" -no-browser -check-install-dir \"$WasDir\"'\n   Pop $0\n   Pop $1\n   ${If} $0 != 0\n    StrCpy $INSTDIR \"$PROGRAMFILES64\\WatchMyMedia\"",
		" StrCpy $RunsFrom $INSTDIR\n ${If} $WasDir != \"\"\n ${AndIf} $WasDir != $INSTDIR\n ${AndIf} ${FileExists} \"$WasDir\\WatchMyMedia.exe\"\n  StrCpy $RunsFrom $WasDir\n ${EndIf}",
		"IfFileExists \"$RunsFrom\\WatchMyMedia.exe\" 0 stopped\n  StrCpy $Updating 1",
		"${If} $RunsFrom != $INSTDIR\n  !insertmacro Tell \"WatchMyMedia is now installed in $INSTDIR. Delete $RunsFrom, where it was before, when you like.\""} {
		if !strings.Contains(nsi, want) {
			t.Errorf("the installer doesn't %q", want)
		}
	}
	if strings.Index(main, "StrCpy $RunsFrom $INSTDIR") > strings.Index(main, "-secure-install-dir") {
		t.Error("where things run from is decided after something may stop")
	}
	// The update task's run is known by its /REASON= file, checked first.
	init := nsi[strings.Index(nsi, "Function .onInit"):]
	if strings.Index(init, "-check-install-dir") < strings.Index(init, "-check-reason") {
		t.Error("the installer decides where to install before it knows whether the update task runs it")
	}
	if strings.Contains(main, ` -install-dir "$INSTDIR"`) {
		t.Error("the install stops or looks for what runs from the new folder, not the old")
	}
}
