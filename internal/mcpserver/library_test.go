package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/spotify-mcp/internal/playback"
)

// fakeLibrary records calls; err, if set, is returned by every method.
type fakeLibrary struct {
	calls []string
	err   error
}

func (f *fakeLibrary) record(format string, a ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, a...))
}

func (f *fakeLibrary) last() string {
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

var xmas = must(playback.NewPlaylist(must(playback.ParseURI("spotify:playlist:p1")),
	playback.PlaylistSpec{Name: "Heiligabend", Description: "24.12."}, "Jan", 2))

func (f *fakeLibrary) Playlists(_ context.Context, limit, offset int) (playback.Page[playback.Playlist], error) {
	f.record("playlists %d %d", limit, offset)
	return playback.Page[playback.Playlist]{Items: []playback.Playlist{xmas}, Offset: offset, Total: 7}, f.err
}
func (f *fakeLibrary) CreatePlaylist(_ context.Context, spec playback.PlaylistSpec) (playback.Playlist, error) {
	f.record("create %s|%s|%t|%t", spec.Name, spec.Description, spec.Public, spec.Collaborative)
	return xmas, f.err
}
func (f *fakeLibrary) PlaylistItems(_ context.Context, pl playback.URI, limit, offset int) (playback.Page[playback.PlaylistEntry], error) {
	f.record("items %s %d %d", pl, limit, offset)
	e := must(playback.NewPlaylistEntry(offset, song, time.Time{}))
	return playback.Page[playback.PlaylistEntry]{Items: []playback.PlaylistEntry{e}, Offset: offset, Total: 2}, f.err
}
func (f *fakeLibrary) AddToPlaylist(_ context.Context, pl playback.URI, items []playback.URI, pos int) (playback.Snapshot, error) {
	f.record("add %s %v %d", pl, items, pos)
	return must(playback.ParseSnapshot("s2")), f.err
}
func (f *fakeLibrary) RemoveFromPlaylist(_ context.Context, pl playback.URI, items []playback.URI, snap playback.Snapshot) (playback.Snapshot, error) {
	f.record("remove %s %v %q", pl, items, snap.String())
	return must(playback.ParseSnapshot("s3")), f.err
}
func (f *fakeLibrary) RecentlyPlayed(_ context.Context, limit int) ([]playback.Played, error) {
	f.record("recent %d", limit)
	at := time.Date(2026, 12, 6, 19, 30, 0, 0, time.UTC)
	return []playback.Played{must(playback.NewPlayed(song, at))}, f.err
}
func (f *fakeLibrary) Details(_ context.Context, u playback.URI) (playback.Details, error) {
	f.record("details %s", u)
	rd := must(playback.ParseReleaseDate("1984-12", "month"))
	return must(playback.NewDetails(song, playback.WithReleaseDate(rd), playback.WithExplicit(true))), f.err
}

func TestLibraryTools(t *testing.T) {
	l := &fakeLibrary{}
	cs := librarySession(t, &fakePlayer{}, l)
	for _, tc := range []struct {
		tool     string
		args     map[string]any
		wantCall string
		wantText string
	}{
		{"list_playlists", nil, "playlists 0 0", "1. Heiligabend (2 tracks, private, by Jan): 24.12. - spotify:playlist:p1"},
		{"list_playlists", map[string]any{"limit": 5, "offset": 5}, "playlists 5 5", "Playlists 6-6 of 7"},
		{"playlist_tracks", map[string]any{"playlist": "p1"}, "items spotify:playlist:p1 0 0", "1. Song by Band (LP) - spotify:track:s1"},
		{"playlist_tracks", map[string]any{"playlist": "spotify:playlist:p1", "offset": 50}, "items spotify:playlist:p1 0 50", "51. Song"},
		{"create_playlist", map[string]any{"name": "Heiligabend", "description": "24.12."}, "create Heiligabend|24.12.|false|false", "Created playlist Heiligabend"},
		{"create_playlist", map[string]any{"name": "x", "collaborative": true}, "create x||false|true", "Created"},
		{"add_to_playlist", map[string]any{"playlist": "p1", "tracks": []string{"spotify:track:a", "b"}},
			"add spotify:playlist:p1 [spotify:track:a spotify:track:b] -1", "Added 2 tracks to spotify:playlist:p1 at the end (snapshot s2)."},
		{"add_to_playlist", map[string]any{"playlist": "p1", "tracks": []string{"a"}, "position": 0},
			"add spotify:playlist:p1 [spotify:track:a] 0", "Added 1 track to spotify:playlist:p1 at position 0"},
		{"remove_from_playlist", map[string]any{"playlist": "p1", "tracks": []string{"a"}},
			`remove spotify:playlist:p1 [spotify:track:a] ""`, "Removed every occurrence of 1 track"},
		{"remove_from_playlist", map[string]any{"playlist": "p1", "tracks": []string{"a"}, "snapshot_id": "s2"},
			`remove spotify:playlist:p1 [spotify:track:a] "s2"`, "(snapshot s3)"},
		{"recently_played", map[string]any{"limit": 3}, "recent 3", "1. 2026-12-06T19:30:00Z: Song by Band (LP)"},
		{"get_info", map[string]any{"uri": "spotify:track:s1"}, "details spotify:track:s1", "Released: 1984-12"},
		{"get_info", map[string]any{"uri": "r1", "type": "artist"}, "details spotify:artist:r1", "Explicit: yes"},
	} {
		out, isErr := call(t, cs, tc.tool, tc.args)
		if isErr || l.last() != tc.wantCall || !strings.Contains(out, tc.wantText) {
			t.Errorf("%s %v: err=%v %q, call %q", tc.tool, tc.args, isErr, out, l.last())
		}
	}
}

func TestLibraryToolsRefuseBadInput(t *testing.T) {
	l := &fakeLibrary{}
	cs := librarySession(t, &fakePlayer{}, l)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"playlist_tracks", map[string]any{"playlist": "../me"}},
		{"add_to_playlist", map[string]any{"playlist": "p1", "tracks": []string{"spotify:track:a/b"}}},
		{"remove_from_playlist", map[string]any{"playlist": "p1", "tracks": []string{"a"}, "snapshot_id": "a b"}},
		{"get_info", map[string]any{"uri": "x", "type": "podcast"}},
		{"add_to_queue", map[string]any{"uri": "spotify:track:"}},
	} {
		if out, isErr := call(t, cs, tc.tool, tc.args); !isErr {
			t.Errorf("%s %v accepted: %q", tc.tool, tc.args, out)
		}
	}
	if len(l.calls) != 0 {
		t.Errorf("bad input reached the library: %v", l.calls)
	}
}

