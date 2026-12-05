package dissect

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// A match the recording player reconnected to is saved in several folders: the rounds before the
// disconnect in the first Match-<date>-<id> folder, each round after a reconnect in a new folder (one
// local ranked match: R01–R04 in the first folder, rounds 5 and 6 in a folder each, minutes apart).
// Every round's header carries the same match ID (`id`) and its round number, so a match is put back
// together from sibling folders. The round recorded when the client dropped ends early: its header
// scores do not change, and the next round's starting scores give its result (inferRoundResults).

// splitMatchWindow is how long after a match folder's start time sibling folders are checked for
// rounds of the same match.
const splitMatchWindow = 3 * time.Hour

// ReadHeader reads only the header of a chunked replay (Y8S4+), without decompressing the body.
func ReadHeader(in io.Reader) (Header, error) {
	br := bufio.NewReader(in)
	chunked, err := testFileCompression(br)
	if err != nil {
		return Header{}, err
	}
	if !chunked {
		r, err := NewReader(br)
		if err != nil {
			return Header{}, err
		}
		return r.Header, nil
	}
	b, err := io.ReadAll(io.LimitReader(br, 1<<20)) // the header is a few KB
	if err != nil {
		return Header{}, err
	}
	r := &Reader{b: b}
	if err := r.readHeaderMagic(); err != nil {
		return Header{}, err
	}
	return r.readHeader()
}

func readFileHeader(path string) (Header, error) {
	f, err := os.Open(path)
	if err != nil {
		return Header{}, err
	}
	defer f.Close()
	return ReadHeader(f)
}

// matchFolderTime parses the start time in a folder name "Match-2026-12-04_18-35-55-22424".
func matchFolderTime(name string) (time.Time, bool) {
	name = filepath.Base(name)
	if i := strings.Index(name, "Match-"); i >= 0 {
		name = name[i+len("Match-"):]
	}
	if len(name) < 19 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02_15-04-05", name[:19])
	return t, err == nil
}

// splitMatchRounds returns the round files of sibling folders that belong to the same match as the
// rounds in paths (same match ID), recorded up to splitMatchWindow after the folder's start, and all
// round files ordered by round number.
func splitMatchRounds(dir string, paths []string) []string {
	if len(paths) == 0 {
		return paths
	}
	first, err := readFileHeader(paths[0])
	if err != nil || first.MatchID == "" {
		return paths
	}
	start, ok := matchFolderTime(dir)
	if !ok {
		return paths
	}
	type round struct {
		path   string
		number int
	}
	rounds := make([]round, 0, len(paths))
	numbers := make(map[int]bool)
	for _, p := range paths {
		h, err := readFileHeader(p)
		n := len(rounds)
		if err == nil {
			n = h.RoundNumber
		}
		rounds = append(rounds, round{p, n})
		numbers[n] = true
	}
	siblings, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		return paths
	}
	for _, s := range siblings {
		other := filepath.Join(filepath.Dir(dir), s.Name())
		if !s.IsDir() || filepath.Clean(other) == filepath.Clean(dir) {
			continue
		}
		t, ok := matchFolderTime(s.Name())
		if !ok || !t.After(start) || t.Sub(start) > splitMatchWindow {
			continue
		}
		files, err := os.ReadDir(other)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".rec") {
				continue
			}
			p := filepath.Join(other, f.Name())
			h, err := readFileHeader(p)
			if err != nil || h.MatchID != first.MatchID || numbers[h.RoundNumber] {
				break // a folder holds one match; its first round decides
			}
			rounds = append(rounds, round{p, h.RoundNumber})
			numbers[h.RoundNumber] = true
			log.Debug().Str("file", p).Int("round", h.RoundNumber).Msg("round of the same match in another folder")
		}
	}
	sort.SliceStable(rounds, func(a, b int) bool { return rounds[a].number < rounds[b].number })
	out := make([]string, len(rounds))
	for i, r := range rounds {
		out[i] = r.path
	}
	return out
}

// inferRoundResults gives a round whose recording ended early (header scores unchanged, no winner) the
// result implied by the next round's starting scores.
func inferRoundResults(rounds []*Reader) {
	for i := 0; i+1 < len(rounds); i++ {
		r, next := rounds[i], rounds[i+1]
		if r == nil || next == nil || r.Header.CodeVersion < Y9S4 {
			continue
		}
		t := &r.Header.Teams
		if t[0].Won || t[1].Won || t[0].Score != t[0].StartingScore || t[1].Score != t[1].StartingScore {
			continue
		}
		n := next.Header.Teams
		for k := 0; k < 2; k++ {
			if n[k].StartingScore == t[k].Score+1 && n[1-k].StartingScore == t[1-k].Score {
				t[k].Score++
				t[k].Won = true
				r.Header.ResultInferred = true
			}
		}
	}
}
