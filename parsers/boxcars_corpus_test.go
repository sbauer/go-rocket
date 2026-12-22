package parsers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// boxcarsKnownFailures lists Boxcars good/ replays that are currently expected
// to fail decoding or snapshot verification, keyed by replay basename with a
// brief reason. The corpus test fails if an unlisted replay fails or if a
// listed replay starts passing without being removed from this map.
var boxcarsKnownFailures = map[string]string{}

func TestBoxcarsCorpus(t *testing.T) {
	corpusDir := strings.TrimSpace(os.Getenv("BOXCARS_CORPUS_DIR"))
	if corpusDir == "" {
		t.Skip("set BOXCARS_CORPUS_DIR to run the Boxcars replay corpus test")
	}

	problems, passed, total, err := evaluateBoxcarsCorpus(corpusDir, boxcarsKnownFailures, checkBoxcarsReplay)
	if err != nil {
		t.Fatalf("evaluate Boxcars corpus: %v", err)
	}
	t.Logf("Boxcars corpus: %d / %d replays passed (known failures: %d)", passed, total, len(boxcarsKnownFailures))
	for _, problem := range problems {
		t.Error(problem)
	}
}

func checkBoxcarsReplay(path string) (int, error) {
	replay, err := ParseFile(path, ParseOptions{
		CRCValidation: CRCValidationAlways,
		DecodeNetwork: true,
	})
	if err != nil {
		return 0, err
	}
	if _, err := replay.MatchData(); err != nil {
		return 0, fmt.Errorf("MatchData: %w", err)
	}
	return len(replay.Frames), nil
}

func evaluateBoxcarsCorpus(
	corpusDir string,
	knownFailures map[string]string,
	checkReplay func(path string) (int, error),
) (problems []string, passed int, total int, err error) {
	replaysDir := filepath.Join(corpusDir, "assets", "replays", "good")
	entries, err := ioutil.ReadDir(replaysDir)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("read replays directory %q: %w", replaysDir, err)
	}

	replays := make([]string, 0, len(entries))
	replaySet := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".replay" {
			continue
		}
		replays = append(replays, entry.Name())
		replaySet[entry.Name()] = true
	}
	sort.Strings(replays)
	if len(replays) == 0 {
		return nil, 0, 0, fmt.Errorf("no .replay files found in %q", replaysDir)
	}

	snapshotsDir := filepath.Join(corpusDir, "tests", "snapshots")
	snapshots, err := loadBoxcarsSnapshots(snapshotsDir)
	if err != nil {
		return nil, 0, 0, err
	}

	type replayResult struct {
		name            string
		errMsg          string
		missingSnapshot bool
		succeeded       bool
	}

	results := make([]replayResult, len(replays))
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(replays) {
		workers = len(replays)
	}

	jobs := make(chan int, len(replays))
	for i := range replays {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				name := replays[idx]
				expectedFrames, hasSnapshot := snapshots[name]
				if !hasSnapshot {
					results[idx] = replayResult{
						name:            name,
						errMsg:          "missing Boxcars snapshot",
						missingSnapshot: true,
					}
					continue
				}
				gotFrames, checkErr := checkReplay(filepath.Join(replaysDir, name))
				if checkErr != nil {
					results[idx] = replayResult{
						name:   name,
						errMsg: checkErr.Error(),
					}
					continue
				}
				if gotFrames != expectedFrames {
					results[idx] = replayResult{
						name:   name,
						errMsg: fmt.Sprintf("frame count = %d, want snapshot %d", gotFrames, expectedFrames),
					}
					continue
				}
				results[idx] = replayResult{
					name:      name,
					succeeded: true,
				}
			}
		}()
	}
	wg.Wait()

	for _, res := range results {
		if res.missingSnapshot {
			problems = append(problems, fmt.Sprintf("%s: %s", res.name, res.errMsg))
			continue
		}
		knownReason, isKnown := knownFailures[res.name]
		if res.succeeded {
			passed++
			if isKnown {
				problems = append(problems, fmt.Sprintf("%s: passed unexpectedly; remove from boxcarsKnownFailures (was: %s)", res.name, knownReason))
			}
			continue
		}
		if !isKnown {
			problems = append(problems, fmt.Sprintf("%s: %s", res.name, res.errMsg))
		}
	}

	staleKnown := make([]string, 0)
	for name := range knownFailures {
		if !replaySet[name] {
			staleKnown = append(staleKnown, name)
		}
	}
	sort.Strings(staleKnown)
	for _, name := range staleKnown {
		problems = append(problems, fmt.Sprintf("%s: listed in boxcarsKnownFailures but not present in %q", name, replaysDir))
	}

	return problems, passed, len(replays), nil
}

