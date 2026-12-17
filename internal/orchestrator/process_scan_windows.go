//go:build windows

package orchestrator

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"wintray/internal/executablecopy"
	"wintray/internal/shellapp"
)

type cachedLiveProcess struct {
	created      int64
	path         string
	appID        string
	appKnown     bool
	inaccessible bool
}

type cachedCopyDir struct {
	hasRecord bool
	checkedAt time.Time
}

var liveProcessCache = struct {
	mu      sync.Mutex
	entries map[uint32]cachedLiveProcess
	dirs    map[string]cachedCopyDir
}{
	entries: make(map[uint32]cachedLiveProcess),
	dirs:    make(map[string]cachedCopyDir),
}

var processSnapshotPool = sync.Pool{
	New: func() any {
		b := make([]byte, 512*1024)
		return &b
	},
}

func visitSystemProcesses(visit func(pid uint32, created int64, imageName windows.NTUnicodeString) bool) bool {
	bufPtr := processSnapshotPool.Get().(*[]byte)
	buf := *bufPtr
	defer func() {
		if cap(buf) <= 4<<20 {
			*bufPtr = buf
			processSnapshotPool.Put(bufPtr)
		}
	}()
	var retLen uint32
	for {
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &retLen)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			return false
		}
		nextSize := int(retLen) + 64*1024
		if nextSize <= len(buf) {
			nextSize = len(buf) * 2
		}
		buf = make([]byte, nextSize)
	}
	limit := int(retLen)
	if limit == 0 || limit > len(buf) {
		limit = len(buf)
	}
	const infoSize = int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
	for offset := 0; offset+infoSize <= limit; {
		info := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[offset]))
		if !visit(uint32(info.UniqueProcessID), info.CreateTime, info.ImageName) {
			return false
		}
		if info.NextEntryOffset == 0 {
			break
		}
		offset += int(info.NextEntryOffset)
	}
	return true
}

func creationTimeToGo(created int64) time.Time {
	ft := windows.Filetime{
		LowDateTime:  uint32(uint64(created)),
		HighDateTime: uint32(uint64(created) >> 32),
	}
	return time.Unix(0, ft.Nanoseconds())
}

// inspectLiveProcess reuses the image path while (pid, creationTime) match in
// the kernel process table, opening a process handle only for newly observed PIDs.
func inspectLiveProcess(pid uint32, created int64, buf []uint16, wantAppID bool) (path string, appID string, isNew bool, ok bool) {
	if pid == 0 {
		return "", "", false, false
	}
	liveProcessCache.mu.Lock()
	cached, found := liveProcessCache.entries[pid]
	liveProcessCache.mu.Unlock()
	if found && cached.created == created && (cached.inaccessible || !wantAppID || cached.appKnown) {
		return cached.path, cached.appID, false, cached.path != "" || cached.appID != ""
	}

	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			liveProcessCache.mu.Lock()
			if len(liveProcessCache.entries) > 4096 {
				clear(liveProcessCache.entries)
			}
			liveProcessCache.entries[pid] = cachedLiveProcess{created: created, inaccessible: true, appKnown: true}
			liveProcessCache.mu.Unlock()
		}
		return "", "", false, false
	}
	defer windows.CloseHandle(h)

	sameInstance := found && cached.created == created
	if sameInstance {
		path = cached.path
	} else {
		size := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) == nil {
			path = normalizePath(windows.UTF16ToString(buf[:size]))
		}
	}
	appKnown := sameInstance && cached.appKnown
	if appKnown {
		appID = cached.appID
	} else if wantAppID {
		appID = strings.ToLower(shellapp.ProcessID(h))
		appKnown = true
	}
	liveProcessCache.mu.Lock()
	if len(liveProcessCache.entries) > 4096 {
		clear(liveProcessCache.entries)
	}
	liveProcessCache.entries[pid] = cachedLiveProcess{
		created:  created,
		path:     path,
		appID:    appID,
		appKnown: appKnown,
	}
	liveProcessCache.mu.Unlock()
	return path, appID, !sameInstance, path != "" || appID != ""
}

func directoryMayHaveCopyRecord(dir string, forceRefresh bool, now time.Time) bool {
	if dir == "" {
		return false
	}
	key := strings.ToLower(dir)
	if !forceRefresh {
		liveProcessCache.mu.Lock()
		cached, ok := liveProcessCache.dirs[key]
		liveProcessCache.mu.Unlock()
		if ok && !cached.hasRecord && now.Sub(cached.checkedAt) < 2*time.Second {
			return false
		}
	}
	hasRecord := executablecopy.HasRecordInDir(dir)
	liveProcessCache.mu.Lock()
	if len(liveProcessCache.dirs) > 1024 {
		clear(liveProcessCache.dirs)
	}
	liveProcessCache.dirs[key] = cachedCopyDir{hasRecord: hasRecord, checkedAt: now}
	liveProcessCache.mu.Unlock()
	return hasRecord
}

