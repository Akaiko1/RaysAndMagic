package highscore

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugataima/assets"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/storage"
)

func TestCampaignScoreMilestones(t *testing.T) {
	for _, tc := range []struct {
		t    time.Duration
		want int
	}{
		{3 * time.Hour, 15000}, {3*time.Hour + 50*time.Minute, 10833}, {4 * time.Hour, 10000},
		{4*time.Hour + 10*time.Minute, 9583}, {6 * time.Hour, 5000}, {8 * time.Hour, 0}, {12 * time.Hour, 0},
	} {
		if got := Calculate(ScoreData{PlayTime: tc.t}); got != tc.want {
			t.Errorf("%s = %d, want %d", tc.t, got, tc.want)
		}
	}
	for _, tc := range []struct{ first, repeat, want int }{
		{650000, 0, 13000}, {650000, 654000, 14500}, {1736960, 0, 15000}, {0, 9999999, 2000},
		{450000, 0, 9000}, {756628, 0, 13244},
	} {
		if p := Score(ScoreData{Earnings: Earnings{FirstXP: tc.first, RepeatXP: tc.repeat}}); p.Experience != tc.want {
			t.Errorf("XP %+v -> %+v", tc, p)
		}
	}
	for _, tc := range []struct {
		d    config.Difficulty
		want int
	}{{config.Normal, 100000}, {config.Hard, 125000}, {config.Impossible, 150000}} {
		d := ScoreData{Difficulty: tc.d, PlayTime: 3 * time.Hour, Earnings: Earnings{Gold: 300000, FirstXP: 650000, RepeatXP: 1086960, QuestPoints: 30000, Bosses: 15}}
		if p := Score(d); p.Total() != tc.want {
			t.Errorf("%s: %+v", tc.d, p)
		}
	}
}

func TestFasterRunBreaksScoreTie(t *testing.T) {
	b := &Board{}
	for _, row := range []struct{ seconds, rank int }{{0, 0}, {10800, 0}, {7200, 0}, {7200, 1}} {
		if got := Add(b, Entry{Score: 1000, PlaySeconds: row.seconds}); got != row.rank {
			t.Fatalf("%d seconds placed %d, want %d", row.seconds, got, row.rank)
		}
	}
}

// The disk rules change new runs without rewriting the points or the rank
// the player saw on a previous victory screen.
func TestCampaignScoreTuningAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scoring.yaml")
	t.Cleanup(func() {
		if err := config.LoadScoring(filepath.Join("..", "..", config.ScoringPath)); err != nil {
			t.Fatal(err)
		}
	})
	write := func(text string) error {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return config.LoadScoring(path)
	}
	d := ScoreData{Earnings: Earnings{Bosses: 5}, PlayTime: 3 * time.Hour}
	var old, current Entry
	old.Record(d)
	if err := write(strings.Replace(string(assets.ScoringYAML), "boss_points: 2000", "boss_points: 1900", 1)); err != nil {
		t.Fatal(err)
	}
	current.Record(d)
	if old.Score != 25000 || old.Parts().Bosses != 10000 || current.Score != 24500 || current.RankMonster == old.RankMonster {
		t.Fatalf("before %+v, after %+v", old, current)
	}
	for _, change := range [][2]string{
		{"capacity: 650000", "capacity: 0"}, {"old_tally", "toll_of_blades"},
		{"minutes: 240", "minutes: 180"}, {"minimum: 35000", "minimum: 25000"},
		{"hard: 125", "hard: 90"}, {"metal_ranks: 3", "metal_ranks: 99"},
	} {
		if err := write(strings.Replace(string(assets.ScoringYAML), change[0], change[1], 1)); err == nil || Calculate(d) != current.Score {
			t.Fatalf("invalid tuning accepted or last good rules lost: %v", change)
		}
	}
}

