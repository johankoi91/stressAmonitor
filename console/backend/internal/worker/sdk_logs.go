package worker

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// SDK 2.6.6 writes these underneath <process>/service-NNN.
var sdkLogPath = regexp.MustCompile(`^[^/]+/service-[0-9]+/((sdk|agoraapi)(\.[0-9]+)?\.log(\.[0-9]+(\.dec)?)?|compressed/[^/]+\.zip)$`)

func cleanSDKLogs(nodeDir string) error {
	var firstErr error
	// WalkDir does not follow symlinks. Keep cleaning other services if one file fails.
	err := filepath.WalkDir(nodeDir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			var rel string
			rel, err = filepath.Rel(nodeDir, path)
			if err == nil && sdkLogPath.MatchString(filepath.ToSlash(rel)) {
				err = os.Remove(path)
			}
		}
		if firstErr == nil && err != nil && !errors.Is(err, fs.ErrNotExist) {
			firstErr = err
		}
		return nil
	})
	return errors.Join(firstErr, err)
}
