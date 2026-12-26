//go:build windows

package ops

import (
	"golang.org/x/sys/windows"
)

type fileIdentity struct {
	volumeSerial uint32
	fileIndex    uint64
	links        uint32
}

// queryFileIdentity 使用 Win32 GetFileInformationByHandle 获取文件卷序号、文件索引与硬链接计数，
// 用于在完整自包含备份前准确预估硬链接展开后的物理目标盘空间。
func queryFileIdentity(path string) (fileIdentity, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fileIdentity{}, false
	}
	h, err := windows.CreateFile(
		p,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil || h == windows.InvalidHandle {
		return fileIdentity{}, false
	}
	defer windows.CloseHandle(h)

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return fileIdentity{}, false
	}
	return fileIdentity{
		volumeSerial: info.VolumeSerialNumber,
		fileIndex:    (uint64(info.FileIndexHigh) << 32) | uint64(info.FileIndexLow),
		links:        info.NumberOfLinks,
	}, true
}

// ScanDrives 枚举本机可用于备份/迁移的非系统可移动盘与固定数据盘。
func ScanDrives() []DriveCandidate {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	sysDrive := systemDriveLetter()
	var out []DriveCandidate
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := byte('A' + i)
		if letter == sysDrive {
			continue
		}
		root := string([]byte{letter, ':', '\\'})
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dtype := windows.GetDriveType(rootPtr)
		if dtype != windows.DRIVE_REMOVABLE && dtype != windows.DRIVE_FIXED {
			continue
		}
		var freeAvail, totalBytes, totalFree uint64
		_ = windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree)
		if totalBytes == 0 {
			continue
		}
		var volName [261]uint16
		var fsName [261]uint16
		_ = windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), nil, nil, nil, &fsName[0], uint32(len(fsName)))
		kindLabel := "固定盘"
		if dtype == windows.DRIVE_REMOVABLE {
			kindLabel = "可移动"
		}
		out = append(out, DriveCandidate{
			Root:        root,
			Label:       windows.UTF16ToString(volName[:]),
			DriveType:   kindLabel,
			IsRemovable: dtype == windows.DRIVE_REMOVABLE,
			FileSystem:  windows.UTF16ToString(fsName[:]),
			FreeBytes:   freeAvail,
			TotalBytes:  totalBytes,
		})
	}
	return out
}
