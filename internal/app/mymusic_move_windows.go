package app

import "golang.org/x/sys/windows"

func mmMoveNew(from, to string) error {
	src, err := downloadLyricsWindowsPath(from)
	if err != nil {
		return err
	}
	dst, err := downloadLyricsWindowsPath(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(src, dst)
}
