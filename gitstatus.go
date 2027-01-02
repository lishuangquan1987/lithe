package main

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type statusSnapshot struct {
	Branch  BranchInfo
	Changes []Change
}

func (c Change) isStaged() bool {
	return c.Group == GroupStaged
}

func groupChanges(changes []Change) (staged, unstaged []Change) {
	for _, c := range changes {
		if c.isStaged() {
			staged = append(staged, c)
		} else {
			unstaged = append(unstaged, c)
		}
	}
	sort.SliceStable(staged, func(i, j int) bool { return staged[i].Path < staged[j].Path })
	sort.SliceStable(unstaged, func(i, j int) bool { return unstaged[i].Path < unstaged[j].Path })
	return staged, unstaged
}

// parseStatus reads a NUL-terminated porcelain v2 status stream. The 2 record
// stores the new path first, followed by the original path in its own field.
func parseStatus(data []byte) (statusSnapshot, error) {
	var snap statusSnapshot
	var all []Change
	hasUpstream := false
	sawAB := false
	fields := bytes.Split(data, []byte{0})
	if n := len(fields); n > 0 && len(fields[n-1]) == 0 {
		fields = fields[:n-1]
	}
	for i := 0; i < len(fields); i++ {
		rec := fields[i]
		if len(rec) == 0 {
			return statusSnapshot{}, fmt.Errorf("status: record %d is empty", i+1)
		}
		switch rec[0] {
		case '#':
			line := string(rec)
			if !strings.HasPrefix(line, "# branch.") {
				continue
			}
			name, value, ok := strings.Cut(line[len("# branch."):], " ")
			if !ok || name == "" || value == "" {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed branch header %q", i+1, line)
			}
			switch name {
			case "oid":
				if value == "(initial)" {
					snap.Branch.HasHead = false
					snap.Branch.OID = ""
				} else {
					snap.Branch.HasHead = true
					snap.Branch.OID = value
				}
			case "head":
				if value == "(detached)" {
					snap.Branch.Detached = true
					snap.Branch.Name = ""
				} else {
					snap.Branch.Detached = false
					snap.Branch.Name = value
				}
			case "upstream":
				snap.Branch.Upstream = value
				hasUpstream = true
			case "ab":
				ahead, behind, err := parseAheadBehind(value)
				if err != nil {
					return statusSnapshot{}, fmt.Errorf("status: record %d: %w", i+1, err)
				}
				snap.Branch.Ahead = ahead
				snap.Branch.Behind = behind
				sawAB = true
			default:
				return statusSnapshot{}, fmt.Errorf("status: record %d: unknown branch header %q", i+1, name)
			}
		case '1':
			parts := bytes.SplitN(rec, []byte(" "), 9)
			if len(parts) != 9 {
				return statusSnapshot{}, fmt.Errorf("status: record %d: truncated 1 record", i+1)
			}
			if len(parts[1]) != 2 || len(parts[8]) == 0 {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed 1 record", i+1)
			}
			all = append(all, expandXY(parts[1], string(parts[8]), "")...)
		case '2':
			parts := bytes.SplitN(rec, []byte(" "), 10)
			if len(parts) != 10 || len(parts[1]) != 2 || len(parts[9]) == 0 {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed 2 record", i+1)
			}
			i++
			if i >= len(fields) || len(fields[i]) == 0 {
				return statusSnapshot{}, fmt.Errorf("status: record %d: 2 record has no original path", i)
			}
			all = append(all, expandXY(parts[1], string(parts[9]), string(fields[i]))...)
		case 'u':
			parts := bytes.SplitN(rec, []byte(" "), 11)
			if len(parts) != 11 || len(parts[1]) != 2 || len(parts[10]) == 0 {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed u record", i+1)
			}
			path := string(parts[10])
			all = append(all, Change{
				Group: GroupUnstaged, Status: 'U', Path: path,
				X: parts[1][0], Y: parts[1][1], Conflict: true, Key: "u\x00" + path,
			})
		case '?':
			if len(rec) < 3 || rec[1] != ' ' {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed ? record", i+1)
			}
			path := string(rec[2:])
			all = append(all, Change{
				Group: GroupUnstaged, Status: '?', Path: path,
				X: '?', Y: '?', Key: "u\x00" + path,
			})
		case '!':
			if len(rec) < 3 || rec[1] != ' ' {
				return statusSnapshot{}, fmt.Errorf("status: record %d: malformed ! record", i+1)
			}
		default:
			return statusSnapshot{}, fmt.Errorf("status: record %d: unknown record type %q", i+1, rec[0])
		}
	}
	if sawAB && !hasUpstream {
		return statusSnapshot{}, fmt.Errorf("status: branch.ab without branch.upstream")
	}
	staged, unstaged := groupChanges(all)
	snap.Changes = append(staged, unstaged...)
	return snap, nil
}

func expandXY(xy []byte, path, origPath string) []Change {
	x, y := xy[0], xy[1]
	var out []Change
	if x != '.' {
		out = append(out, Change{
			Group: GroupStaged, Status: ChangeStatus(x), Path: path,
			X: x, Y: y, Key: "s\x00" + path,
		})
	}
	if y != '.' {
		out = append(out, Change{
			Group: GroupUnstaged, Status: ChangeStatus(y), Path: path,
			X: x, Y: y, Key: "u\x00" + path,
		})
	}
	if origPath != "" {
		for i := range out {
			if out[i].Status == 'R' || out[i].Status == 'C' {
				out[i].OrigPath = origPath
			}
		}
	}
	return out
}

func parseAheadBehind(value string) (ahead, behind int, err error) {
	parts := strings.Fields(value)
	if len(parts) != 2 || len(parts[0]) < 2 || len(parts[1]) < 2 ||
		parts[0][0] != '+' || parts[1][0] != '-' {
		return 0, 0, fmt.Errorf("invalid branch.ab %q", value)
	}
	a, err := strconv.Atoi(parts[0][1:])
	if err != nil || a < 0 {
		return 0, 0, fmt.Errorf("invalid branch.ab %q", value)
	}
	b, err := strconv.Atoi(parts[1][1:])
	if err != nil || b < 0 {
		return 0, 0, fmt.Errorf("invalid branch.ab %q", value)
	}
	return a, b, nil
}

func readStatus(ctx context.Context, g *gitRunner, repo RepoInfo) (statusSnapshot, error) {
	if repo.Root == "" {
		return statusSnapshot{}, fmt.Errorf("readStatus: RepoInfo.Root is empty")
	}
	data, err := g.read(ctx, repo.Root, "status", maxStructuredOut,
		"status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
	if err != nil {
		return statusSnapshot{}, err
	}
	return parseStatus(data)
}
