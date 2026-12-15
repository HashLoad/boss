// Package pkgmanager provides convenient access to package operations.
// This package acts as a facade to avoid circular dependencies and provide
// easy access to package service from anywhere in the codebase.
package pkgmanager

import (
	"errors"
	"sync"

	"github.com/hashload/boss/internal/core/domain"
	"github.com/hashload/boss/internal/core/services/packages"
)

var (
	//nolint:gochecknoglobals // Singleton pattern for package manager
	instance   *packages.PackageService
	instanceMu sync.RWMutex //nolint:gochecknoglobals // Singleton mutex
)

// SetInstance sets the global package service instance.
// This should be called during application initialization (in setup package).
func SetInstance(packageService *packages.PackageService) {
	instanceMu.Lock()
	defer instanceMu.Unlock()
	instance = packageService
}

// GetInstance returns the global package service instance.
func GetInstance() *packages.PackageService {
	instanceMu.RLock()
	defer instanceMu.RUnlock()
	return instance
}

// requireInstance returns the global package service instance, or an
// error when SetInstance was never called (e.g. a caller that bypassed
// setup.Initialize) instead of dereferencing a nil instance.
func requireInstance() (*packages.PackageService, error) {
	svc := GetInstance()
	if svc == nil {
		return nil, errors.New("pkgmanager not initialized: SetInstance was not called")
	}
	return svc, nil
}

// LoadPackage loads the current project's package file.
// This is a convenience function that uses the global service instance.
func LoadPackage() (*domain.Package, error) {
	svc, err := requireInstance()
	if err != nil {
		return nil, err
	}
	return svc.LoadCurrent()
}

// LoadPackageOther loads a package from a specific path.
// This is a convenience function that uses the global service instance.
func LoadPackageOther(path string) (*domain.Package, error) {
	svc, err := requireInstance()
	if err != nil {
		return nil, err
	}
	return svc.Load(path)
}

// SavePackage saves a package to a specific path.
func SavePackage(pkg *domain.Package, path string) error {
	svc, err := requireInstance()
	if err != nil {
		return err
	}
	return svc.Save(pkg, path)
}

// SavePackageCurrent saves the current project's package file.
func SavePackageCurrent(pkg *domain.Package) error {
	svc, err := requireInstance()
	if err != nil {
		return err
	}
	return svc.SaveCurrent(pkg)
}
