package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

const cliUsage = `DGXO Drive

Usage:
  dgxo-drive                 serve (default)
  dgxo-drive admin <command> run an admin command
  dgxo-drive --help          this help

Admin commands:
  status [--json]                       instance summary
  setupchecks [--json]                  first-run / posture checks
  user:list                             list users
  user:add <username> [--display-name NAME] [--admin] [--quota-gb N]
  user:disable <username>               disable + revoke sessions
  user:enable <username>
  user:resetpassword <username>         password via env/prompt
  group:list
  group:add <name>
  maintenance:info                      health counters

Environment:
  DRIVE_DATA_DIR       bootstrap data directory (default ./data)
  DRIVE_CLI_PASSWORD   password for user:add / user:resetpassword
`

type cliEnv struct {
	stdout io.Writer
	stderr io.Writer
	stdin  io.Reader
	getenv func(string) string
}

func runCLI(args []string, stdout, stderr io.Writer, stdin io.Reader,
	getenv func(string) string) int {
	env := cliEnv{stdout: stdout, stderr: stderr, stdin: stdin, getenv: getenv}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprint(stdout, cliUsage)
		return 0
	}
	if args[0] != "admin" || len(args) < 2 {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	cmd, rest := args[1], args[2:]
	st, dataDir, err := env.openStore()
	if err != nil {
		fmt.Fprintf(stderr, "error: open data dir: %v\n", err)
		return 1
	}
	defer st.Close()
	switch cmd {
	case "status":
		return env.cmdStatus(st, dataDir, rest)
	case "setupchecks":
		return env.cmdSetupChecks(st, dataDir, rest)
	case "user:list":
		return env.cmdUserList(st)
	case "user:add":
		return env.cmdUserAdd(st, rest)
	case "user:disable":
		return env.cmdUserSetDisabled(st, rest, true)
	case "user:enable":
		return env.cmdUserSetDisabled(st, rest, false)
	case "user:resetpassword":
		return env.cmdUserResetPassword(st, rest)
	case "group:list":
		return env.cmdGroupList(st)
	case "group:add":
		return env.cmdGroupAdd(st, rest)
	case "maintenance:info":
		return env.cmdMaintenanceInfo(st, dataDir)
	default:
		fmt.Fprintf(stderr, "unknown admin command %q\n\n%s", cmd, cliUsage)
		return 2
	}
}

