package archive

import "errors"

var (
	// ErrPasswordRequired indicates the archive (or entry) is encrypted and requires a password.
	ErrPasswordRequired = errors.New("archive requires a password")
	// ErrWrongPassword indicates the supplied password could not decrypt the archive or entry.
	ErrWrongPassword = errors.New("incorrect archive password")
	// ErrBackendNotFound indicates an external 7-Zip or NanaZip CLI is required but not installed.
	ErrBackendNotFound = errors.New("7-Zip or NanaZip is required to open this archive")
	// ErrEntryTooLarge indicates an archive entry exceeds the safe decode byte limit.
	ErrEntryTooLarge = errors.New("archive entry exceeds safe size limit")
	// ErrEntryNotFound indicates the requested entry does not exist in the archive.
	ErrEntryNotFound = errors.New("archive entry not found")
	// errEncryptedZip signals the built-in archive/zip backend encountered an encrypted entry
	// and should fall back to the external 7-Zip/NanaZip backend.
	errEncryptedZip = errors.New("encrypted zip requires external 7-Zip/NanaZip backend")
)
