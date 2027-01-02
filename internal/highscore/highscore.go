// Package highscore handles the score formula, play-time formatting, and the
// leaderboard persisted as JSON next to the app's save files: the best runs of
// each campaign difficulty.
package highscore

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/storage"
)

const (
	fileName = "highscores.json"
	MaxKeep  = 10 // runs the board keeps per difficulty
)

// Entry is a single high-score record. Party, PlaySeconds and Difficulty
// arrived later; older records load without them, as Normal runs.
type Entry struct {
	Version       int               `json:"score_version"`
	OriginalScore int               `json:"original_score,omitempty"`
	Earnings      Earnings          `json:"earned"`
	Breakdown     Parts             `json:"breakdown"`
	RankMonster   string            `json:"rank_monster"`
	PlayerName    string            `json:"player_name"`
	Difficulty    config.Difficulty `json:"difficulty,omitempty"`
	Score         int               `json:"score"`
	Gold          int               `json:"gold"`
	Experience    int               `json:"experience"`
	AvgLevel      int               `json:"avg_level"`
	PlayTime      string            `json:"play_time"`
	PlaySeconds   int               `json:"play_seconds,omitempty"`
	Date          time.Time         `json:"date"`
	Party         []Hero            `json:"party,omitempty"`
}

// Hero is one party member as the run ended: who, and what they wore.
type Hero struct {
	Name     string       `json:"name"`
	Class    string       `json:"class"`              // class key
	Level    int          `json:"level"`              // 0 when unknown (a party restored without it)
	Portrait string       `json:"portrait,omitempty"` // sprite key
	Gear     []items.Item `json:"gear,omitempty"`
}

// Board is the persisted leaderboard. Load and Add keep Entries by difficulty,
// easiest first, and by score within one.
type Board struct {
	Entries []Entry `json:"entries"`
}

// Runs are one difficulty's runs, best first.
func (b *Board) Runs(d config.Difficulty) []Entry {
	from, to := b.span(d)
	return b.Entries[from:to]
}

// span is where one difficulty's runs stand in Entries.
func (b *Board) span(d config.Difficulty) (from, to int) {
	from = sort.Search(len(b.Entries), func(i int) bool { return b.Entries[i].Difficulty.Order() >= d.Order() })
	to = sort.Search(len(b.Entries), func(i int) bool { return b.Entries[i].Difficulty.Order() > d.Order() })
	return from, to
}

// A faster finish breaks a tie. Missing historical times come last.
func compareRuns(x, y Entry) int {
	if order := cmp.Or(cmp.Compare(x.Difficulty.Order(), y.Difficulty.Order()), cmp.Compare(y.Score, x.Score)); order != 0 {
		return order
	}
	a, knownA := x.Seconds()
	b, knownB := y.Seconds()
	if knownA != knownB {
		if knownA {
			return -1
		}
		return 1
	}
	return cmp.Compare(a, b)
}

func (b *Board) arrange() {
	slices.SortStableFunc(b.Entries, compareRuns)
}

// Seconds is the run's play time: PlaySeconds, or an older record's formatted
// time; false when neither reads.
func (e Entry) Seconds() (int, bool) {
	if e.PlaySeconds > 0 {
		return e.PlaySeconds, true
	}
	return parsePlayTime(e.PlayTime)
}

func (e Entry) Parts() Parts { return e.Breakdown }

// parsePlayTime reads FormatPlayTime's "HH:MM:SS" or "MM:SS".
func parsePlayTime(s string) (int, bool) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secs := 0
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0, false
		}
		secs = secs*60 + n
	}
	return secs, true
}

// FormatPlayTime renders a duration as HH:MM:SS, omitting hours when zero.
func FormatPlayTime(d time.Duration) string {
	hours := int(d.Hours())
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60
	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func path() string {
	return storage.AppSavePath(fileName)
}

// Load returns an empty board only for a missing file. Read/decode errors
// must reach callers so a later write cannot erase existing records.
func Load() (*Board, error) {
	data, err := os.ReadFile(path())
	if err != nil {
		if os.IsNotExist(err) {
			return &Board{Entries: []Entry{}}, nil
		}
		return nil, err
	}
	var b Board
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	converted := false
	for i := range b.Entries {
		e := &b.Entries[i]
		switch e.Version {
		case 0:
			e.migrate()
			converted = true
		case Version:
		default:
			return nil, fmt.Errorf("unknown score version %d", e.Version)
		}
	}
	b.arrange()
	if converted {
		// Preserve the exact original bytes, including fields outside this build.
		backup := path() + ".pre-v2"
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			if err := storage.WriteFileAtomic(backup, data, 0600); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
		if err := Save(&b); err != nil {
			return nil, err
		}
	}
	return &b, nil
}

// Save writes the leaderboard to disk; the next LoadCached reads it again.
func Save(b *Board) error {
	cached.board, cached.err = nil, nil
	return storage.WriteJSONAtomic(path(), b, 0644)
}

// cached is the last board LoadCached read, keyed by the file and its stamp.
var cached struct {
	path    string
	modTime time.Time
	size    int64
	exists  bool
	board   *Board
	err     error
}

// LoadCached is Load for readers that run every frame: it reads the file
// again only after a Save or when its stamp changed. The board is shared;
// callers read it and never change it (Load gives a board to edit).
func LoadCached() (*Board, error) {
	p := path()
	info, err := os.Stat(p)
	exists := err == nil
	if (cached.board != nil || cached.err != nil) && cached.path == p && exists == cached.exists &&
		(!exists || info.ModTime().Equal(cached.modTime) && info.Size() == cached.size) {
		return cached.board, cached.err
	}
	cached.board, cached.err = Load()
	cached.path, cached.exists = p, exists
	if exists {
		cached.modTime, cached.size = info.ModTime(), info.Size()
	}
	return cached.board, cached.err
}

// Add files entry among its difficulty's runs by score (below equal runs
// already kept), trims those runs to the top MaxKeep and returns entry's rank
// among them, -1 when it fell off.
func Add(b *Board, entry Entry) int {
	b.arrange()
	from, to := b.span(entry.Difficulty)
	rank := sort.Search(to-from, func(i int) bool { return compareRuns(entry, b.Entries[from+i]) < 0 })
	b.Entries = slices.Insert(b.Entries, from+rank, entry)
	if to++; to-from > MaxKeep {
		b.Entries = slices.Delete(b.Entries, from+MaxKeep, to)
	}
	if rank >= MaxKeep {
		return -1
	}
	return rank
}
