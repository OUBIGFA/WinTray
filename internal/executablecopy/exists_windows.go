//go:build windows

package executablecopy

import "golang.org/x/sys/windows"

func regularFileExists(path string) bool {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(ptr)
	return err == nil && attrs != windows.INVALID_FILE_ATTRIBUTES && attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0
}
