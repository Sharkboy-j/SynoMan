package main

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type containerName struct {
	name    string
	expires time.Time
}

var (
	dockerIDPattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	dockerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	dockerRoots       = []string{
		"/var/packages/ContainerManager/var/docker/containers",
		"/var/packages/Docker/var/docker/containers",
		"/var/lib/docker/containers",
	}
)

func dockerID(path string) string {
	id, ok := strings.CutPrefix(path, "/docker/")
	if ok == false {
		id, ok = strings.CutPrefix(path, "/system.slice/docker-")
		if ok == false {
			return ""
		}
		id, ok = strings.CutSuffix(id, ".scope")
	}
	if ok && dockerIDPattern.MatchString(id) {
		return id
	}
	return ""
}

func (c *processCollector) resolveContainers(now time.Time) {
	if c.containers == nil {
		c.containers = make(map[string]containerName)
	}
	// Ограничиваем и повторные чтения при отсутствии прав, и срок жизни имён после переименования.
	for id, cached := range c.containers {
		if now.Before(cached.expires) == false {
			delete(c.containers, id)
		}
	}
	for path, group := range c.groups {
		id := dockerID(path)
		if group == nil || id == "" {
			continue
		}
		cached, ok := c.containers[id]
		if ok == false {
			cached.expires = now.Add(30 * time.Second)
			for _, root := range dockerRoots {
				cached.name = readContainerName(root, id)
				if cached.name != "" {
					break
				}
			}
			c.containers[id] = cached
		}
		group.Container = cached.name
		if group.Container == "" {
			group.Container = id[:12]
		}
	}
}

func readContainerName(root, id string) string {
	// Путь DSM до хранилища может быть ссылкой. Начиная с containers ссылки не разрешаем.
	const flags = syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW
	parent, err := syscall.Open(root, flags|syscall.O_DIRECTORY, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = syscall.Close(parent) }()
	dir, err := syscall.Openat(parent, id, flags|syscall.O_DIRECTORY, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = syscall.Close(dir) }()
	fd, err := syscall.Openat(dir, "config.v2.json", flags|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	file := os.NewFile(uintptr(fd), "config.v2.json")
	defer func() { _ = file.Close() }()
	const maxConfig = 1024 * 1024
	info, err := file.Stat()
	if err != nil || info.Mode().IsRegular() == false || info.Size() > maxConfig {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxConfig+1))
	defer clear(raw)
	var config struct{ ID, Name string }
	if err != nil || len(raw) > maxConfig || json.Unmarshal(raw, &config) != nil || config.ID != id {
		return ""
	}
	name := strings.TrimPrefix(config.Name, "/")
	if dockerNamePattern.MatchString(name) == false {
		return ""
	}
	return name
}
