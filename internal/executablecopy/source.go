// Package executablecopy recognizes renamed runtime images with an explicit
// source record. Names or identical bytes alone must not associate a service
// (which may use the same binary) with the application's UI.
package executablecopy

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type entry struct {
	record, image, source os.FileInfo
	path                  string
	verified              bool
}

var cache = struct {
	sync.Mutex
	entries map[string]entry
}{entries: make(map[string]entry)}

// HasRecordInDir reports whether dir currently contains an adjacent runtime-copy
// record (grant.json or launch.json). Batch process scans use it once per unique
// directory before inspecting individual images.
func HasRecordInDir(dir string) bool {
	if dir == "" {
		return false
	}
	return regularFileExists(filepath.Join(dir, "grant.json")) || regularFileExists(filepath.Join(dir, "launch.json"))
}

// Source returns the original executable only while the adjacent grant.json
// (or launch.json for a non-elevated copy) names this image and its bytes equal
// the original. These records are used by launchers such as Argus. An update,
// replacement or record change invalidates the cached content check.
func Source(image string) string {
	if !strings.EqualFold(filepath.Ext(image), ".exe") {
		return ""
	}
	dir := filepath.Dir(image)
	recordPath := filepath.Join(dir, "grant.json")
	if !regularFileExists(recordPath) {
		recordPath = filepath.Join(dir, "launch.json")
		if !regularFileExists(recordPath) {
			return ""
		}
	}
	recordInfo, err := os.Stat(recordPath)
	if err != nil || !recordInfo.Mode().IsRegular() || recordInfo.Size() > 65536 {
		return ""
	}
	imageInfo, err := os.Stat(image)
	if err != nil || !imageInfo.Mode().IsRegular() {
		return ""
	}
	cache.Lock()
	defer cache.Unlock()
	old, found := cache.entries[image]
	if found && sameFile(old.record, recordInfo) && sameFile(old.image, imageInfo) {
		sourceInfo, err := os.Stat(old.path)
		if err == nil && sameFile(old.source, sourceInfo) {
			if old.verified {
				return old.path
			}
			return ""
		}
	}
	raw, err := os.ReadFile(recordPath)
	if err != nil {
		return ""
	}
	var record struct {
		Image  string `json:"image"`
		Source string `json:"source"`
	}
	if json.Unmarshal(raw, &record) != nil || !strings.EqualFold(record.Image, filepath.Base(image)) ||
		!filepath.IsAbs(record.Source) || !strings.EqualFold(filepath.Ext(record.Source), ".exe") || strings.EqualFold(filepath.Clean(record.Source), filepath.Clean(image)) {
		return ""
	}
	sourceInfo, err := os.Stat(record.Source)
	if err != nil || !sourceInfo.Mode().IsRegular() {
		return ""
	}
	result := entry{record: recordInfo, image: imageInfo, source: sourceInfo, path: record.Source}
	if imageInfo.Size() == sourceInfo.Size() {
		a, errA := digest(image)
		b, errB := digest(record.Source)
		result.verified = errA == nil && errB == nil && a == b
	}
	cache.entries[image] = result
	if result.verified {
		return result.path
	}
	return ""
}

func sameFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime() == b.ModTime()
}

func digest(path string) ([32]byte, error) {
	var sum [32]byte
	file, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return sum, err
	}
	copy(sum[:], hash.Sum(nil))
	return sum, nil
}
