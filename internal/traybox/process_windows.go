//go:build windows

package traybox

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"wintray/internal/executablecopy"
	"wintray/internal/shellapp"
)

// hwndMessage is HWND_MESSAGE: many tray icons belong to message-only windows.
const hwndMessage = ^uintptr(2)

type cachedTrayProcess struct {
	created      int64
	image        string
	canonical    string
	appPath      string
	appKnown     bool
	inaccessible bool
}

type cachedTrayDir struct {
	hasRecord bool
	checkedAt time.Time
}

var trayProcessCache = struct {
	mu      sync.Mutex
	entries map[uint32]cachedTrayProcess
	dirs    map[string]cachedTrayDir
}{
	entries: make(map[uint32]cachedTrayProcess),
	dirs:    make(map[string]cachedTrayDir),
}

var traySnapshotPool = sync.Pool{
	New: func() any {
		b := make([]byte, 512*1024)
		return &b
	},
}

func visitTrayProcesses(visit func(pid uint32, created int64) bool) bool {
	bufPtr := traySnapshotPool.Get().(*[]byte)
	buf := *bufPtr
	defer func() {
		if cap(buf) <= 4<<20 {
			*bufPtr = buf
			traySnapshotPool.Put(bufPtr)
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
		if !visit(uint32(info.UniqueProcessID), info.CreateTime) {
			return false
		}
		if info.NextEntryOffset == 0 {
			break
		}
		offset += int(info.NextEntryOffset)
	}
	return true
}

func inspectTrayProcess(pid uint32, created int64, buf []uint16, wantPackaged bool) (cachedTrayProcess, bool, bool) {
	if pid == 0 {
		return cachedTrayProcess{}, false, false
	}
	trayProcessCache.mu.Lock()
	cached, found := trayProcessCache.entries[pid]
	trayProcessCache.mu.Unlock()
	if found && cached.created == created && (cached.inaccessible || !wantPackaged || cached.appKnown) {
		return cached, false, cached.image != "" || cached.appPath != ""
	}

	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			trayProcessCache.mu.Lock()
			if len(trayProcessCache.entries) > 4096 {
				clear(trayProcessCache.entries)
			}
			trayProcessCache.entries[pid] = cachedTrayProcess{created: created, inaccessible: true, appKnown: true}
			trayProcessCache.mu.Unlock()
		}
		return cachedTrayProcess{}, false, false
	}
	defer windows.CloseHandle(h)

	sameInstance := found && cached.created == created
	next := cachedTrayProcess{created: created}
	if sameInstance {
		next.image = cached.image
		next.canonical = cached.canonical
		next.appPath = cached.appPath
		next.appKnown = cached.appKnown
	} else {
		size := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) == nil {
			next.image = windows.UTF16ToString(buf[:size])
		}
	}
	if wantPackaged && !next.appKnown {
		if id := shellapp.ProcessID(h); id != "" {
			if valid := shellapp.ID(shellapp.PathPrefix + id); valid != "" {
				next.appPath = strings.ToLower(shellapp.PathPrefix + valid)
			}
		}
		next.appKnown = true
	}

	trayProcessCache.mu.Lock()
	if len(trayProcessCache.entries) > 4096 {
		clear(trayProcessCache.entries)
	}
	trayProcessCache.entries[pid] = next
	trayProcessCache.mu.Unlock()
	return next, !sameInstance, next.image != "" || next.appPath != ""
}

func trayDirectoryMayHaveCopyRecord(dir string, forceRefresh bool, now time.Time) bool {
	if dir == "" {
		return false
	}
	key := strings.ToLower(dir)
	if !forceRefresh {
		trayProcessCache.mu.Lock()
		cached, ok := trayProcessCache.dirs[key]
		trayProcessCache.mu.Unlock()
		if ok && !cached.hasRecord && now.Sub(cached.checkedAt) < 2*time.Second {
			return false
		}
	}
	hasRecord := executablecopy.HasRecordInDir(dir)
	trayProcessCache.mu.Lock()
	if len(trayProcessCache.dirs) > 1024 {
		clear(trayProcessCache.dirs)
	}
	trayProcessCache.dirs[key] = cachedTrayDir{hasRecord: hasRecord, checkedAt: now}
	trayProcessCache.mu.Unlock()
	return hasRecord
}

func canonicalTrayProcessImage(pid uint32, proc cachedTrayProcess) string {
	if proc.canonical != "" {
		return proc.canonical
	}
	if proc.image == "" {
		return ""
	}
	canonical := canonicalIconPath(proc.image)
	trayProcessCache.mu.Lock()
	if current, ok := trayProcessCache.entries[pid]; ok && current.created == proc.created {
		current.canonical = canonical
		trayProcessCache.entries[pid] = current
	}
	trayProcessCache.mu.Unlock()
	return canonical
}

func pruneTrayProcessCache(seen map[uint32]struct{}) {
	trayProcessCache.mu.Lock()
	for pid := range trayProcessCache.entries {
		if _, alive := seen[pid]; !alive {
			delete(trayProcessCache.entries, pid)
		}
	}
	trayProcessCache.mu.Unlock()
}