func (e cliEnv) openStore() (*store.Store, string, error) {
	bootstrap := e.getenv("DRIVE_DATA_DIR")
	if bootstrap == "" {
		bootstrap = "./data"
	}
	abs, err := filepath.Abs(bootstrap)
	if err != nil {
		return nil, "", err
	}
	dataDir, err := store.ResolveDataDir(abs)
	if err != nil {
		return nil, "", err
	}
	st, err := store.Open(dataDir)
	return st, dataDir, err
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func (e cliEnv) printJSON(v any) int {
	enc := json.NewEncoder(e.stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func (e cliEnv) cmdStatus(st *store.Store, dataDir string, args []string) int {
	users, err := st.CountUsers()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	policy, _ := st.GetPolicy()
	health, _ := st.Health()
	status := map[string]any{
		"dataDir":       dataDir,
		"users":         users,
		"setupRequired": users == 0,
		"policy":        policy,
	}
	if health != nil {
		status["activeAdmins"] = health.ActiveAdmins
		status["files"] = health.Files
		status["blobs"] = health.Blobs
		status["dbSizeBytes"] = health.DBSizeBytes
		status["diskFreeBytes"] = health.DiskFreeBytes
	}
	if hasFlag(args, "--json") {
		return e.printJSON(status)
	}
	fmt.Fprintf(e.stdout, "dataDir: %s\nusers: %d\nsetupRequired: %v\n",
		dataDir, users, users == 0)
	if health != nil {
		fmt.Fprintf(e.stdout, "activeAdmins: %d\nfiles: %d\nblobs: %d\n",
			health.ActiveAdmins, health.Files, health.Blobs)
	}
	return 0
}

func (e cliEnv) cmdSetupChecks(st *store.Store, dataDir string, args []string) int {
	users, _ := st.CountUsers()
	policy, _ := st.GetPolicy()
	type check struct {
		ID      string `json:"id"`
		Level   string `json:"level"`
		Message string `json:"message"`
	}
	checks := []check{}
	add := func(id, level, msg string) {
		checks = append(checks, check{id, level, msg})
	}
	if users == 0 {
		add("setup", "warning", "No users yet; first-run setup is still open.")
	} else {
		add("setup", "ok", "Setup complete.")
	}
	if e.getenv("DRIVE_SETUP_ALLOW_LAN") == "1" {
		add("lan-setup", "warning", "DRIVE_SETUP_ALLOW_LAN=1; turn it off after setup.")
	} else {
		add("lan-setup", "ok", "LAN setup without a token is off.")
	}
	if e.getenv("DRIVE_SECURE_COOKIES") == "0" {
		add("secure-cookies", "warning", "DRIVE_SECURE_COOKIES=0 (loopback only).")
	} else {
		add("secure-cookies", "ok", "Secure cookies on.")
	}
	if policy.AllowPublicLinks {
		add("public-links", "ok", "Public links allowed by policy.")
	} else {
		add("public-links", "ok", "Public links disabled by policy.")
	}
	if policy.RequireTOTP {
		add("require-totp", "ok", "Second factor required by policy.")
	}
	if hasFlag(args, "--json") {
		return e.printJSON(map[string]any{
			"dataDir": dataDir, "users": users, "checks": checks})
	}
	for _, c := range checks {
		fmt.Fprintf(e.stdout, "[%s] %s: %s\n", c.Level, c.ID, c.Message)
	}
	return 0
}

func (e cliEnv) cmdUserList(st *store.Store) int {
	users, err := st.ListUsers()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	for _, u := range users {
		disabled, _ := st.UserDisabled(u.ID)
		used, _ := st.UsedBytes(u.ID)
		role := "user"
		if u.IsAdmin {
			role = "admin"
		}
		state := "active"
		if disabled {
			state = "disabled"
		}
		fmt.Fprintf(e.stdout, "%s\t%s\t%s\t%s\tquota=%d used=%d\n",
			u.Username, u.DisplayName, role, state, u.QuotaBytes, used)
	}
	return 0
}

func (e cliEnv) cliPassword() (string, error) {
	if pw := e.getenv("DRIVE_CLI_PASSWORD"); pw != "" {
		return pw, nil
	}
	if f, ok := e.stdin.(*os.File); ok {
		if info, err := f.Stat(); err == nil &&
			info.Mode()&os.ModeCharDevice != 0 {
			return readPasswordNoEcho(f, e.stderr)
		}
	}
	line, err := bufio.NewReader(e.stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no password provided (set DRIVE_CLI_PASSWORD)")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func readPasswordNoEcho(f *os.File, prompt io.Writer) (string, error) {
	fd := f.Fd()
	var oldState syscall.Termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd,
		uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&oldState))); errno != 0 {
		return "", errors.New("cannot read terminal state")
	}
	newState := oldState
	newState.Lflag &^= syscall.ECHO
	newState.Lflag |= syscall.ICANON | syscall.ISIG
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd,
		uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&newState))); errno != 0 {
		return "", errors.New("cannot disable terminal echo")
	}
	defer syscall.Syscall(syscall.SYS_IOCTL, fd,
		uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&oldState)))
	fmt.Fprint(prompt, "Password: ")
	line, err := bufio.NewReader(f).ReadString('\n')
	fmt.Fprintln(prompt)
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (e cliEnv) checkPasswordPolicy(st *store.Store, password string) error {
	policy, _ := st.GetPolicy()
	min := policy.MinPasswordLength
	if min < auth.MinPasswordBytes {
		min = auth.MinPasswordBytes
	}
	if len(password) < min || len(password) > auth.MaxPasswordBytes {
		return fmt.Errorf("password must be %d-72 bytes", min)
	}
	return nil
}

