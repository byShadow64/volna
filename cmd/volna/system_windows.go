package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func engineBase() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "Volna")
	if err := os.MkdirAll(path, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Type() != os.ModeDir {
		return "", errors.New("Папка Волны в Program Files недоступна или является ссылкой")
	}
	return path, nil
}

func checkConflict() error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		switch strings.ToLower(windows.UTF16ToString(entry.ExeFile[:])) {
		case "winws2.exe", "winws.exe":
			return errors.New("Уже работает другая копия zapret. Остановите её перед запуском системного профиля")
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return nil
}

func lock() (func(), error) {
	id, _ := windows.UTF16PtrFromString(`Global\VolnaSystemEngine-v1`)
	h, err := windows.CreateMutex(nil, false, id)
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, errors.New("Не удалось запустить системный режим. Проверьте, не открыта ли другая копия Волны с правами администратора")
	}
	return func() { windows.CloseHandle(h) }, nil
}

func redirected() bool {
	for _, stream := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		kind, err := windows.GetFileType(windows.Handle(stream.Fd()))
		if err != nil || kind != windows.FILE_TYPE_PIPE {
			return false
		}
	}
	return true
}
