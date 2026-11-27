package db

import (
	"fmt"
	"os"
	"path/filepath"
)

// ServiceLock protects the data directory during serving or restoring. The OS
// releases the lock on process exit, so a crash cannot leave a permanent lock.
type ServiceLock struct{ file *os.File }

// AcquireServiceLock refuses to share a data directory with another service.
func AcquireServiceLock(dataDir string) (*ServiceLock, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, dataAccessError(dataDir, err)
	}
	file, err := os.OpenFile(filepath.Join(dataDir, "cinesail.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, dataAccessError(dataDir, err)
	}
	if err = lockFile(file, true); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("data directory is in use by a running service: %w", err)
	}
	return &ServiceLock{file: file}, nil
}

// Close releases the lock without deleting the file, avoiding inode races.
func (l *ServiceLock) Close() error { return l.file.Close() }

// MaintenanceLock keeps database replacement separate from online operations.
// Backup and password reset share a lock; restore holds it exclusively.
type MaintenanceLock struct{ file *os.File }

// AcquireMaintenanceLock immediately rejects an incompatible maintenance job.
// A separate lock permits normal maintenance while the service is running.
func AcquireMaintenanceLock(dataDir string, exclusive bool) (*MaintenanceLock, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dataDir, "cinesail.maintenance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(file, exclusive); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("another incompatible database maintenance operation is running: %w", err)
	}
	return &MaintenanceLock{file: file}, nil
}

// Close releases the maintenance lock; the file remains to avoid inode races.
func (l *MaintenanceLock) Close() error { return l.file.Close() }