func TestLibraryErrorsReachTheModel(t *testing.T) {
	l := &fakeLibrary{err: errors.New("Connect it again with a new invite link")}
	out, isErr := call(t, librarySession(t, &fakePlayer{}, l), "list_playlists", nil)
	if !isErr || !strings.Contains(out, "invite link") {
		t.Fatalf("%v %q", isErr, out)
	}
}

func TestQueueTools(t *testing.T) {
	f := &fakePlayer{}
	cs := session(t, f)
	if out, _ := call(t, cs, "queue", nil); !strings.Contains(out, "Nothing is playing") {
		t.Errorf("empty queue: %s", out)
	}
	f.queue = playback.NewQueue(song, []playback.Item{song})
	if out, _ := call(t, cs, "queue", nil); !strings.Contains(out, "Now playing: Song") || !strings.Contains(out, "Next:\n1. Song") {
		t.Errorf("queue: %s", out)
	}
	f.queue = playback.NewQueue(song, nil)
	if out, _ := call(t, cs, "queue", nil); !strings.Contains(out, "Nothing queued after it.") {
		t.Errorf("queue without next: %s", out)
	}
	if out, isErr := call(t, cs, "add_to_queue", map[string]any{"uri": "t9", "device": "pixel"}); isErr || out != "Added spotify:track:t9 to the queue on Jan's Pixel 8." || f.calls[len(f.calls)-1] != "addqueue pixel spotify:track:t9" {
		t.Errorf("add_to_queue: %v %q %v", isErr, out, f.calls)
	}
}

// TestAnnotations pins the approval rule: reads are read-only, additive
// changes are not destructive, and only removals are destructive.
func TestAnnotations(t *testing.T) {
	res, err := session(t, &fakePlayer{}).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*mcp.ToolAnnotations{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool.Annotations
	}
	for _, name := range []string{"devices", "now_playing", "search", "list_playlists", "playlist_tracks", "queue", "recently_played", "get_info"} {
		if a := got[name]; a == nil || !a.ReadOnlyHint {
			t.Errorf("%s should be read-only: %+v", name, a)
		}
	}
	for _, name := range []string{"play", "pause", "resume", "next", "previous", "transfer", "create_playlist", "add_to_playlist", "add_to_queue"} {
		if a := got[name]; a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s should be a non-destructive write: %+v", name, a)
		}
	}
	if a := got["remove_from_playlist"]; a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || !*a.DestructiveHint || !a.IdempotentHint {
		t.Errorf("remove_from_playlist should be destructive and idempotent: %+v", a)
	}
	if len(got) != 18 {
		t.Errorf("%d tools, want 18", len(got))
	}
}
