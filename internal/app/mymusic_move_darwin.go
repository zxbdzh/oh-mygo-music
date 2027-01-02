package app

import "golang.org/x/sys/unix"

func mmMoveNew(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
