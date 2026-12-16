//go:build !linux

package tiledelete

import "errors"

// xbind wipes on Linux only (keys_linux.go): elsewhere every act refuses,
// and nothing is destroyed.
var errWipeLinux = errors.New("wiping a deleted tile needs Linux")

func VolumeDirs(string, *Record) (vols, nss []string, err error) { return nil, nil, errWipeLinux }

func DestroyVolumeKeys(string, *Record, bool) (n, overwritten int, err error) {
	return 0, 0, errWipeLinux
}

func VolumeKeysLeft(string, *Record) ([]string, error) { return nil, errWipeLinux }

func RemoveSealed(string, *Record, bool) (int, error) { return 0, errWipeLinux }

func HoldLeft(string, string) ([]string, error) { return nil, errWipeLinux }

func RemoveHold(string, string, bool) error { return errWipeLinux }

func DestroyFile(string, string, string, bool) (bool, error) { return false, errWipeLinux }

func RemoveEmptyDirs(string, string, int) ([]string, error) { return nil, errWipeLinux }