func loadBoxcarsSnapshots(snapshotsDir string) (map[string]int, error) {
	entries, err := ioutil.ReadDir(snapshotsDir)
	if err != nil {
		return nil, fmt.Errorf("read snapshots directory %q: %w", snapshotsDir, err)
	}

	const goodPrefix = "assets/replays/good/"
	snapshots := make(map[string]int, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".snap" {
			continue
		}
		path := filepath.Join(snapshotsDir, entry.Name())
		data, err := ioutil.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read snapshot %q: %w", path, err)
		}
		inputFile, body, err := parseBoxcarsSnapshotHeader(data)
		if err != nil {
			return nil, fmt.Errorf("parse snapshot %q: %w", entry.Name(), err)
		}
		normalizedInput := strings.ReplaceAll(inputFile, "\\", "/")
		if !strings.HasPrefix(normalizedInput, goodPrefix) {
			continue
		}
		replayName := strings.TrimPrefix(normalizedInput, goodPrefix)
		if strings.Contains(replayName, "/") {
			continue
		}
		frames, err := parseBoxcarsSnapshotFrames(body)
		if err != nil {
			return nil, fmt.Errorf("parse snapshot %q: %w", entry.Name(), err)
		}
		if _, exists := snapshots[replayName]; exists {
			return nil, fmt.Errorf("duplicate snapshot for replay %q", replayName)
		}
		snapshots[replayName] = frames
	}
	if len(snapshots) == 0 {
		return nil, fmt.Errorf("no good-replay .snap files found in %q", snapshotsDir)
	}
	return snapshots, nil
}

func parseBoxcarsSnapshotHeader(data []byte) (inputFile, body string, err error) {
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "", "", errors.New("missing frontmatter header")
	}
	rest := normalized[len("---\n"):]
	sep := strings.Index(rest, "\n---\n")
	if sep < 0 {
		return "", "", errors.New("unterminated frontmatter header")
	}
	frontmatter := rest[:sep]
	body = rest[sep+len("\n---\n"):]

	for _, line := range strings.Split(frontmatter, "\n") {
		if strings.HasPrefix(line, "input_file:") {
			inputFile = strings.TrimSpace(strings.TrimPrefix(line, "input_file:"))
			break
		}
	}
	return inputFile, body, nil
}