func pruneLiveProcessCache(seen map[uint32]struct{}) {
	liveProcessCache.mu.Lock()
	for pid := range liveProcessCache.entries {
		if _, alive := seen[pid]; !alive {
			delete(liveProcessCache.entries, pid)
		}
	}
	liveProcessCache.mu.Unlock()
}

func processCreationKey(pid uint32) (uint64, bool) {
	if pid == 0 {
		return 0, false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var creation, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &creation, &exit, &kernel, &user) != nil {
		return 0, false
	}
	return uint64(creation.HighDateTime)<<32 | uint64(creation.LowDateTime), true
}

func hasRunningProcessByIdentity(expectedPath, expectedName string) bool {
	return findRunningProcessByIdentity(expectedPath, expectedName) != 0
}

// findRunningProcessByIdentity returns the PID of the first process matching
// the executable identity, or 0 when none is running.
func findRunningProcessByIdentity(expectedPath, expectedName string) uint32 {
	var found uint32
	forEachRunningProcessByIdentity(expectedPath, expectedName, func(pid uint32) bool {
		found = pid
		return false
	})
	return found
}

// earliestRunningProcessStart returns the creation time of the oldest running
// process matching the executable identity. Programs that spawn helpers from
// their own image (browsers, Electron apps) are thus anchored on their main
// process.
func earliestRunningProcessStart(expectedPath, expectedName string) (time.Time, bool) {
	var earliest time.Time
	forEachRunningProcessByIdentity(expectedPath, expectedName, func(pid uint32) bool {
		if started, ok := processStartTime(pid); ok && (earliest.IsZero() || started.Before(earliest)) {
			earliest = started
		}
		return true
	})
	return earliest, !earliest.IsZero()
}

// forEachRunningProcessByIdentity calls fn for every running process matching
// the executable identity until fn returns false.
func forEachRunningProcessByIdentity(expectedPath, expectedName string, fn func(pid uint32) bool) {
	expectedPath = normalizePath(expectedPath)
	targetIdentity := normalizeIdentity(expectedName)
	if expectedPath == "" && targetIdentity == "" {
		return
	}
	isShell := shellapp.IsPath(expectedPath)
	isScript := !isShell && expectedPath != "" && scriptInterpreter(expectedPath) != ""
	if isShell || isScript || expectedPath == "" {
		visitRunningProcesses(func(pid uint32, name string) bool {
			return !processIdentityMatches(pid, name, expectedPath, targetIdentity) || fn(pid)
		})
		return
	}

	expectedBase := filepath.Base(expectedPath)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	imageMatched := make(map[string]bool)
	seen := make(map[uint32]struct{}, 256)
	now := time.Now()
	completed := visitSystemProcesses(func(pid uint32, created int64, _ windows.NTUnicodeString) bool {
		if pid == 0 {
			return true
		}
		seen[pid] = struct{}{}
		fullPath, _, isNew, ok := inspectLiveProcess(pid, created, buf, false)
		if !ok || fullPath == "" {
			return true
		}
		key := strings.ToLower(fullPath)
		matched, checked := imageMatched[key]
		if !checked || isNew {
			if strings.EqualFold(filepath.Base(fullPath), expectedBase) {
				matched = executablePathsMatch(fullPath, expectedPath)
			} else if directoryMayHaveCopyRecord(filepath.Dir(fullPath), isNew, now) {
				matched = executablePathsMatch(fullPath, expectedPath)
			}
			imageMatched[key] = matched
		}
		if matched && !fn(pid) {
			return false
		}
		return true
	})
	if completed {
		pruneLiveProcessCache(seen)
	}
}

// visitRunningProcesses owns one snapshot for the whole operation. Callers
// can match several executables without enumerating the desktop once per app.
func visitRunningProcesses(visit func(uint32, string) bool) {
	hSnapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(hSnapshot)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err = windows.Process32First(hSnapshot, &pe); err != nil {
		return
	}

	for {
		if !visit(pe.ProcessID, windows.UTF16ToString(pe.ExeFile[:])) {
			return
		}
		if err = windows.Process32Next(hSnapshot, &pe); err != nil {
			return
		}
	}
}

