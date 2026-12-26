//go:build !windows

package ops

type fileIdentity struct {
	volumeSerial uint32
	fileIndex    uint64
	links        uint32
}

func queryFileIdentity(string) (fileIdentity, bool) { return fileIdentity{}, false }

func ScanDrives() []DriveCandidate { return nil }