func parseBoxcarsSnapshotFrames(body string) (int, error) {
	var payload struct {
		Frames *int `json:"frames"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return 0, fmt.Errorf("decode snapshot JSON: %w", err)
	}
	if payload.Frames == nil {
		return 0, errors.New("missing frames field in snapshot JSON")
	}
	if *payload.Frames < 0 {
		return 0, fmt.Errorf("negative frames count: %d", *payload.Frames)
	}
	return *payload.Frames, nil
}

func parseBoxcarsSnapshot(data []byte) (string, int, error) {
	inputFile, body, err := parseBoxcarsSnapshotHeader(data)
	if err != nil {
		return "", 0, err
	}
	if inputFile == "" {
		return "", 0, errors.New("missing input_file in frontmatter")
	}
	frames, err := parseBoxcarsSnapshotFrames(body)
	if err != nil {
		return "", 0, err
	}
	return inputFile, frames, nil
}

func TestParseBoxcarsSnapshot(t *testing.T) {
	tests := []struct {
		name       string
		data       string
		wantInput  string
		wantFrames int
		wantErr    string
	}{
		{
			name:       "valid LF snapshot",
			data:       "---\nsource: tests/integration_tests.rs\nexpression: snapshot\ninput_file: assets/replays/good/002c.replay\n---\n{\n  \"frames\": 8421,\n  \"hex\": \"0xabc\"\n}\n",
			wantInput:  "assets/replays/good/002c.replay",
			wantFrames: 8421,
		},
		{
			name:       "valid CRLF snapshot with zero frames",
			data:       "---\r\ninput_file: assets/replays/good/no-frames.replay\r\n---\r\n{\"frames\": 0}\r\n",
			wantInput:  "assets/replays/good/no-frames.replay",
			wantFrames: 0,
		},
		{
			name:    "missing frontmatter",
			data:    "{\"frames\": 10}\n",
			wantErr: "missing frontmatter header",
		},
		{
			name:    "unterminated frontmatter",
			data:    "---\ninput_file: a.replay\n{\"frames\": 10}\n",
			wantErr: "unterminated frontmatter header",
		},
		{
			name:    "missing input_file",
			data:    "---\nsource: tests/integration_tests.rs\n---\n{\"frames\": 10}\n",
			wantErr: "missing input_file",
		},
		{
			name:    "invalid JSON",
			data:    "---\ninput_file: a.replay\n---\nnot-json\n",
			wantErr: "decode snapshot JSON",
		},
		{
			name:    "missing frames field",
			data:    "---\ninput_file: a.replay\n---\n{\"hex\": \"0x1\"}\n",
			wantErr: "missing frames field",
		},
		{
			name:    "negative frames field",
			data:    "---\ninput_file: a.replay\n---\n{\"frames\": -1}\n",
			wantErr: "negative frames count",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input, frames, err := parseBoxcarsSnapshot([]byte(tt.data))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got err %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if input != tt.wantInput || frames != tt.wantFrames {
				t.Fatalf("got (%q, %d), want (%q, %d)", input, frames, tt.wantInput, tt.wantFrames)
			}
		})
	}
}

func TestEvaluateBoxcarsCorpus(t *testing.T) {
	setupDir := func(t *testing.T, replays []string, snapshots map[string]int) string {
		t.Helper()
		dir, err := ioutil.TempDir("", "boxcars-corpus-test-*")
		if err != nil {
			t.Fatal(err)
		}
		replaysDir := filepath.Join(dir, "assets", "replays", "good")
		snapshotsDir := filepath.Join(dir, "tests", "snapshots")
		if err := os.MkdirAll(replaysDir, 0755); err != nil {
			os.RemoveAll(dir)
			t.Fatal(err)
		}
		if err := os.MkdirAll(snapshotsDir, 0755); err != nil {
			os.RemoveAll(dir)
			t.Fatal(err)
		}
		for _, name := range replays {
			if err := ioutil.WriteFile(filepath.Join(replaysDir, name), []byte("stub"), 0600); err != nil {
				os.RemoveAll(dir)
				t.Fatal(err)
			}
		}
		for name, frames := range snapshots {
			snap := fmt.Sprintf("---\nsource: tests/integration_tests.rs\ninput_file: assets/replays/good/%s\n---\n{\"frames\": %d}\n", name, frames)
			snapFile := filepath.Join(snapshotsDir, "integration_tests__replay_snapshots@"+name+".snap")
			if err := ioutil.WriteFile(snapFile, []byte(snap), 0600); err != nil {
				os.RemoveAll(dir)
				t.Fatal(err)
			}
		}
		return dir
	}

	t.Run("all passing", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay", "b.replay"}, map[string]int{"a.replay": 10, "b.replay": 20})
		defer os.RemoveAll(dir)

		problems, passed, total, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(path string) (int, error) {
			if filepath.Base(path) == "a.replay" {
				return 10, nil
			}
			return 20, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if len(problems) != 0 || passed != 2 || total != 2 {
			t.Fatalf("got problems=%v passed=%d total=%d, want 0 problems and 2/2", problems, passed, total)
		}
	})

	t.Run("regression fails when unlisted", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay", "b.replay"}, map[string]int{"a.replay": 10, "b.replay": 20})
		defer os.RemoveAll(dir)

		problems, passed, total, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(path string) (int, error) {
			if filepath.Base(path) == "b.replay" {
				return 0, errors.New("unknown attribute")
			}
			return 10, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if passed != 1 || total != 2 || len(problems) != 1 || !strings.Contains(problems[0], "b.replay: unknown attribute") {
			t.Fatalf("got problems=%v passed=%d total=%d", problems, passed, total)
		}
	})

	t.Run("frame count mismatch fails", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay"}, map[string]int{"a.replay": 10})
		defer os.RemoveAll(dir)

		problems, passed, total, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(string) (int, error) {
			return 9, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if passed != 0 || total != 1 || len(problems) != 1 || !strings.Contains(problems[0], "frame count = 9, want snapshot 10") {
			t.Fatalf("got problems=%v passed=%d total=%d", problems, passed, total)
		}
	})

	t.Run("known failure allowed while failing", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay", "b.replay"}, map[string]int{"a.replay": 10, "b.replay": 20})
		defer os.RemoveAll(dir)

		known := map[string]string{"b.replay": "tracked in #999"}
		problems, passed, total, err := evaluateBoxcarsCorpus(dir, known, func(path string) (int, error) {
			if filepath.Base(path) == "b.replay" {
				return 0, errors.New("unsupported class")
			}
			return 10, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if len(problems) != 0 || passed != 1 || total != 2 {
			t.Fatalf("got problems=%v passed=%d total=%d, want 0 problems and 1/2", problems, passed, total)
		}
	})

	t.Run("known failure that passes fails test", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay"}, map[string]int{"a.replay": 10})
		defer os.RemoveAll(dir)

		known := map[string]string{"a.replay": "previously unsupported"}
		problems, passed, total, err := evaluateBoxcarsCorpus(dir, known, func(string) (int, error) {
			return 10, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if passed != 1 || total != 1 || len(problems) != 1 || !strings.Contains(problems[0], "passed unexpectedly; remove from boxcarsKnownFailures") {
			t.Fatalf("got problems=%v passed=%d total=%d", problems, passed, total)
		}
	})

	t.Run("stale known failure not in corpus fails", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay"}, map[string]int{"a.replay": 10})
		defer os.RemoveAll(dir)

		known := map[string]string{"ghost.replay": "removed replay"}
		problems, _, _, err := evaluateBoxcarsCorpus(dir, known, func(string) (int, error) {
			return 10, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if len(problems) != 1 || !strings.Contains(problems[0], "ghost.replay: listed in boxcarsKnownFailures but not present") {
			t.Fatalf("got problems=%v", problems)
		}
	})

	t.Run("missing snapshot fails even if listed as known failure", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay", "b.replay"}, map[string]int{"a.replay": 10})
		defer os.RemoveAll(dir)

		known := map[string]string{"b.replay": "known decode failure"}
		problems, _, _, err := evaluateBoxcarsCorpus(dir, known, func(string) (int, error) {
			return 10, nil
		})
		if err != nil {
			t.Fatalf("unexpected setup error: %v", err)
		}
		if len(problems) != 1 || !strings.Contains(problems[0], "b.replay: missing Boxcars snapshot") {
			t.Fatalf("got problems=%v", problems)
		}
	})

	t.Run("non-good snapshots are ignored and duplicate good snapshots fail", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay"}, map[string]int{"a.replay": 10})
		defer os.RemoveAll(dir)

		otherSnap := filepath.Join(dir, "tests", "snapshots", "bad.snap")
		if err := ioutil.WriteFile(otherSnap, []byte("---\ninput_file: assets/replays/bad/a.replay\n---\n{\"error\": \"invalid header\"}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		noInputSnap := filepath.Join(dir, "tests", "snapshots", "unit.snap")
		if err := ioutil.WriteFile(noInputSnap, []byte("---\nsource: tests/unit.rs\n---\nplain text output\n"), 0600); err != nil {
			t.Fatal(err)
		}
		problems, passed, total, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(string) (int, error) {
			return 10, nil
		})
		if err != nil || len(problems) != 0 || passed != 1 || total != 1 {
			t.Fatalf("non-good snapshot caused error: problems=%v passed=%d total=%d err=%v", problems, passed, total, err)
		}

		dupSnap := filepath.Join(dir, "tests", "snapshots", "duplicate.snap")
		if err := ioutil.WriteFile(dupSnap, []byte("---\ninput_file: assets/replays/good/a.replay\n---\n{\"frames\": 10}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(string) (int, error) {
			return 10, nil
		}); err == nil || !strings.Contains(err.Error(), `duplicate snapshot for replay "a.replay"`) {
			t.Fatalf("got err %v, want duplicate snapshot error", err)
		}
	})

	t.Run("good snapshot missing frames field still fails", func(t *testing.T) {
		dir := setupDir(t, []string{"a.replay"}, map[string]int{})
		defer os.RemoveAll(dir)

		badGoodSnap := filepath.Join(dir, "tests", "snapshots", "good_missing_frames.snap")
		if err := ioutil.WriteFile(badGoodSnap, []byte("---\ninput_file: assets/replays/good/a.replay\n---\n{\"error\": \"unexpected\"}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := evaluateBoxcarsCorpus(dir, map[string]string{}, func(string) (int, error) {
			return 10, nil
		}); err == nil || !strings.Contains(err.Error(), "missing frames field") {
			t.Fatalf("got err %v, want missing frames field error", err)
		}
	})
}
