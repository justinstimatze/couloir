package substrate

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// StateDir resolves the couloir state directory ($XDG_STATE_HOME/couloir
// or ~/.local/state/couloir) and creates it.
func StateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	dir := filepath.Join(base, "couloir")
	return dir, os.MkdirAll(dir, 0o755)
}

// ObservationsPath is the default substrate location.
func ObservationsPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "observations.jsonl"), nil
}

// Append writes one observation as a single JSON line. Concurrent sessions
// each append whole lines under a few hundred bytes, well under the
// kernel's atomic-write boundary for O_APPEND — no lock file needed for a
// personal single-writer-per-line tool.
func Append(path string, obs Observation) error {
	b, err := json.Marshal(obs)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(b)
	return err
}

// Tail reads the last n observations from an observations file. It reads
// backwards from EOF in a window that doubles until it holds n decodable
// rows or covers the whole file, so the cost tracks n rather than file size
// (the file only grows; a front-to-back scan took seconds at 500k lines).
// Undecodable lines are skipped. A missing file returns an empty slice, not
// an error.
func Tail(path string, n int) ([]Observation, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if n <= 0 {
		return nil, nil
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()

	window := int64(n) * 512
	if window < 64*1024 {
		window = 64 * 1024
	}
	for {
		if window > size {
			window = size
		}
		start := size - window
		data := make([]byte, window)
		if _, err := f.ReadAt(data, start); err != nil && err != io.EOF {
			return nil, err
		}
		// A window that starts mid-file begins inside a line: drop that
		// partial line.
		if start > 0 {
			if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
				data = data[nl+1:]
			} else {
				data = nil
			}
		}
		var rows []Observation
		for len(data) > 0 {
			line := data
			if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
				line, data = data[:nl], data[nl+1:]
			} else {
				data = nil
			}
			if len(line) == 0 {
				continue
			}
			var o Observation
			if json.Unmarshal(line, &o) != nil {
				continue
			}
			rows = append(rows, o)
		}
		if len(rows) >= n || start == 0 {
			if len(rows) > n {
				rows = rows[len(rows)-n:]
			}
			return rows, nil
		}
		window *= 2
	}
}
