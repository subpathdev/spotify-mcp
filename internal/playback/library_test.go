package playback

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeLibrary records the calls that reach the ports.
type fakeLibrary struct {
	calls []string
}

func (f *fakeLibrary) record(format string, a ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, a...))
}

func (f *fakeLibrary) MyPlaylists(_ context.Context, limit, offset int) (Page[Playlist], error) {
	f.record("playlists %d %d", limit, offset)
	return Page[Playlist]{}, nil
}
func (f *fakeLibrary) CreatePlaylist(_ context.Context, spec PlaylistSpec) (Playlist, error) {
	f.record("create %q %q %t %t", spec.Name, spec.Description, spec.Public, spec.Collaborative)
	return NewPlaylist(must(ParseURI("spotify:playlist:new")), spec, "Jan", 0)
}
func (f *fakeLibrary) PlaylistItems(_ context.Context, pl URI, limit, offset int) (Page[PlaylistEntry], error) {
	f.record("items %s %d %d", pl, limit, offset)
	return Page[PlaylistEntry]{}, nil
}
func (f *fakeLibrary) AddToPlaylist(_ context.Context, pl URI, items []URI, pos int) (Snapshot, error) {
	f.record("add %s %v %d", pl, items, pos)
	return ParseSnapshot("s2")
}
func (f *fakeLibrary) RemoveFromPlaylist(_ context.Context, pl URI, items []URI, snap Snapshot) (Snapshot, error) {
	f.record("remove %s %v %s", pl, items, snap)
	return ParseSnapshot("s3")
}
func (f *fakeLibrary) RecentlyPlayed(_ context.Context, limit int) ([]Played, error) {
	f.record("recent %d", limit)
	return nil, nil
}
func (f *fakeLibrary) Details(_ context.Context, u URI) (Details, error) {
	f.record("details %s", u)
	return NewDetails(must(NewItem(u, "x")))
}

func uris(ss ...string) []URI {
	out := make([]URI, len(ss))
	for i, s := range ss {
		out[i] = must(ParseURI(s))
	}
	return out
}

func manyTracks(n int) []URI {
	out := make([]URI, n)
	for i := range out {
		out[i] = must(NewURI(KindTrack(), fmt.Sprintf("t%d", i)))
	}
	return out
}

func TestLibraryRules(t *testing.T) {
	ctx := context.Background()
	pl := must(ParseURI("spotify:playlist:p1"))
	album := must(ParseURI("spotify:album:a1"))
	snap := must(ParseSnapshot("s1"))
	for _, tc := range []struct {
		name    string
		call    func(Library) error
		want    string // the port call; empty when the rule must refuse
		wantErr string
	}{
		{"playlists default page", func(l Library) error { _, err := l.Playlists(ctx, 0, 0); return err }, "playlists 20 0", ""},
		{"playlists capped", func(l Library) error { _, err := l.Playlists(ctx, 500, 40); return err }, "playlists 50 40", ""},
		{"playlists negative offset", func(l Library) error { _, err := l.Playlists(ctx, 5, -1); return err }, "", "negative"},
		{"create trims", func(l Library) error {
			_, err := l.CreatePlaylist(ctx, PlaylistSpec{Name: "  Heiligabend ", Description: " Xmas "})
			return err
		}, `create "Heiligabend" "Xmas" false false`, ""},
		{"create needs name", func(l Library) error { _, err := l.CreatePlaylist(ctx, PlaylistSpec{Name: "  "}); return err }, "", "name"},
		{"collaborative must be private", func(l Library) error {
			_, err := l.CreatePlaylist(ctx, PlaylistSpec{Name: "x", Public: true, Collaborative: true})
			return err
		}, "", "private"},
		{"items default page", func(l Library) error { _, err := l.PlaylistItems(ctx, pl, 0, 50); return err }, "items spotify:playlist:p1 50 50", ""},
		{"items need a playlist", func(l Library) error { _, err := l.PlaylistItems(ctx, album, 0, 0); return err }, "", "not a playlist"},
		{"add appends", func(l Library) error {
			_, err := l.AddToPlaylist(ctx, pl, uris("spotify:track:1", "spotify:episode:2"), AppendAtEnd)
			return err
		}, "add spotify:playlist:p1 [spotify:track:1 spotify:episode:2] -1", ""},
		{"add at position", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, uris("spotify:track:1"), 0); return err },
			"add spotify:playlist:p1 [spotify:track:1] 0", ""},
		{"add 100", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, manyTracks(100), AppendAtEnd); return err }, "add", ""},
		{"add 101", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, manyTracks(101), AppendAtEnd); return err }, "", "at most 100"},
		{"add nothing", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, nil, AppendAtEnd); return err }, "", "no tracks"},
		{"add an album", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, []URI{album}, AppendAtEnd); return err }, "", "not a track"},
		{"add zero URI", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, []URI{{}}, AppendAtEnd); return err }, "", "not a track"},
		{"add bad position", func(l Library) error { _, err := l.AddToPlaylist(ctx, pl, uris("spotify:track:1"), -2); return err }, "", "negative"},
		{"add to album", func(l Library) error {
			_, err := l.AddToPlaylist(ctx, album, uris("spotify:track:1"), AppendAtEnd)
			return err
		}, "", "not a playlist"},
		{"remove dedupes", func(l Library) error {
			_, err := l.RemoveFromPlaylist(ctx, pl, uris("spotify:track:1", "spotify:track:2", "spotify:track:1"), snap)
			return err
		}, "remove spotify:playlist:p1 [spotify:track:1 spotify:track:2] s1", ""},
		{"remove an artist", func(l Library) error {
			_, err := l.RemoveFromPlaylist(ctx, pl, uris("spotify:artist:1"), Snapshot{})
			return err
		}, "", "not a track"},
		{"recent default", func(l Library) error { _, err := l.RecentlyPlayed(ctx, 0); return err }, "recent 20", ""},
		{"recent capped", func(l Library) error { _, err := l.RecentlyPlayed(ctx, 99); return err }, "recent 50", ""},
		{"details of an artist", func(l Library) error { _, err := l.Details(ctx, must(ParseURI("spotify:artist:x"))); return err }, "details spotify:artist:x", ""},
		{"details of a playlist", func(l Library) error { _, err := l.Details(ctx, pl); return err }, "", "tracks, albums and artists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLibrary{}
			err := tc.call(NewLibrary(f))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want %q", err, tc.wantErr)
				}
				if len(f.calls) != 0 {
					t.Fatalf("refused input reached Spotify: %v", f.calls)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 1 || !strings.HasPrefix(f.calls[0], tc.want) {
				t.Fatalf("calls %q, want %q", f.calls, tc.want)
			}
		})
	}
}

