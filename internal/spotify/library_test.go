package spotify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/subpathdev/spotify-mcp/internal/playback"
)

func writeJSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = io.WriteString(w, body)
	}
}

func TestMyPlaylists(t *testing.T) {
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /me/playlists": writeJSON(`{"offset":20,"total":23,"items":[null,
			{"name":"Xmas","uri":"spotify:playlist:p1","description":"Rock &amp; Roll","public":false,
			 "collaborative":false,"owner":{"display_name":"Jan"},"items":{"total":12}},
			{"name":"Old","uri":"spotify:playlist:p2","public":true,"tracks":{"total":3}},
			{"name":"Broken","uri":"spotify:user:x"}]}`),
	})
	page, err := p.MyPlaylists(context.Background(), 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	if c := api.last(); c.query != "limit=20&offset=20" {
		t.Errorf("query %q", c.query)
	}
	if page.Offset != 20 || page.Total != 23 || len(page.Items) != 2 {
		t.Fatalf("page %+v", page)
	}
	x, old := page.Items[0], page.Items[1]
	if x.Name() != "Xmas" || x.Description() != "Rock & Roll" || x.Owner() != "Jan" || x.Tracks() != 12 || x.Public() || x.URI().String() != "spotify:playlist:p1" {
		t.Errorf("xmas %v %v %v %v", x.Name(), x.Description(), x.Owner(), x.Tracks())
	}
	if !old.Public() || old.Tracks() != 3 {
		t.Errorf("old: public %v tracks %d", old.Public(), old.Tracks())
	}
}

func TestCreatePlaylist(t *testing.T) {
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"POST /me/playlists": writeJSON(`{"name":"Heiligabend","uri":"spotify:playlist:new1","public":false,"owner":{"display_name":"Jan"},"items":{"total":0}}`),
	})
	pl, err := p.CreatePlaylist(context.Background(), playback.PlaylistSpec{Name: "Heiligabend", Description: "24.12."})
	if err != nil {
		t.Fatal(err)
	}
	c := api.last()
	if c.body != `{"collaborative":false,"description":"24.12.","name":"Heiligabend","public":false}` {
		t.Errorf("body %s", c.body)
	}
	if pl.URI().String() != "spotify:playlist:new1" || pl.Tracks() != 0 {
		t.Errorf("playlist %v %d", pl.URI(), pl.Tracks())
	}
}

func TestPlaylistItems(t *testing.T) {
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /playlists/p1/items": writeJSON(`{"offset":50,"total":53,"items":[
			{"added_at":"2026-12-01T10:00:00Z","item":{"type":"track","name":"Song","uri":"spotify:track:t1","artists":[{"name":"A"}],"album":{"name":"LP"},"duration_ms":1000}},
			{"added_at":"2026-12-01T10:00:00Z","is_local":true,"item":{"type":"track","name":"Local","uri":"spotify:local:a:b:c:1"}},
			{"added_at":"2020-01-01T00:00:00Z","track":{"type":"episode","name":"Ep","uri":"spotify:episode:e1","show":{"name":"Pod"}}},
			{"added_at":null,"item":null}]}`),
	})
	page, err := p.PlaylistItems(context.Background(), mustURI(t, "spotify:playlist:p1"), 50, 50)
	if err != nil {
		t.Fatal(err)
	}
	if q := api.last().query; !strings.Contains(q, "limit=50") || !strings.Contains(q, "offset=50") || !strings.Contains(q, "additional_types=track%2Cepisode") {
		t.Errorf("query %q", q)
	}
	if page.Total != 53 || len(page.Items) != 2 {
		t.Fatalf("page %+v", page)
	}
	song, ep := page.Items[0], page.Items[1]
	if song.Position() != 50 || song.Item().Name() != "Song" || song.AddedAt().Day() != 1 {
		t.Errorf("song at %d: %v", song.Position(), song.Item().Name())
	}
	// The local file at 51 is left out, but the positions stay true.
	if ep.Position() != 52 || ep.Item().Kind() != playback.KindEpisode() || ep.Item().Album() != "Pod" {
		t.Errorf("episode at %d: %v", ep.Position(), ep.Item().Name())
	}
}

func TestChangePlaylist(t *testing.T) {
	ctx := context.Background()
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"POST /playlists/p1/items":   writeJSON(`{"snapshot_id":"snap2"}`),
		"DELETE /playlists/p1/items": writeJSON(`{"snapshot_id":"snap3"}`),
	})
	pl := mustURI(t, "spotify:playlist:p1")
	items := []playback.URI{mustURI(t, "spotify:track:t1"), mustURI(t, "spotify:episode:e1")}

	snap, err := p.AddToPlaylist(ctx, pl, items, playback.AppendAtEnd)
	if err != nil || snap.String() != "snap2" {
		t.Fatalf("%v %v", snap, err)
	}
	if c := api.last(); c.body != `{"uris":["spotify:track:t1","spotify:episode:e1"]}` {
		t.Errorf("append body %s", c.body)
	}
	if _, err := p.AddToPlaylist(ctx, pl, items[:1], 0); err != nil {
		t.Fatal(err)
	}
	if c := api.last(); c.body != `{"position":0,"uris":["spotify:track:t1"]}` {
		t.Errorf("insert body %s", c.body)
	}

	snap, err = p.RemoveFromPlaylist(ctx, pl, items, playback.Snapshot{})
	if err != nil || snap.String() != "snap3" {
		t.Fatalf("%v %v", snap, err)
	}
	if c := api.last(); c.method != http.MethodDelete || c.body != `{"items":[{"uri":"spotify:track:t1"},{"uri":"spotify:episode:e1"}]}` {
		t.Errorf("remove %s %s", c.method, c.body)
	}
	if _, err := p.RemoveFromPlaylist(ctx, pl, items[:1], must(playback.ParseSnapshot("snap2"))); err != nil {
		t.Fatal(err)
	}
	if c := api.last(); c.body != `{"items":[{"uri":"spotify:track:t1"}],"snapshot_id":"snap2"}` {
		t.Errorf("remove with snapshot %s", c.body)
	}
}

func TestChangeWithoutSnapshotFails(t *testing.T) {
	p, _, _ := newPlayer(t, map[string]http.HandlerFunc{"POST /playlists/p1/items": writeJSON(`{}`)})
	if _, err := p.AddToPlaylist(context.Background(), mustURI(t, "spotify:playlist:p1"), []playback.URI{mustURI(t, "spotify:track:1")}, playback.AppendAtEnd); err == nil {
		t.Fatal("missing snapshot accepted")
	}
}

func TestMissingScope(t *testing.T) {
	ctx := context.Background()
	p, api, tokens := newPlayer(t, map[string]http.HandlerFunc{
		"GET /me/playlists": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"status":403,"message":"Insufficient client scope"}}`)
		},
		"GET /me/player/recently-played": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"status":401,"message":"Permissions missing"}}`)
		},
	})
	if _, err := p.MyPlaylists(ctx, 1, 0); !errors.Is(err, playback.ErrMissingScope) {
		t.Errorf("403: %v", err)
	}
	if _, err := p.RecentlyPlayed(ctx, 1); !errors.Is(err, playback.ErrMissingScope) {
		t.Errorf("401: %v", err)
	}
	// A missing scope isn't an expired token: no refresh, no retry.
	if len(tokens.invalidated) != 0 || api.count() != 2 {
		t.Errorf("invalidated %v after %d calls", tokens.invalidated, api.count())
	}
}

func TestRecentlyPlayed(t *testing.T) {
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /me/player/recently-played": writeJSON(`{"items":[
			{"played_at":"2026-12-06T19:30:00.123Z","track":{"type":"track","name":"Song","uri":"spotify:track:t1"}},
			{"played_at":"bad","track":{"type":"track","name":"X","uri":"spotify:track:t2"}},
			{"played_at":"2026-12-06T19:00:00Z","track":null}]}`),
	})
	played, err := p.RecentlyPlayed(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if api.last().query != "limit=7" {
		t.Errorf("query %q", api.last().query)
	}
	if len(played) != 1 || played[0].Item().Name() != "Song" || played[0].PlayedAt().Hour() != 19 {
		t.Fatalf("played %+v", played)
	}
}

func TestQueue(t *testing.T) {
	ctx := context.Background()
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /me/player/queue": writeJSON(`{"currently_playing":{"type":"track","name":"Now","uri":"spotify:track:t0"},
			"queue":[{"type":"track","name":"Next","uri":"spotify:track:t1"},{"type":"episode","name":"Ep","uri":"spotify:episode:e1"}]}`),
	})
	q, err := p.Queue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if q.Current().Name() != "Now" || len(q.Next()) != 2 || q.Next()[1].Kind() != playback.KindEpisode() {
		t.Fatalf("queue %v %v", q.Current(), q.Next())
	}

	if err := p.AddToQueue(ctx, mustDevice(t, "ph1"), mustURI(t, "spotify:track:t9")); err != nil {
		t.Fatal(err)
	}
	if c := api.last(); c.method != http.MethodPost || c.path != "/me/player/queue" || c.query != "device_id=ph1&uri=spotify%3Atrack%3At9" {
		t.Errorf("add %+v", c)
	}
	if err := p.AddToQueue(ctx, playback.DeviceID{}, mustURI(t, "spotify:episode:e1")); err != nil {
		t.Fatal(err)
	}
	if c := api.last(); c.query != "uri=spotify%3Aepisode%3Ae1" {
		t.Errorf("add to active %+v", c)
	}
}

func TestQueueNothingPlaying(t *testing.T) {
	p, _, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /me/player/queue": writeJSON(`{"currently_playing":null,"queue":[]}`),
	})
	q, err := p.Queue(context.Background())
	if err != nil || q.Current() != nil || len(q.Next()) != 0 {
		t.Fatalf("%v %v", q, err)
	}
}

func TestDetails(t *testing.T) {
	ctx := context.Background()
	p, api, _ := newPlayer(t, map[string]http.HandlerFunc{
		"GET /tracks/t1": writeJSON(`{"type":"track","name":"Last Christmas","uri":"spotify:track:t1","duration_ms":262000,"explicit":false,
			"artists":[{"name":"Wham!"}],"album":{"name":"Last Christmas","release_date":"1984-12","release_date_precision":"month"}}`),
		"GET /albums/a1": writeJSON(`{"type":"album","name":"Xmas","uri":"spotify:album:a1","artists":[{"name":"B"}],
			"release_date":"1994","release_date_precision":"year","total_tracks":12,"genres":[],
			"tracks":{"items":[{"type":"track","name":"One","uri":"spotify:track:x1","duration_ms":60000},null]}}`),
		"GET /artists/r1": writeJSON(`{"type":"artist","name":"Band","uri":"spotify:artist:r1","genres":["christmas","pop"]}`),
	})
	tr, err := p.Details(ctx, mustURI(t, "spotify:track:t1"))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Item().Name() != "Last Christmas" || tr.Item().Album() != "Last Christmas" || tr.ReleaseDate().String() != "1984-12" || tr.Explicit() {
		t.Errorf("track %v %v", tr.Item().Name(), tr.ReleaseDate())
	}
	al, err := p.Details(ctx, mustURI(t, "spotify:album:a1"))
	if err != nil {
		t.Fatal(err)
	}
	if al.TotalTracks() != 12 || len(al.Tracks()) != 1 || al.ReleaseDate().String() != "1994" || strings.Join(al.Item().Artists(), ",") != "B" {
		t.Errorf("album %d %d %v", al.TotalTracks(), len(al.Tracks()), al.ReleaseDate())
	}
	ar, err := p.Details(ctx, mustURI(t, "spotify:artist:r1"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ar.Genres(), ",") != "christmas,pop" || api.last().path != "/artists/r1" {
		t.Errorf("artist %v", ar.Genres())
	}
	if _, err := p.Details(ctx, mustURI(t, "spotify:playlist:p1")); err == nil {
		t.Error("playlist details accepted")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
