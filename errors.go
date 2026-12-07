package settings

import(
	"errors"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/encryption"
	"github.com/abdulsalamalkhatib96/laravel-go-settings/scope"
)
var(
	ErrNotFound=repository.ErrNotFound
	ErrVersionConflict=repository.ErrVersionConflict
	ErrEncryptionFailed=encryption.ErrEncryptionFailed
	ErrUnknownScope=scope.ErrUnknownScope
	ErrInvalidType=errors.New("settings: invalid type")
	ErrInvalidValue=errors.New("settings: invalid value")
	ErrMissingSetting=errors.New("settings: missing setting")
	ErrDuplicateGroup=errors.New("settings: duplicate group")
	ErrLockedSetting=errors.New("settings: locked setting")
	ErrRepositoryUnavailable=errors.New("settings: repository unavailable")
	ErrUnregistered=errors.New("settings: definition not registered")
	ErrInvalidSnapshot=errors.New("settings: invalid snapshot")
	ErrMigrationFailed=errors.New("settings: migration failed")
)
