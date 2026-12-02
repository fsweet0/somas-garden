// Package turnlog writes small CSV logs of every game so an analytics tool can
// study each agent's performance once the game ends.
//
// Each game gets its own folder under the log directory (analytics/logs by
// default, or $TURN_LOG_DIR; set it to "off" to disable):
//
//	analytics/logs/<game>/agents.csv   agent,team,team_name,policy,name   (one row per agent)
//	analytics/logs/<game>/turns.csv    turn,month,day,agent,plot,alive,food,mind,harvested,eaten,score,exclusions,error
//
// turns.csv has one row per agent at the end of every in-game day. Score is a
// running total that resets to zero each month; harvested and eaten are that
// day's amounts. alive and error are 0/1. Join the two files on "agent".
//
// To keep disk use down, rows hold only numbers (names live in agents.csv) and
// only the most recent KeepGames game folders are kept.
package turnlog

import (
	"encoding/csv"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"selforg-garden/pkg/society"
)

// KeepGames is how many game folders are kept; older ones are deleted when a
// new game starts logging.
const KeepGames = 20

const turnsFile, agentsFile = "turns.csv", "agents.csv"

var turnsHeader = []string{"turn", "month", "day", "agent", "plot", "alive", "food", "mind", "harvested", "eaten", "score", "exclusions", "error"}

// Root returns the folder that holds every game's logs, or "" when disabled.
func Root() string {
	switch d := os.Getenv("TURN_LOG_DIR"); d {
	case "off":
		return ""
	case "":
		return filepath.Join("analytics", "logs")
	default:
		return d
	}
}

// GameDir returns the folder for one game's logs, or "" when disabled.
func GameDir(game string) string {
	if root := Root(); root != "" {
		return filepath.Join(root, game)
	}
	return ""
}

// Append adds the current turn to dir/turns.csv when the world has just
// finished a day. Other phases are ignored, so it is safe to call after every
// Step. An empty dir disables logging.
func Append(dir string, w *society.World) error {
	if dir == "" || w == nil || w.Phase != "close" {
		return nil
	}
	path := filepath.Join(dir, turnsFile)
	_, statErr := os.Stat(path)
	fresh := errors.Is(statErr, os.ErrNotExist)
	if fresh {
		if e := os.MkdirAll(dir, 0o755); e != nil {
			return e
		}
		prune(filepath.Dir(dir), dir)
		if e := writeAgents(filepath.Join(dir, agentsFile), w); e != nil {
			return e
		}
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if e != nil {
		return e
	}
	out := csv.NewWriter(f)
	if fresh {
		_ = out.Write(turnsHeader)
	}
	row := make([]string, len(turnsHeader))
	for _, a := range w.Agents {
		row[0] = strconv.Itoa(w.AbsoluteDay)
		row[1] = strconv.Itoa(w.Month)
		row[2] = strconv.Itoa(w.Day)
		row[3] = strconv.Itoa(a.ID)
		row[4] = strconv.Itoa(a.Plot)
		row[5] = flag(a.Alive)
		row[6] = strconv.Itoa(a.Food)
		row[7] = num(a.Mind)
		row[8] = strconv.Itoa(a.Harvested)
		row[9] = strconv.Itoa(a.Eaten)
		row[10] = num(a.Score)
		row[11] = strconv.Itoa(a.Exclusions)
		row[12] = flag(a.Error != "")
		_ = out.Write(row)
	}
	out.Flush()
	e = out.Error()
	if e2 := f.Close(); e == nil {
		e = e2
	}
	return e
}

func writeAgents(path string, w *society.World) error {
	f, e := os.Create(path)
	if e != nil {
		return e
	}
	out := csv.NewWriter(f)
	_ = out.Write([]string{"agent", "team", "team_name", "policy", "name"})
	for _, a := range w.Agents {
		name, policy := "", ""
		if a.Team >= 0 && a.Team < len(w.Teams) {
			name, policy = w.Teams[a.Team].Name, w.Teams[a.Team].Policy
		}
		_ = out.Write([]string{strconv.Itoa(a.ID), strconv.Itoa(a.Team), name, policy, a.Name})
	}
	out.Flush()
	e = out.Error()
	if e2 := f.Close(); e == nil {
		e = e2
	}
	return e
}

// prune deletes the oldest game folders in root so at most KeepGames remain,
// never touching keep. Only folders that contain a turns.csv are considered.
func prune(root, keep string) {
	entries, e := os.ReadDir(root)
	if e != nil {
		return
	}
	type game struct {
		path string
		mod  int64
	}
	var games []game
	for _, d := range entries {
		p := filepath.Join(root, d.Name())
		if !d.IsDir() || p == keep {
			continue
		}
		if info, e := os.Stat(filepath.Join(p, turnsFile)); e == nil {
			games = append(games, game{p, info.ModTime().UnixNano()})
		}
	}
	sort.Slice(games, func(i, j int) bool { return games[i].mod > games[j].mod })
	for i := KeepGames - 1; i < len(games); i++ {
		_ = os.RemoveAll(games[i].path)
	}
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// num prints at most two decimals and drops trailing zeros, keeping rows short.
func num(x float64) string { return strconv.FormatFloat(math.Round(x*100)/100, 'f', -1, 64) }
