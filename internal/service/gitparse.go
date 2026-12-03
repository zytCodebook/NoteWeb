package service

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type GitEntry struct {
	Path     string `json:"relativePath"`
	Original string `json:"originalRelativePath,omitempty"`
	Status   string `json:"status"`
}

type GitCommit struct {
	ID        string `json:"id"`
	Subject   string `json:"subject"`
	Author    string `json:"author"`
	Timestamp string `json:"timestamp"`
}

var errGitOutput = errors.New("invalid Git output")

func gitFields(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if raw[len(raw)-1] != 0 || !utf8.Valid(raw) {
		return nil, errGitOutput
	}
	return strings.Split(string(raw[:len(raw)-1]), "\x00"), nil
}

func parseGitStatus(raw []byte, check func(string) error) (string, bool, []GitEntry, error) {
	fields, err := gitFields(raw)
	if err != nil {
		return "", false, nil, err
	}
	entries := []GitEntry{}
	var branch string
	var oid, unborn bool
	for i := 0; i < len(fields); i++ {
		line := fields[i]
		if strings.HasPrefix(line, "# ") {
			key, value, _ := strings.Cut(line[2:], " ")
			switch key {
			case "branch.head":
				if branch != "" || value == "" {
					return "", false, nil, errGitOutput
				}
				branch = value
			case "branch.oid":
				if oid || (value != "(initial)" && !gitObjectID(value)) {
					return "", false, nil, errGitOutput
				}
				oid, unborn = true, value == "(initial)"
			case "branch.upstream", "branch.ab":
			default:
				return "", false, nil, errGitOutput
			}
			continue
		}
		if len(line) < 3 || line[1] != ' ' {
			return "", false, nil, errGitOutput
		}
		var entry GitEntry
		switch line[0] {
		case '?':
			entry.Status, entry.Path = "??", strings.TrimSuffix(line[2:], "/")
		case '1', '2', 'u':
			n := 9
			if line[0] == '2' {
				n = 10
			} else if line[0] == 'u' {
				n = 11
			}
			parts := strings.SplitN(line, " ", n)
			if len(parts) != n || !validGitXY(parts[1]) || !validGitRecord(parts) {
				return "", false, nil, errGitOutput
			}
			entry.Status, entry.Path = parts[1], parts[n-1]
			if line[0] == '2' {
				i++
				if i == len(fields) || check(fields[i]) != nil {
					return "", false, nil, errGitOutput
				}
				entry.Original = fields[i]
			}
		default:
			return "", false, nil, errGitOutput
		}
		if check(entry.Path) != nil {
			return "", false, nil, errGitOutput
		}
		entries = append(entries, entry)
	}
	if !oid || branch == "" {
		return "", false, nil, errGitOutput
	}
	return branch, unborn, entries, nil
}

func validGitXY(xy string) bool {
	return len(xy) == 2 && strings.ContainsRune(".MTADRCU", rune(xy[0])) && strings.ContainsRune(".MTADRCU", rune(xy[1]))
}

func validGitRecord(fields []string) bool {
	sub := fields[2]
	if sub != "N..." && (len(sub) != 4 || sub[0] != 'S' ||
		!strings.ContainsRune(".C", rune(sub[1])) || !strings.ContainsRune(".M", rune(sub[2])) || !strings.ContainsRune(".U", rune(sub[3]))) {
		return false
	}
	modeEnd, oidEnd := 6, 8
	if fields[0] == "u" {
		modeEnd, oidEnd = 7, 10
	}
	for _, mode := range fields[3:modeEnd] {
		if len(mode) != 6 || strings.ContainsFunc(mode, func(c rune) bool { return c < '0' || c > '7' }) {
			return false
		}
	}
	for _, oid := range fields[modeEnd:oidEnd] {
		if !gitObjectID(oid) {
			return false
		}
	}
	if fields[0] == "2" {
		score := fields[8]
		if len(score) < 2 || (score[0] != 'R' && score[0] != 'C') {
			return false
		}
		n, err := strconv.Atoi(score[1:])
		return err == nil && n >= 0 && n <= 100
	}
	return true
}

func gitObjectID(id string) bool {
	return (len(id) == 40 || len(id) == 64) && !strings.ContainsFunc(id, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f')
	})
}

func parseGitLog(raw []byte) ([]GitCommit, error) {
	fields, err := gitFields(raw)
	if err != nil || len(fields)%4 != 0 {
		return nil, errGitOutput
	}
	result := make([]GitCommit, 0, len(fields)/4)
	for i := 0; i < len(fields); i += 4 {
		_, err := time.Parse(time.RFC3339, fields[i+3])
		if !gitObjectID(fields[i]) || err != nil {
			return nil, errGitOutput
		}
		result = append(result, GitCommit{fields[i], fields[i+1], fields[i+2], fields[i+3]})
	}
	return result, nil
}
