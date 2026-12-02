// Package turnlog writes small CSV logs of every game so an analytics tool can
// study each agent's performance once the game ends.
//
// Each game gets its own folder under the log directory (analytics/logs by
// default, or $TURN_LOG_DIR; set it to "off" to disable):
//
//	analytics/logs/<game>/agents.csv   agent,team,team_name,policy,name   (one row per agent)
//	analytics/logs/<game>/turns.csv    turn,month,day,agent,plot,alive,food,mind,harvested,eaten,score,exclusions,error,body
//	analytics/logs/<game>/plots.csv    turn,month,day,plot,stock,capacity,residents,government,quota,blighted
//	analytics/logs/<game>/events.csv   turn,month,day,phase,kind,actor,plot,target,amount,message
//
// turns.csv has one row per agent at the end of every in-game day. Score is a
// running total that resets to zero each month; harvested and eaten are that
// day's amounts. alive and error are 0/1. body is the agent's body reserve:
// it falls when the agent eats less than a full meal and the agent is excluded
// at zero, so it is the early warning for starvation. Join the files on
// "agent" (and "plot" for plots.csv).
//
// plots.csv has one row per plot per day: field stock after the day, capacity,
// number of residents, whether a government holds, the active quota (empty
// when unlimited) and whether blight struck that day.
//
// events.csv lists the day's public actions that explain an outcome: quota
// breaches, sanctions, donations and gifts, blight, exclusions, rejected
// actions, proposals and votes. Routine harvest, eating and thinking receipts
// are left out because turns.csv already has them.
//
// To keep disk use down, rows hold only numbers where possible (names live in
// agents.csv). In the shared log folder only the most recent KeepGames game
// folders are kept; a folder chosen by the caller elsewhere is never pruned.
package turnlog

import (
	"encoding/csv"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"selforg-garden/pkg/society"
)

// KeepGames is how many game folders are kept; older ones are deleted when a
// new game starts logging.
const KeepGames = 20

const turnsFile, agentsFile, plotsFile, eventsFile = "turns.csv", "agents.csv", "plots.csv", "events.csv"

var (
	turnsHeader  = []string{"turn", "month", "day", "agent", "plot", "alive", "food", "mind", "harvested", "eaten", "score", "exclusions", "error", "body"}
	plotsHeader  = []string{"turn", "month", "day", "plot", "stock", "capacity", "residents", "government", "quota", "blighted"}
	eventsHeader = []string{"turn", "month", "day", "phase", "kind", "actor", "plot", "target", "amount", "message"}
)

// routine events are already summarised per agent in turns.csv.
var routine = map[string]bool{"harvest": true, "eat": true, "think": true}

// Root returns the folder that holds every game's logs, or "" when disabled.
// Logging is off by default inside `go test`, so test runs cannot write game
// folders into the source tree; set TURN_LOG_DIR to enable it there.
func Root() string {
	switch d := os.Getenv("TURN_LOG_DIR"); d {
	case "off":
		return ""
	case "":
		if testing.Testing() {
			return ""
		}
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
		// Only the shared log folder is pruned; a caller's own folder is kept whole.
		if root := Root(); root != "" && samePath(filepath.Dir(dir), root) {
			prune(root, dir)
		}
		if e := writeAgents(filepath.Join(dir, agentsFile), w); e != nil {
			return e
		}
	}
	if e := appendRows(path, turnsHeader, fresh, func(out *csv.Writer) { turnRows(out, w) }); e != nil {
		return e
	}
	if e := appendRows(filepath.Join(dir, plotsFile), plotsHeader, fresh, func(out *csv.Writer) { plotRows(out, w) }); e != nil {
		return e
	}
	return appendRows(filepath.Join(dir, eventsFile), eventsHeader, fresh, func(out *csv.Writer) { eventRows(out, w) })
}

func samePath(a, b string) bool {
	x, e1 := filepath.Abs(a)
	y, e2 := filepath.Abs(b)
	return e1 == nil && e2 == nil && x == y
}

func appendRows(path string, header []string, fresh bool, write func(*csv.Writer)) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if e != nil {
		return e
	}
	out := csv.NewWriter(f)
	if fresh {
		_ = out.Write(header)
	}
	write(out)
	out.Flush()
	e = out.Error()
	if e2 := f.Close(); e == nil {
		e = e2
	}
	return e
}

func plotRows(out *csv.Writer, w *society.World) {
	blighted := map[int]bool{}
	for _, ev := range w.Events {
		if ev.AbsoluteDay == w.AbsoluteDay && ev.Kind == "blight" {
			blighted[ev.Plot] = true
		}
	}
	for _, p := range w.Plots {
		quota := ""
		if r, ok := p.Rules["quota"]; ok && r.Mode == "limited" {
			quota = num(r.Amount)
		}
		_ = out.Write([]string{strconv.Itoa(w.AbsoluteDay), strconv.Itoa(w.Month), strconv.Itoa(w.Day), strconv.Itoa(p.ID),
			strconv.Itoa(p.Stock), strconv.Itoa(p.Capacity), strconv.Itoa(len(p.Residents)), flag(p.Government), quota, flag(blighted[p.ID])})
	}
}

func eventRows(out *csv.Writer, w *society.World) {
	for _, ev := range w.Events {
		if ev.AbsoluteDay != w.AbsoluteDay || routine[ev.Kind] {
			continue
		}
		_ = out.Write([]string{strconv.Itoa(w.AbsoluteDay), strconv.Itoa(w.Month), strconv.Itoa(w.Day), ev.Phase, ev.Kind,
			strconv.Itoa(ev.Actor), strconv.Itoa(ev.Plot), strconv.Itoa(ev.Target), num(ev.Amount), ev.Message})
	}
}

func turnRows(out *csv.Writer, w *society.World) {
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
		row[13] = num(a.Body)
		_ = out.Write(row)
	}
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
