package service

import "golang.org/x/sys/windows"

// programData is the machine's ProgramData folder, from Windows itself
// rather than an environment variable whoever starts the process may set.
func programData() (string, error) { return windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0) }