// processesByPath maps the IDs of running processes to their lower-case
// image path, for the wanted lower-case paths only.
func processesByPath(wanted map[string]bool) map[uint32]string {
	out, _ := processesByPathAndActual(wanted)
	return out
}

func processesByPathAndActual(wanted map[string]bool) (map[uint32]string, map[string]bool) {
	if len(wanted) == 0 {
		return nil, nil
	}
	out := make(map[uint32]string)
	actuals := make(map[string]bool)
	includePackaged := false
	names := make(map[string]bool, len(wanted))
	for path := range wanted {
		includePackaged = includePackaged || shellapp.IsPath(path)
		names[strings.ToLower(filepath.Base(path))] = true
	}
	type resolvedImage struct {
		matched string
		actual  string
	}
	resolved := make(map[string]resolvedImage)
	seen := make(map[uint32]struct{}, 256)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	now := time.Now()
	if visitTrayProcesses(func(pid uint32, created int64) bool {
		if pid == 0 {
			return true
		}
		seen[pid] = struct{}{}
		proc, isNew, ok := inspectTrayProcess(pid, created, buf, includePackaged)
		if !ok {
			return true
		}
		image := proc.image
		var res resolvedImage
		if image != "" {
			imageKey := strings.ToLower(image)
			res, ok = resolved[imageKey]
			if !ok || isNew {
				var path, actual string
				if names[strings.ToLower(filepath.Base(image))] {
					actual = canonicalTrayProcessImage(pid, proc)
					path = actual
				}
				if !wanted[path] && trayDirectoryMayHaveCopyRecord(filepath.Dir(image), isNew, now) {
					if source := canonicalIconPath(executablecopy.Source(image)); wanted[source] {
						path = source
						if actual == "" {
							actual = canonicalTrayProcessImage(pid, proc)
						}
					}
				}
				res = resolvedImage{matched: path, actual: actual}
				resolved[imageKey] = res
			}
		}
		if wanted[res.matched] {
			out[pid] = res.matched
			if res.actual != "" {
				actuals[res.actual] = true
			}
		} else if includePackaged && proc.appPath != "" && wanted[proc.appPath] {
			out[pid] = proc.appPath
		}
		return true
	}) {
		pruneTrayProcessCache(seen)
	}
	return out, actuals
}

func processPath(pid uint32) string {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	return canonicalIconPath(processImagePath(pid, buf))
}

func processMatchesPath(pid uint32, path string) bool {
	if shellapp.IsPath(path) {
		return strings.EqualFold(shellapp.ProcessPath(pid), path)
	}
	actual := processPath(pid)
	return strings.EqualFold(actual, path) || strings.EqualFold(canonicalIconPath(executablecopy.Source(actual)), path)
}

// Explorer filters by the actual owner image. Include verified runtime copies
// while retaining configured paths for processes that have not started yet.
func expandSelectionPaths(paths []string) []string {
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		if strings.EqualFold(filepath.Ext(path), ".exe") {
			wanted[path] = true
		}
	}
	_, actuals := processesByPathAndActual(wanted)
	for actual := range actuals {
		wanted[actual] = true
	}
	for _, path := range paths {
		wanted[path] = true
	}
	result := make([]string, 0, len(wanted))
	for path := range wanted {
		result = append(result, path)
	}
	sort.Strings(result)
	return result
}

// processImagePath leaves canonicalization to the caller so a snapshot can
// reuse both its path buffer and the resolution of repeated image paths.
func processImagePath(pid uint32, buf []uint16) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func canonicalIconPath(path string) string {
	if path == "" {
		return ""
	}
	if shellapp.IsPath(path) {
		return strings.ToLower(shellapp.PathPrefix + shellapp.ID(path))
	}
	// Resolve the opened file, including directory junctions. EvalSymlinks
	// does not follow mount-point reparse tags on current Go versions, so a
	// configured junction alias otherwise never matches the process image.
	// Zero access and full sharing avoid requiring file-read privileges or
	// blocking an application update while querying its identity.
	if name, err := windows.UTF16PtrFromString(path); err == nil {
		h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			buf := make([]uint16, windows.MAX_LONG_PATH+1)
			n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
			windows.CloseHandle(h)
			if err == nil && n < uint32(len(buf)) {
				path = windows.UTF16ToString(buf[:n])
				if strings.HasPrefix(path, `\\?\UNC\`) {
					path = `\\` + path[len(`\\?\UNC\`):]
				} else {
					path = strings.TrimPrefix(path, `\\?\`)
				}
			}
		}
	}
	return strings.ToLower(filepath.Clean(path))
}

var (
	enumMu      sync.Mutex
	enumResult  []win.HWND
	enumWindows = syscall.NewCallback(func(hwnd win.HWND, _ uintptr) uintptr {
		enumResult = append(enumResult, hwnd)
		return 1
	})
)

// allWindows returns top-level and message-only windows.
func allWindows() []win.HWND {
	enumMu.Lock()
	enumResult = nil
	_ = windows.EnumWindows(enumWindows, nil)
	out := enumResult
	enumResult = nil
	enumMu.Unlock()
	var after uintptr
	for {
		hwnd, _, _ := procFindWindowExW.Call(hwndMessage, after, 0, 0)
		if hwnd == 0 {
			return out
		}
		out = append(out, win.HWND(hwnd))
		after = hwnd
	}
}
