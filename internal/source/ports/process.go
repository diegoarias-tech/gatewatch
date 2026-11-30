package ports

import (
	"io/fs"
	"path"
	"strconv"
	"strings"
)

// processNames maps socket inodes to the command name of a process holding them; unreadable entries are skipped.
func processNames(fsys fs.FS, inodes map[uint64]bool) map[uint64]string {
	names := make(map[uint64]string)
	if len(inodes) == 0 {
		return names
	}
	procs, err := fs.ReadDir(fsys, "proc")
	if err != nil {
		return names
	}
	for _, p := range procs {
		if _, err := strconv.Atoi(p.Name()); err != nil {
			continue
		}
		dir := path.Join("proc", p.Name(), "fd")
		fds, err := fs.ReadDir(fsys, dir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := fs.ReadLink(fsys, path.Join(dir, fd.Name()))
			if err != nil {
				continue
			}
			inode, ok := socketInode(target)
			if !ok || !inodes[inode] {
				continue
			}
			if _, seen := names[inode]; seen {
				continue
			}
			comm, err := fs.ReadFile(fsys, path.Join("proc", p.Name(), "comm"))
			if err != nil {
				continue
			}
			names[inode] = strings.TrimSpace(string(comm))
		}
	}
	return names
}

func socketInode(link string) (uint64, bool) {
	s, ok := strings.CutPrefix(link, "socket:[")
	if !ok {
		return 0, false
	}
	s, ok = strings.CutSuffix(s, "]")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}
