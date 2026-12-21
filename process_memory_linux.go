package main

import (
	"bytes"
	"path/filepath"
	"strconv"
	"syscall"
)

func memoryGroupPath(raw []byte) (name string, unified bool) {
	// В гибридной иерархии у контроллера памяти может быть отдельная строка v1.
	var v2 []byte
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		hierarchy, rest, _ := bytes.Cut(line, []byte(":"))
		controllers, path, ok := bytes.Cut(rest, []byte(":"))
		if ok == false {
			continue
		}
		if string(hierarchy) == "0" && len(controllers) == 0 {
			v2 = path
			continue
		}
		for controller := range bytes.SplitSeq(controllers, []byte(",")) {
			if string(controller) == "memory" {
				return string(path), false
			}
		}
	}
	return string(v2), true
}

func (c *processCollector) processGroup(dir int) *groupMemory {
	name, unified := memoryGroupPath(c.readFile(dir, "cgroup"))
	// Корневая группа включает весь NAS, её счётчики нельзя приписывать процессу.
	if len(name) < 2 || name[0] != '/' || filepath.Clean(name) != name {
		return nil
	}
	group, seen := c.groups[name]
	if seen == false {
		group = c.readGroupMemory(name, unified)
		c.groups[name] = group
	}
	return group
}

func (c *processCollector) readGroupMemory(name string, unified bool) *groupMemory {
	root, usage, cacheKey := "/sys/fs/cgroup/memory", "memory.usage_in_bytes", "total_cache"
	if unified {
		root, usage, cacheKey = "/sys/fs/cgroup", "memory.current", "file"
	}
	dir, err := syscall.Open(root+name, syscall.O_DIRECTORY|syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = syscall.Close(dir) }()
	total, err := strconv.ParseUint(string(bytes.TrimSpace(c.readFile(dir, usage))), 10, 64)
	if err != nil {
		return nil
	}
	for line := range bytes.SplitSeq(c.readFile(dir, "memory.stat"), []byte("\n")) {
		key, count, ok := bytes.Cut(line, []byte(" "))
		if ok && string(key) == cacheKey {
			cache, err := strconv.ParseUint(string(bytes.TrimSpace(count)), 10, 64)
			if err != nil {
				return nil
			}
			// Кэш уже учтён в общем объёме. Между чтениями двух файлов он мог вырасти.
			return &groupMemory{Name: name, Cache: min(cache, total), Total: total}
		}
	}
	return nil
}
