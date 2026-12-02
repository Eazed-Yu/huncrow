package acp

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	createSuspended     = 0x00000004
	createNoWindow      = 0x08000000
	processSetQuota     = 0x0100
	threadSuspendResume = 0x0002
	snapThread          = 0x00000004
	jobExtendedLimits   = 9
	jobKillOnClose      = 0x00002000
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	createJobObject          = kernel32.NewProc("CreateJobObjectW")
	setInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	assignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	thread32First            = kernel32.NewProc("Thread32First")
	thread32Next             = kernel32.NewProc("Thread32Next")
	openThread               = kernel32.NewProc("OpenThread")
	resumeThread             = kernel32.NewProc("ResumeThread")
)

func startProcessGroup(cmd *exec.Cmd) (func() error, error) {
	handle, _, err := createJobObject.Call(0, 0)
	if handle == 0 {
		return nil, fmt.Errorf("create agent job: %w", err)
	}
	job := syscall.Handle(handle)
	if err := configureAgentJob(job); err != nil {
		return nil, errors.Join(err, syscall.CloseHandle(job))
	}
	// The agent must join the job before it can launch descendants.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP | createSuspended}
	if err := cmd.Start(); err != nil {
		return nil, errors.Join(err, syscall.CloseHandle(job))
	}
	if err := assignAndResume(job, uint32(cmd.Process.Pid)); err != nil {
		killErr := cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errors.Join(err, killErr, syscall.CloseHandle(job))
	}
	return func() error { return syscall.CloseHandle(job) }, nil
}

func configureAgentJob(job syscall.Handle) error {
	// The JOBOBJECT_EXTENDED_LIMIT_INFORMATION ABI places LimitFlags after
	// two int64 fields. Its total size is 144 bytes on 64-bit, 112 on 32-bit.
	var limits [18]uint64
	size := unsafe.Sizeof(limits)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		size = 112
	}
	limits[2] = jobKillOnClose
	ok, _, err := setInformationJobObject.Call(uintptr(job), jobExtendedLimits, uintptr(unsafe.Pointer(&limits[0])), size)
	if ok == 0 {
		return fmt.Errorf("configure agent job: %w", err)
	}
	return nil
}

func assignAndResume(job syscall.Handle, pid uint32) error {
	process, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("open agent process: %w", err)
	}
	defer syscall.CloseHandle(process)
	if ok, _, err := assignProcessToJobObject.Call(uintptr(job), uintptr(process)); ok == 0 {
		return fmt.Errorf("assign agent job: %w", err)
	}
	// os/exec does not retain the primary thread handle from CreateProcess.
	snapshot, err := syscall.CreateToolhelp32Snapshot(snapThread, 0)
	if err != nil {
		return fmt.Errorf("list agent threads: %w", err)
	}
	defer syscall.CloseHandle(snapshot)
	entry := struct {
		size, usage, threadID, ownerPID, basePriority, deltaPriority, flags uint32
	}{size: 28}
	ok, _, callErr := thread32First.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	for ok != 0 {
		if entry.ownerPID == pid {
			return resumeAgentThread(entry.threadID)
		}
		ok, _, callErr = thread32Next.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry)))
	}
	if !errors.Is(callErr, syscall.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("find agent thread: %w", callErr)
	}
	return fmt.Errorf("agent thread for process %d was not found", pid)
}

func resumeAgentThread(id uint32) error {
	thread, _, err := openThread.Call(threadSuspendResume, 0, uintptr(id))
	if thread == 0 {
		return fmt.Errorf("open agent thread: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(thread))
	if previous, _, err := resumeThread.Call(thread); uint32(previous) == ^uint32(0) {
		return fmt.Errorf("resume agent thread: %w", err)
	}
	return nil
}