func TestLegacyMigrationSnapshot(t *testing.T) {
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	legacy := `{"entries":[{"player_name":"A","score":21000000,"experience":2000000,"gold":200000,"avg_level":31,"play_time":"03:30:00","party":[{"name":"Gael","class":"knight","level":31,"gear":[{"Name":"Blade","instance_id":843}]}]},{"player_name":"B","score":20700000,"experience":2000000,"gold":100000,"avg_level":40,"play_seconds":10800}]}`
	if err := storage.WriteFileAtomic(path(), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		b, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		e := b.Entries[1]
		if e.PlayerName != "A" || e.OriginalScore != 21000000 || !e.Earnings.Estimated || e.Earnings.FirstXP != 78240 || e.Parts().Speed != 12500 || e.Parts().Total() != e.Score || len(e.Party) != 1 || e.Party[0].Gear[0].Name != "Blade" {
			t.Fatalf("migrated %+v", e)
		}
		if data, err := os.ReadFile(path() + ".pre-v2"); err != nil || string(data) != legacy {
			t.Fatal("lost original board")
		}
	}
}

// Each difficulty keeps its own best runs. A record without a difficulty is a
// Normal run, and a full list neither blocks another difficulty nor loses a run
// to it, through the file too.
func TestEachDifficultyKeepsItsOwnRuns(t *testing.T) {
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	b := &Board{}
	for i := range MaxKeep {
		b.Entries = append(b.Entries, Entry{Version: Version, PlayerName: "Old Guard", Score: 1000 + i})
	}
	for _, run := range []struct {
		difficulty  config.Difficulty
		score, rank int
	}{
		{config.Hard, 10, 0},
		{config.Hard, 20, 0},
		{config.Hard, 15, 1},
		{config.Impossible, 5, 0},
		{config.Normal, 5000, 0}, // pushes the weakest old record out
		{config.Normal, 1, -1},
	} {
		if rank := Add(b, Entry{Version: Version, Difficulty: run.difficulty, Score: run.score}); rank != run.rank {
			t.Errorf("a %s run of %d ranks %d, want %d", run.difficulty, run.score, rank, run.rank)
		}
	}
	if err := Save(b); err != nil {
		t.Fatal(err)
	}
	b, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for d, want := range map[config.Difficulty][]int{config.Hard: {20, 15, 10}, config.Impossible: {5}} {
		var got []int
		for _, e := range b.Runs(d) {
			got = append(got, e.Score)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s runs %v, want %v", d, got, want)
		}
	}
	normal := b.Runs(config.Normal)
	if len(normal) != MaxKeep || normal[0].Score != 5000 || normal[1].PlayerName != "Old Guard" || normal[len(normal)-1].Score != 1001 {
		t.Errorf("Normal runs %+v, want the new best above the old records, the weakest gone", normal)
	}
}

// A board written before parties were kept still loads, and a recorded party
// keeps its heroes and their gear through the file.
func TestBoardKeepsOldRecordsAndParties(t *testing.T) {
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	legacy := `{"entries":[{"player_name":"Old Guard","score":473000,"gold":9800,"experience":40100,"avg_level":14,"play_time":"01:30:00","date":"2026-10-12T20:00:00Z"}]}`
	if err := os.MkdirAll(filepath.Dir(path()), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadCached()
	if err != nil || len(b.Entries) != 1 || b.Entries[0].Party != nil || b.Entries[0].OriginalScore != 473000 || b.Entries[0].Parts().Total() != b.Entries[0].Score {
		t.Fatalf("legacy board = %+v, %v", b, err)
	}
	if b, err = Load(); err != nil { // a board to edit, never the shared cached one
		t.Fatal(err)
	}
	hero := Hero{Name: "Auberon", Class: "paladin", Level: 31, Portrait: "auberon", Gear: []items.Item{{Name: "Vibroblade", Type: items.ItemWeapon}}}
	if rank := Add(b, Entry{Version: Version, PlayerName: "Company", Score: 900000, Party: []Hero{hero}}); rank != 0 {
		t.Fatalf("the best run ranks %d", rank)
	}
	if err := Save(b); err != nil {
		t.Fatal(err)
	}
	b, err = LoadCached() // the file changed: the cache must read it again
	if err != nil || len(b.Entries) != 2 {
		t.Fatalf("board after save = %+v, %v", b, err)
	}
	got := b.Entries[0].Party
	if len(got) != 1 || got[0].Name != "Auberon" || got[0].Class != "paladin" || len(got[0].Gear) != 1 || got[0].Gear[0].Name != "Vibroblade" {
		t.Fatalf("party after reload = %+v", got)
	}

	storage.SetDataRootForTesting(t.TempDir()) // another data root holds no board
	if b, err := LoadCached(); err != nil || len(b.Entries) != 0 {
		t.Fatalf("a new data root served %+v, %v", b, err)
	}
}
