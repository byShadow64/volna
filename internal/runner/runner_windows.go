package runner

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IsAdmin checks effective privileges. A restricted token can be elevated with its
// Administrators SID is deny-only. Match the desktop's effective membership
// check before touching Program Files, global locks or system DNS rules.
func IsAdmin() bool {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	group, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := windows.Token(0).IsMember(group)
	return err == nil && member
}

type winChild struct {
	job     windows.Handle
	process windows.Handle
}

// Keep paths, arguments, inherited environment and engine output out of the UI.
func windowsError(task string, err error) error {
	var code syscall.Errno
	if errors.As(err, &code) {
		return fmt.Errorf("%s (код Windows %d)", task, uint32(code))
	}
	return errors.New(task)
}

// Only fixed system paths are needed by the engine. Do not pass the
// desktop's proxy credentials, application tokens or user-controlled
// DLL/script search paths to an elevated third-party process.
func engineEnvironment() ([]uint16, error) {
	root, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return nil, err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	// CreateProcess requires a case-insensitively sorted UTF-16 block,
	// with a final empty entry.
	values := []string{
		"ComSpec=" + filepath.Join(system, "cmd.exe"),
		"Path=" + system,
		"SystemDrive=" + filepath.VolumeName(root),
		"SystemRoot=" + root,
		"windir=" + root,
	}
	return utf16.Encode([]rune(strings.Join(values, "\x00") + "\x00\x00")), nil
}

func launch(dir string, args []string) (c child, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, errors.New("Неверная папка движка")
	}
	exe := filepath.Join(dir, "winws2.exe")
	app, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return nil, errors.New("Неверный путь к движку")
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return nil, errors.New("Неверная папка движка")
	}
	cmd, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	if err != nil {
		return nil, errors.New("Недопустимый символ в параметрах движка")
	}

	// The unnamed job handle is never inherited. Closing it, including on an
	// abrupt exit of this application, terminates this launch and its children.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, windowsError("Не удалось создать группу процессов", err)
	}
	defer func() {
		if c == nil {
			windows.CloseHandle(job)
		}
	}()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	// SetInformationJobObject takes a uintptr rather than a typed pointer.
	var pin runtime.Pinner
	pin.Pin(&limits)
	defer pin.Unpin()
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, windowsError("Не удалось включить автоматическую остановку", err)
	}

	// PROC_THREAD_ATTRIBUTE_JOB_LIST binds at creation (Windows 10+), so
	// there is no interval in which the engine could be orphaned.
	const jobList = 0x0002000d
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, windowsError("Не удалось подготовить запуск", err)
	}
	defer attrs.Delete()
	if err := attrs.Update(jobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return nil, windowsError("Не удалось назначить группу процессов", err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	env, err := engineEnvironment()
	if err != nil {
		return nil, windowsError("Не удалось подготовить запуск", err)
	}
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT
	var info windows.ProcessInformation
	if err := windows.CreateProcess(app, cmd, nil, nil, false, flags, &env[0], cwd, &si.StartupInfo, &info); err != nil {
		return nil, windowsError("Не удалось запустить winws2.exe", err)
	}
	windows.CloseHandle(info.Thread)
	return winChild{job: job, process: info.Process}, nil
}

func (c winChild) wait() error {
	defer windows.CloseHandle(c.process)
	if _, err := windows.WaitForSingleObject(c.process, windows.INFINITE); err != nil {
		return windowsError("Не удалось дождаться завершения движка", err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(c.process, &code); err != nil {
		return windowsError("Не удалось узнать код выхода движка", err)
	}
	if code == DLLInitFailed {
		return ErrDLLInit
	}
	if code != 0 {
		return fmt.Errorf("Движок завершился с кодом %d. Проверьте права администратора и наличие других запущенных копий", code)
	}
	return nil
}

func (c winChild) closeJob() error {
	if err := windows.CloseHandle(c.job); err != nil {
		return windowsError("Не удалось остановить движок", err)
	}
	return nil
}
