package process

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Run(ctx context.Context, executable string, args []string, dir string, output io.Writer) error {
	return RunWithStderr(ctx, executable, args, dir, output, nil)
}

// A non-nil stderr file keeps diagnostics separate from structured stdout.
func RunWithStderr(ctx context.Context, executable string, args []string, dir string, output io.Writer, stderr *os.File) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	defer writer.Close()
	input, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer input.Close()
	files := []*os.File{input, writer}
	if stderr != nil {
		files = append(files, stderr)
	}
	handles := make([]windows.Handle, len(files))
	for i, file := range files {
		current := windows.CurrentProcess()
		if err := windows.DuplicateHandle(current, windows.Handle(file.Fd()), current, &handles[i], 0, true, windows.DUPLICATE_SAME_ACCESS); err != nil {
			return err
		}
		defer func(index int) {
			if handles[index] != 0 {
				windows.CloseHandle(handles[index])
			}
		}(i)
	}
	attributes, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return err
	}
	defer attributes.Delete()
	const jobListAttribute = 0x0002000d
	if err := attributes.Update(jobListAttribute, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return err
	}
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); err != nil {
		return err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Flags = windows.STARTF_USESTDHANDLES
	startup.StdInput, startup.StdOutput, startup.StdErr = handles[0], handles[1], handles[1]
	if stderr != nil {
		startup.StdErr = handles[2]
	}
	name, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{executable}, args...)))
	if err != nil {
		return err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var process windows.ProcessInformation
	if err := windows.CreateProcess(name, command, nil, nil, true, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_NO_WINDOW, nil, cwd, &startup.StartupInfo, &process); err != nil {
		return err
	}
	windows.CloseHandle(process.Thread)
	defer windows.CloseHandle(process.Process)
	// Release the parent's writer handles so the reader reaches EOF after the tree exits.

	writer.Close()
	windows.CloseHandle(handles[1])
	handles[1] = 0
	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(output, reader)
		if err != nil {
			_, _ = io.Copy(io.Discard, reader)
		}
		drained <- err
	}()
	type accounting struct {
		Times                             [4]int64
		Faults, Total, Active, Terminated uint32
	}
	var counts accounting
	var cancelled bool
	for {
		if ctx.Err() != nil && !cancelled {
			if err := terminateAndWait(job); err == nil {
				cancelled = true
			}
		}
		if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&counts)), uint32(unsafe.Sizeof(counts)), nil); err == nil && counts.Active == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := windows.WaitForSingleObject(process.Process, windows.INFINITE); err != nil {
		return err
	}
	if err := <-drained; err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process.Process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("process exited with code %d", code)
	}
	return nil
}

// Windows can report zero active members before their process handles signal.
func terminateAndWait(job windows.Handle) error {
	var ids []uintptr
	for capacity := 16; ; capacity *= 2 {
		// The list starts with two DWORD counts followed by pointer-sized PIDs.
		buffer := make([]uintptr, capacity+1)
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&buffer[0])), uint32(uintptr(len(buffer))*unsafe.Sizeof(buffer[0])), nil)
		if err == windows.ERROR_MORE_DATA {
			continue
		}
		if err != nil {
			return err
		}
		count := *(*uint32)(unsafe.Add(unsafe.Pointer(&buffer[0]), 4))
		ids = buffer[1 : 1+int(count)]
		break
	}
	var members []windows.Handle
	checkMembership := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
	for _, pid := range ids {
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err == nil {
			var belongs int32
			ok, _, _ := checkMembership.Call(uintptr(handle), uintptr(job), uintptr(unsafe.Pointer(&belongs)))
			if ok == 0 || belongs == 0 {
				windows.CloseHandle(handle)
				continue
			}
			members = append(members, handle)
			defer windows.CloseHandle(handle)
		}
	}
	if err := windows.TerminateJobObject(job, 1); err != nil {
		return err
	}
	for _, handle := range members {
		if _, err := windows.WaitForSingleObject(handle, windows.INFINITE); err != nil {
			return err
		}
	}
	return nil
}