func TestReleaseDate(t *testing.T) {
	for _, tc := range []struct{ in, precision, want string }{
		{"1994", "year", "1994"},
		{"1994-12", "month", "1994-12"},
		{"1994-12-24", "day", "1994-12-24"},
		{"1994", "", "1994"},
		{"1994-12-24", "", "1994-12-24"},
	} {
		d, err := ParseReleaseDate(tc.in, tc.precision)
		if err != nil || d.String() != tc.want || d.Year() != 1994 {
			t.Errorf("%q/%q: %v %v", tc.in, tc.precision, d, err)
		}
	}
	for _, tc := range []struct{ in, precision string }{{"", ""}, {"0000-13", "month"}, {"1994", "century"}, {"1994-12-24", "year"}} {
		if _, err := ParseReleaseDate(tc.in, tc.precision); err == nil {
			t.Errorf("%q/%q accepted", tc.in, tc.precision)
		}
	}
	if !(ReleaseDate{}).IsZero() || (ReleaseDate{}).String() != "" {
		t.Error("zero release date")
	}
}

func TestLibraryValues(t *testing.T) {
	for _, s := range []string{"", " ", "a b"} {
		if _, err := ParseSnapshot(s); err == nil {
			t.Errorf("snapshot %q accepted", s)
		}
	}
	if _, err := NewURI(KindTrack(), "../me"); err == nil {
		t.Error("path in ID accepted")
	}
	if _, err := NewURI(Kind{}, "abc"); err == nil {
		t.Error("URI without kind accepted")
	}
	if u, err := NewURI(KindPlaylist(), " 37i9dQZF1DX0Yxoavh5qJV "); err != nil || u.String() != "spotify:playlist:37i9dQZF1DX0Yxoavh5qJV" || u.ID() != "37i9dQZF1DX0Yxoavh5qJV" {
		t.Errorf("%v %v", u, err)
	}
	if _, err := NewPlaylist(must(ParseURI("spotify:album:1")), PlaylistSpec{}, "", 0); err == nil {
		t.Error("album accepted as playlist")
	}
	if _, err := NewPlaylistEntry(0, nil, time.Time{}); err == nil {
		t.Error("entry without item accepted")
	}
	it := must(NewItem(must(ParseURI("spotify:track:1")), "x"))
	if _, err := NewPlayed(it, time.Time{}); err == nil {
		t.Error("played without time accepted")
	}
	q := NewQueue(it, []Item{it})
	q.Next()[0] = nil
	if q.Next()[0] == nil {
		t.Error("Next shared its slice")
	}
	d := must(NewDetails(it, WithGenres("pop")))
	d.Genres()[0] = "changed"
	if d.Genres()[0] != "pop" {
		t.Error("Genres shared its slice")
	}
	if !KindTrack().IsPlayable() || KindAlbum().IsPlayable() || (Kind{}).IsContext() {
		t.Error("kind predicates")
	}
}
