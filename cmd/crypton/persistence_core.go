package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// atomicWriteJSONDurable performs a crash-safe write with:
// 1. Unique temp file in the target directory (never races on a fixed ".tmp" name).
// 2. Mode 0600 + explicit fsync (FlushFileBuffers on Windows).
// 3. Rotating verified backup ("<path>.bak") preserved whenever the existing file is valid JSON.
// 4. Bounded rename retries for transient Windows file-indexer / antivirus locks.
func atomicWriteJSONDurable(targetPath string, data []byte) error {
	if targetPath == "" {
		return fmt.Errorf("empty target path")
	}
	if !json.Valid(data) {
		return fmt.Errorf("refusing to persist invalid JSON to %s", filepath.Base(targetPath))
	}
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(targetPath)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanupTmp()
		return err
	}
	_ = tmp.Chmod(0o600)
	if err := tmp.Sync(); err != nil {
		cleanupTmp()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	// Snapshot the previous good file to .bak before replacing it.
	if existing, rerr := os.ReadFile(targetPath); rerr == nil && len(existing) > 0 && json.Valid(existing) {
		bakTmp, berr := os.CreateTemp(dir, filepath.Base(targetPath)+".*.bak.tmp")
		if berr == nil {
			bakTmpPath := bakTmp.Name()
			if _, werr := bakTmp.Write(existing); werr == nil {
				_ = bakTmp.Chmod(0o600)
				_ = bakTmp.Sync()
				_ = bakTmp.Close()
				_ = renameWithRetry(bakTmpPath, targetPath+".bak")
			} else {
				_ = bakTmp.Close()
				_ = os.Remove(bakTmpPath)
			}
		}
	}

	if err := renameWithRetry(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func renameWithRetry(src, dst string) error {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if err := os.Rename(src, dst); err == nil {
			return nil
		} else {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
		}
	}
	return lastErr
}

// readJSONWithBackupFallback reads targetPath; if missing or corrupted JSON (e.g. after power loss),
// it transparently falls back to targetPath+".bak" and reports recoveredFromBackup=true.
func readJSONWithBackupFallback(targetPath string) (raw []byte, recoveredFromBackup bool, err error) {
	if targetPath == "" {
		return nil, false, os.ErrNotExist
	}
	data, rerr := os.ReadFile(targetPath)
	if rerr == nil && len(data) > 0 && json.Valid(data) {
		return data, false, nil
	}
	bakData, berr := os.ReadFile(targetPath + ".bak")
	if berr == nil && len(bakData) > 0 && json.Valid(bakData) {
		return bakData, true, nil
	}
	if rerr != nil {
		return nil, false, rerr
	}
	return nil, false, fmt.Errorf("corrupted JSON in %s and no valid backup", filepath.Base(targetPath))
}