func (e cliEnv) cmdUserAdd(st *store.Store, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(e.stderr, "usage: user:add <username> [--display-name NAME] [--admin] [--quota-gb N]")
		return 2
	}
	username := args[0]
	displayName := ""
	isAdmin := false
	var quota int64
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--admin":
			isAdmin = true
		case "--display-name":
			if i+1 >= len(args) {
				fmt.Fprintln(e.stderr, "--display-name needs a value")
				return 2
			}
			i++
			displayName = args[i]
		case "--quota-gb":
			if i+1 >= len(args) {
				fmt.Fprintln(e.stderr, "--quota-gb needs a value")
				return 2
			}
			i++
			gb, err := strconv.ParseFloat(args[i], 64)
			if err != nil || gb < 0 {
				fmt.Fprintln(e.stderr, "--quota-gb must be a non-negative number")
				return 2
			}
			quota = int64(gb * (1 << 30))
		default:
			fmt.Fprintf(e.stderr, "unknown flag %q\n", args[i])
			return 2
		}
	}
	if !auth.ValidUsername(username) {
		fmt.Fprintln(e.stderr, "error: invalid username")
		return 1
	}
	if displayName == "" {
		displayName = username
	}
	if !auth.ValidDisplayName(displayName) {
		fmt.Fprintln(e.stderr, "error: invalid display name")
		return 1
	}
	password, err := e.cliPassword()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	if err := e.checkPasswordPolicy(st, password); err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	if quota == 0 {
		policy, _ := st.GetPolicy()
		quota = policy.DefaultQuotaBytes
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	user, err := st.CreateUser(username, displayName, hash, isAdmin, quota)
	if errors.Is(err, store.ErrConflict) {
		fmt.Fprintln(e.stderr, "error: username already taken")
		return 1
	}
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(e.stdout, "created user %s (admin=%v quota=%d)\n",
		user.Username, user.IsAdmin, user.QuotaBytes)
	return 0
}

func (e cliEnv) cmdUserSetDisabled(st *store.Store, args []string, disabled bool) int {
	if len(args) < 1 {
		fmt.Fprintln(e.stderr, "usage: user:disable|user:enable <username>")
		return 2
	}
	user, err := st.UserByUsername(args[0])
	if err != nil {
		fmt.Fprintln(e.stderr, "error: user not found")
		return 1
	}
	if err := st.SetUserDisabled(user.ID, disabled); err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			fmt.Fprintln(e.stderr, "error: cannot disable the last active admin")
			return 1
		}
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	state := "enabled"
	if disabled {
		state = "disabled"
	}
	fmt.Fprintf(e.stdout, "user %s %s\n", user.Username, state)
	return 0
}

func (e cliEnv) cmdUserResetPassword(st *store.Store, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(e.stderr, "usage: user:resetpassword <username>")
		return 2
	}
	user, err := st.UserByUsername(args[0])
	if err != nil {
		fmt.Fprintln(e.stderr, "error: user not found")
		return 1
	}
	password, err := e.cliPassword()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	if err := e.checkPasswordPolicy(st, password); err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	if err := st.SetUserPassword(user.ID, hash); err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	st.DeleteUserSessions(user.ID)
	fmt.Fprintf(e.stdout, "password reset for %s; sessions revoked\n", user.Username)
	return 0
}

func (e cliEnv) cmdGroupList(st *store.Store) int {
	groups, err := st.ListGroups()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	for _, g := range groups {
		fmt.Fprintf(e.stdout, "%s\tmembers=%d\n", g.Name, g.MemberCount)
	}
	return 0
}

func (e cliEnv) cmdGroupAdd(st *store.Store, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(e.stderr, "usage: group:add <name>")
		return 2
	}
	group, err := st.CreateGroup(strings.Join(args, " "))
	if errors.Is(err, store.ErrConflict) {
		fmt.Fprintln(e.stderr, "error: group name already taken")
		return 1
	}
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(e.stdout, "created group %s\n", group.Name)
	return 0
}

func (e cliEnv) cmdMaintenanceInfo(st *store.Store, dataDir string) int {
	health, err := st.Health()
	if err != nil {
		fmt.Fprintf(e.stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(e.stdout,
		"dataDir: %s\nintegrity: %s\nusers: %d activeAdmins: %d\nfiles: %d blobs: %d orphanBlobs: %d orphanBlobFiles: %d missingBlobFiles: %d nodesWithoutBlob: %d\ndbSizeBytes: %d diskFreeBytes: %d diskTotalBytes: %d dataDirWritable: %v\n",
		dataDir, health.Integrity, health.Users, health.ActiveAdmins,
		health.Files, health.Blobs, health.OrphanBlobs,
		health.OrphanBlobFiles, health.MissingBlobFiles,
		health.NodesWithoutBlob, health.DBSizeBytes,
		health.DiskFreeBytes, health.DiskTotalBytes, health.DataDirWritable)
	for _, c := range health.Checks {
		fmt.Fprintf(e.stdout, "[%s] %s: %s\n", c.Level, c.ID, c.Message)
	}
	return 0
}
