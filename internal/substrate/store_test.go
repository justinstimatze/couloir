package substrate

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAppendWritesOneLinePerCall(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "observations.jsonl")

	obs1 := Observation{SchemaVersion: SchemaVersion, ID: "1", SessionID: "s1", Lens: LensPreToolUse, CategoryID: CategoryTrustQA, SignalType: SignalEditRecorded, ToolName: "Edit"}
	obs2 := Observation{SchemaVersion: SchemaVersion, ID: "2", SessionID: "s1", Lens: LensPreToolUse, CategoryID: CategoryTrustQA, SignalType: SignalInspectionAfterEdit, ToolName: "Read"}

	if err := Append(path, obs1); err != nil {
		t.Fatalf("first append: %v", err)
	}
	if err := Append(path, obs2); err != nil {
		t.Fatalf("second append: %v", err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}

	var got Observation
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("unmarshal line 1: %v", err)
	}
	if got.ID != "1" || got.SignalType != SignalEditRecorded {
		t.Errorf("line 1 = %+v, want id=1 signal=%s", got, SignalEditRecorded)
	}

	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatalf("unmarshal line 2: %v", err)
	}
	if got.ID != "2" || got.SignalType != SignalInspectionAfterEdit {
		t.Errorf("line 2 = %+v, want id=2 signal=%s", got, SignalInspectionAfterEdit)
	}
}

func TestTailReturnsLastNInOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "observations.jsonl")
	for i := 1; i <= 5; i++ {
		id := string(rune('0' + i))
		if err := Append(path, Observation{ID: id, SignalType: SignalEditRecorded}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	got, err := Tail(path, 3)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d observations, want 3", len(got))
	}
	want := []string{"3", "4", "5"}
	for i, o := range got {
		if o.ID != want[i] {
			t.Errorf("got[%d].ID = %q, want %q", i, o.ID, want[i])
		}
	}
}

func TestTailFewerThanNReturnsAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "observations.jsonl")
	if err := Append(path, Observation{ID: "1", SignalType: SignalEditRecorded}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err := Tail(path, 10)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d observations, want 1", len(got))
	}
}

func TestTailMissingFileReturnsEmpty(t *testing.T) {
	got, err := Tail(filepath.Join(t.TempDir(), "nope.jsonl"), 10)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %d observations, want 0", len(got))
	}
}

func TestStateDirRespectsXDGStateHome(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_STATE_HOME", tmp)

	dir, err := StateDir()
	if err != nil {
		t.Fatalf("StateDir: %v", err)
	}
	want := filepath.Join(tmp, "couloir")
	if dir != want {
		t.Errorf("StateDir() = %q, want %q", dir, want)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Errorf("StateDir() did not create %q", dir)
	}
}

func TestTailSkipsUndecodableLinesAcrossWindowGrowth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observations.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// 3 valid rows, then a long run of garbage bigger than the initial window,
	// then 2 valid rows: Tail(5) must grow its window past the garbage.
	for _, id := range []string{"a", "b", "c"} {
		b, _ := json.Marshal(Observation{ID: id, SignalType: SignalEditRecorded})
		f.Write(append(b, '\n'))
	}
	for i := 0; i < 3000; i++ {
		f.WriteString("not json, padding padding padding padding padding padding\n")
	}
	for _, id := range []string{"d", "e"} {
		b, _ := json.Marshal(Observation{ID: id, SignalType: SignalEditRecorded})
		f.Write(append(b, '\n'))
	}
	f.Close()

	got, err := Tail(path, 5)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, o := range got {
		ids = append(ids, o.ID)
	}
	if want := "a,b,c,d,e"; strings.Join(ids, ",") != want {
		t.Errorf("got %v, want %s", ids, want)
	}
}

// Guards the hot path: nudge runs on every prompt, and the file only grows.
func TestTailLargeFileIsFast(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observations.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	const rows = 500_000
	for i := 0; i < rows; i++ {
		b, _ := json.Marshal(Observation{ID: strconv.Itoa(i), SignalType: SignalEditRecorded})
		w.Write(append(b, '\n'))
	}
	w.Flush()
	f.Close()

	start := time.Now()
	got, err := Tail(path, 1000)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1000 || got[0].ID != strconv.Itoa(rows-1000) || got[999].ID != strconv.Itoa(rows-1) {
		t.Fatalf("wrong rows: len=%d first=%s last=%s", len(got), got[0].ID, got[len(got)-1].ID)
	}
	if elapsed > 100*time.Millisecond {
		t.Errorf("Tail on %d-row file took %v, want <100ms", rows, elapsed)
	}
}
