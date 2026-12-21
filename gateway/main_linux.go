package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func asPackage() bool {
	if os.Geteuid() != 0 {
		return true
	}
	account, err := user.Lookup("nasmetrics")
	if err != nil {
		return false
	}
	uid, uidErr := strconv.Atoi(account.Uid)
	gid, gidErr := strconv.Atoi(account.Gid)
	return uidErr == nil && gidErr == nil && uid > 0 && gid > 0 &&
		syscall.Setgroups(nil) == nil && syscall.Setgid(gid) == nil && syscall.Setuid(uid) == nil
}

func administrator() bool {
	if os.Getenv("HTTP_COOKIE") == "" || asPackage() == false {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "/usr/syno/synoman/webman/modules/authenticate.cgi").Output()
	name := strings.TrimSpace(string(raw))
	if err != nil || name == "" || strings.ContainsAny(name, "\r\n") {
		return false
	}
	groups, err := exec.CommandContext(ctx, "/usr/bin/id", "-G", "--", name).Output()
	if err != nil {
		return false
	}
	for _, gid := range strings.Fields(string(groups)) {
		if gid == "101" {
			return true
		}
	}
	return false
}

// Обновление не проходит через сборщик с доступом к данным чужих процессов.
func handleUpdate(body []byte) bool {
	var request struct {
		Update  string
		Version json.RawMessage
	}
	if json.Unmarshal(body, &request) != nil || request.Update == "" {
		return false
	}
	fmt.Print("\r\n")
	args := []string{request.Update}
	switch request.Update {
	case "check", "status":
	case "install":
		var version string
		if json.Unmarshal(request.Version, &version) != nil || version == "" {
			fmt.Print(`{"State":"failed"}`)
			return true
		}
		args = append(args, version)
	default:
		fmt.Print(`{"State":"failed"}`)
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/var/packages/TaskManager/target/bin/updater", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	reply, err := cmd.Output()
	if err != nil || json.Valid(reply) == false {
		fmt.Print(`{"State":"unavailable"}`)
	} else {
		_, _ = os.Stdout.Write(reply)
	}
	return true
}

func main() {
	fmt.Print("Content-Type: application/json; charset=utf-8\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\n")
	if os.Getenv("REQUEST_METHOD") != "POST" || os.Getenv("CONTENT_TYPE") != "application/json" ||
		os.Getenv("HTTP_X_TASK_MANAGER") != "1" || administrator() == false {
		fmt.Print("Status: 403 Forbidden\r\n\r\n{\"Error\":\"auth\"}")
		return
	}
	length, err := strconv.Atoi(os.Getenv("CONTENT_LENGTH"))
	if err != nil || length < 2 || length > 1024 {
		fmt.Print("Status: 400 Bad Request\r\n\r\n{}")
		return
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(os.Stdin, body); err != nil || handleUpdate(body) {
		return
	}
	conn, err := net.DialTimeout("unix", "/var/packages/TaskManager/var/monitor.sock", time.Second)
	if err != nil {
		fmt.Print("Status: 503 Service Unavailable\r\n\r\n{\"Error\":\"offline\"}")
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(12 * time.Second))
	if _, err = conn.Write(body); err != nil {
		return
	}
	if unix, ok := conn.(*net.UnixConn); ok {
		_ = unix.CloseWrite()
	}
	var output io.Writer = os.Stdout
	for _, encoding := range strings.Split(os.Getenv("HTTP_ACCEPT_ENCODING"), ",") {
		if strings.TrimSpace(encoding) == "gzip" {
			fmt.Print("Content-Encoding: gzip\r\n")
			compressed, _ := gzip.NewWriterLevel(os.Stdout, gzip.BestSpeed)
			defer func() { _ = compressed.Close() }()
			output = compressed
			break
		}
	}
	fmt.Print("\r\n")
	_, _ = io.Copy(output, conn)
}