// runningProcessStartsByPath returns the oldest instance of each requested
// executable. Results belong only to this check: caching across checks would
// confuse restarted processes or reused PIDs. Keys are normalized lower-case
// paths. Names shortlist ordinary images; recorded runtime copies are checked
// separately because they may have a different name. A full identity must match.
func runningProcessStartsByPath(paths []string) map[string]time.Time {
	if len(paths) == 0 {
		return nil
	}
	wanted := make(map[string][]string)
	wantedPaths := make(map[string]string)
	packaged := make(map[string]string)
	for _, path := range paths {
		path = strings.ToLower(normalizePath(path))
		if path == "" {
			continue
		}
		if identifier := shellapp.ID(path); identifier != "" {
			packaged[identifier] = path
			continue
		}
		base := filepath.Base(path)
		name := normalizeIdentity(strings.TrimSuffix(base, filepath.Ext(base)))
		wanted[name] = append(wanted[name], path)
		wantedPaths[path] = path
	}
	if len(wanted) == 0 && len(packaged) == 0 {
		return nil
	}
	starts := make(map[string]time.Time)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	wantPackaged := len(packaged) > 0
	resolvedImages := make(map[string][]string)
	seen := make(map[uint32]struct{}, 256)
	now := time.Now()
	if visitSystemProcesses(func(pid uint32, created int64, _ windows.NTUnicodeString) bool {
		if pid == 0 {
			return true
		}
		seen[pid] = struct{}{}
		path, appID, isNew, ok := inspectLiveProcess(pid, created, buf, wantPackaged)
		if !ok {
			return true
		}
		var matched []string
		if len(wanted) > 0 && path != "" {
			imageKey := strings.ToLower(path)
			cachedMatches, resolved := resolvedImages[imageKey]
			if !resolved || isNew {
				cachedMatches = nil
				base := filepath.Base(path)
				candidates := append([]string(nil), wanted[normalizeIdentity(strings.TrimSuffix(base, filepath.Ext(base)))]...)
				if directoryMayHaveCopyRecord(filepath.Dir(path), isNew, now) {
					if source := wantedPaths[strings.ToLower(normalizePath(executablecopy.Source(path)))]; source != "" {
						candidates = append(candidates, source)
					}
				}
				for _, expectedPath := range candidates {
					// Preserve EqualFold semantics for Unicode directory names;
					// lower-case map equality alone is not equivalent.
					if executablePathsMatch(path, expectedPath) {
						cachedMatches = append(cachedMatches, expectedPath)
					}
				}
				resolvedImages[imageKey] = cachedMatches
			}
			matched = cachedMatches
		}
		packagedPath := ""
		if wantPackaged && appID != "" {
			packagedPath = packaged[appID]
		}
		if len(matched) == 0 && packagedPath == "" {
			return true
		}
		started := creationTimeToGo(created)
		if packagedPath != "" {
			if previous, ok := starts[packagedPath]; !ok || started.Before(previous) {
				starts[packagedPath] = started
			}
		}
		for _, expectedPath := range matched {
			if previous, ok := starts[expectedPath]; !ok || started.Before(previous) {
				starts[expectedPath] = started
			}
		}
		return true
	}) {
		pruneLiveProcessCache(seen)
	}
	return starts
}

func processIdentityMatches(pid uint32, exeName, expectedPath, targetIdentity string) bool {
	if pid == 0 {
		return false
	}
	if shellapp.IsPath(expectedPath) {
		return strings.EqualFold(shellapp.ProcessPath(pid), expectedPath)
	}
	if scriptInterpreter(expectedPath) != "" {
		return scriptProcessMatches(pid, exeName, expectedPath)
	}

	if targetIdentity != "" {
		base := strings.TrimSpace(exeName)
		if ext := filepath.Ext(base); ext != "" {
			base = base[:len(base)-len(ext)]
		}
		if expectedPath == "" {
			return normalizeIdentity(base) == targetIdentity
		}
	}

	if expectedPath == "" {
		return false
	}

	fullPath := processExecutablePath(pid)
	if fullPath == "" {
		return false
	}
	return executablePathsMatch(fullPath, expectedPath)
}

func processManagedPath(pid uint32, expectedPath string) string {
	if shellapp.IsPath(expectedPath) {
		return shellapp.ProcessPath(pid)
	}
	return processExecutablePath(pid)
}

func processExecutablePath(pid uint32) string {
	hProcess, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(hProcess)

	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err = windows.QueryFullProcessImageName(hProcess, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// processStartTime reports when the process was created. Processes that
// cannot be opened report false.
func processStartTime(pid uint32) (time.Time, bool) {
	hProcess, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}, false
	}
	defer windows.CloseHandle(hProcess)

	var creation, exit, kernel, user windows.Filetime
	if err = windows.GetProcessTimes(hProcess, &creation, &exit, &kernel, &user); err != nil {
		return time.Time{}, false
	}
	return time.Unix(0, creation.Nanoseconds()), true
}

// Seams for tests: process ages are simulated without real processes.
var (
	processStartLookup        = processStartTime
	runningProcessStartLookup = earliestRunningProcessStart
)
