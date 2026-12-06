package web

import (
	"bufio"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// UserEntry represents one active line in users.txt:
//
//	<name>  <password | google | ->  <rw | ro>  [disabled]
//
// A fourth word "disabled" (or "off") disables the account without removing the line;
// commenting out with "#" also disables it. Changes take effect within ~2 seconds without restart.
type UserEntry struct {
	Name   string
	Secret string
	Role   string // rw | ro
	Google bool
}

func (u *UserEntry) oauthOnly() bool { return u.Google }

func (u *UserEntry) allowsVia(via string) bool {
	switch via {
	case "google":
		return u.Google
	case "password":
		return !u.oauthOnly()
	default:
		return false
	}
}

type userSet struct {
	byName     map[string]*UserEntry // lower-cased name
	anonymous  bool
	fileExists bool
}

func (s *userSet) lookup(name string) *UserEntry {
	if s == nil {
		return nil
	}
	return s.byName[strings.ToLower(strings.TrimSpace(name))]
}

// Users watches and hot-reloads users.txt whenever its size or mtime changes (at most every 2s).
type Users struct {
	path string

	mu      sync.Mutex
	set     *userSet
	modTime time.Time
	size    int64
	checked time.Time
}

// NewUsers initializes a hot-reloading user store backed by path (e.g. /config/users.txt).
func NewUsers(path string) *Users {
	u := &Users{
		path: path,
		set:  &userSet{byName: map[string]*UserEntry{}},
		size: -2,
	}
	if strings.TrimSpace(path) != "" {
		u.current()
	}
	return u
}

func (u *Users) current() *userSet {
	if u == nil || strings.TrimSpace(u.path) == "" {
		return &userSet{byName: map[string]*UserEntry{}, fileExists: false}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if time.Since(u.checked) < 2*time.Second && u.size != -2 {
		return u.set
	}
	u.checked = time.Now()
	fi, err := os.Stat(u.path)
	if err != nil {
		if os.IsNotExist(err) {
			if u.size != -1 {
				log.Printf("users: %s not present (user account login disabled; open access unless passcode set)", u.path)
			}
			u.set = &userSet{byName: map[string]*UserEntry{}, fileExists: false}
			u.size = -1
			u.modTime = time.Time{}
			return u.set
		}
		// Fail closed on unexpected stat errors (e.g. permission denied) rather than silently opening access.
		log.Printf("users: %v (failing closed; check file ownership/permissions)", err)
		if u.size < 0 {
			u.set = &userSet{byName: map[string]*UserEntry{}, fileExists: true}
		}
		return u.set
	}
	if fi.ModTime().Equal(u.modTime) && fi.Size() == u.size {
		return u.set
	}
	set, err := parseUsersFile(u.path)
	if err != nil {
		log.Printf("users: %v (keeping previous user list)", err)
		return u.set
	}
	u.set, u.modTime, u.size = set, fi.ModTime(), fi.Size()
	log.Printf("users: loaded %d account(s) from %s (anonymous=%v)", len(set.byName), u.path, set.anonymous)
	return u.set
}

func parseUsersFile(path string) (*userSet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	set := &userSet{
		byName:     map[string]*UserEntry{},
		fileExists: true,
	}

	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		// "#" starts a comment at start of line or after whitespace (passwords may contain "#" mid-word)
		for idx := 0; idx < len(line); idx++ {
			if line[idx] == '#' && (idx == 0 || line[idx-1] == ' ' || line[idx-1] == '\t') {
				line = line[:idx]
				break
			}
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) == 4 && (strings.EqualFold(fields[3], "disabled") || strings.EqualFold(fields[3], "off")) {
			log.Printf("users: line %d: %s is disabled", n, fields[0])
			continue
		}
		if len(fields) != 3 {
			log.Printf("users: line %d: expected \"<name> <password|google|-> <rw|ro> [disabled]\", skipped", n)
			continue
		}

		name, secret, role := fields[0], fields[1], strings.ToLower(fields[2])
		if role != "rw" && role != "ro" {
			log.Printf("users: line %d: role %q is not rw or ro; treating as ro", n, role)
			role = "ro"
		}
		if strings.EqualFold(name, "anonymous") {
			set.anonymous = true
			continue
		}
		if secret == "-" {
			log.Printf("users: line %d: %s has no password, skipped", n, name)
			continue
		}

		isGoogle := strings.EqualFold(secret, "google")
		set.byName[strings.ToLower(name)] = &UserEntry{
			Name:   name,
			Secret: secret,
			Role:   role,
			Google: isGoogle,
		}
	}
	return set, sc.Err()
}
