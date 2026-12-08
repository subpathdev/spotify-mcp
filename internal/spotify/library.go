package spotify

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/subpathdev/spotify-mcp/internal/playback"
)

// The endpoints below follow the Web API after Spotify's February 2026
// changes: playlists are created with POST /me/playlists, and a playlist's
// contents live under /playlists/{id}/items, whose entries carry "item"
// (formerly "track"). Batch lookups are gone, so details are fetched one by
// one.

type wirePlaylist struct {
	Name          string `json:"name"`
	URI           string `json:"uri"`
	Description   string `json:"description"`
	Public        *bool  `json:"public"`
	Collaborative bool   `json:"collaborative"`
	Owner         *struct {
		DisplayName string `json:"display_name"`
	} `json:"owner"`
	// Items holds the count since February 2026; Tracks before.
	Items  *wireTotal `json:"items"`
	Tracks *wireTotal `json:"tracks"`
}

type wireTotal struct {
	Total int `json:"total"`
}

// playlist maps a wire playlist; ok is false for malformed ones.
func (w wirePlaylist) playlist() (playback.Playlist, bool) {
	uri, err := playback.ParseURI(w.URI)
	if err != nil {
		return nil, false
	}
	spec := playback.PlaylistSpec{
		Name: w.Name,
		// Spotify sends descriptions HTML-escaped ("Rock &amp; Roll").
		Description:   html.UnescapeString(w.Description),
		Public:        w.Public != nil && *w.Public,
		Collaborative: w.Collaborative,
	}
	owner := ""
	if w.Owner != nil {
		owner = w.Owner.DisplayName
	}
	tracks := -1
	switch {
	case w.Items != nil:
		tracks = w.Items.Total
	case w.Tracks != nil:
		tracks = w.Tracks.Total
	}
	p, err := playback.NewPlaylist(uri, spec, owner, tracks)
	return p, err == nil
}

type wirePlaylistEntry struct {
	AddedAt string    `json:"added_at"`
	Item    *wireItem `json:"item"`
	Track   *wireItem `json:"track"` // before February 2026
}

type wirePage[T any] struct {
	Items  []T `json:"items"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

func pageQuery(limit, offset int) url.Values {
	return url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
}

func playlistItemsPath(u playback.URI) string {
	return "/playlists/" + url.PathEscape(u.ID()) + "/items"
}

// MyPlaylists implements playback.SpotifyPlaylists.
func (p *player) MyPlaylists(ctx context.Context, limit, offset int) (playback.Page[playback.Playlist], error) {
	var out wirePage[*wirePlaylist]
	if _, err := p.do(ctx, request{method: http.MethodGet, path: "/me/playlists", query: pageQuery(limit, offset), out: &out}); err != nil {
		return playback.Page[playback.Playlist]{}, err
	}
	page := playback.Page[playback.Playlist]{Offset: out.Offset, Total: out.Total}
	for _, w := range out.Items {
		if w == nil { // Spotify sends null for some unavailable playlists
			continue
		}
		if pl, ok := w.playlist(); ok {
			page.Items = append(page.Items, pl)
		}
	}
	return page, nil
}

// CreatePlaylist implements playback.SpotifyPlaylists.
func (p *player) CreatePlaylist(ctx context.Context, spec playback.PlaylistSpec) (playback.Playlist, error) {
	body := map[string]any{"name": spec.Name, "public": spec.Public, "collaborative": spec.Collaborative}
	if spec.Description != "" {
		body["description"] = spec.Description
	}
	var out wirePlaylist
	if _, err := p.do(ctx, request{method: http.MethodPost, path: "/me/playlists", body: body, out: &out}); err != nil {
		return nil, err
	}
	pl, ok := out.playlist()
	if !ok {
		return nil, fmt.Errorf("spotify created the playlist but sent no valid URI (%q)", out.URI)
	}
	return pl, nil
}

// PlaylistItems implements playback.SpotifyPlaylists.
func (p *player) PlaylistItems(ctx context.Context, playlist playback.URI, limit, offset int) (playback.Page[playback.PlaylistEntry], error) {
	q := pageQuery(limit, offset)
	q.Set("additional_types", "track,episode")
	var out wirePage[wirePlaylistEntry]
	if _, err := p.do(ctx, request{method: http.MethodGet, path: playlistItemsPath(playlist), query: q, out: &out}); err != nil {
		return playback.Page[playback.PlaylistEntry]{}, err
	}
	page := playback.Page[playback.PlaylistEntry]{Offset: out.Offset, Total: out.Total}
	for i, w := range out.Items {
		wi := w.Item
		if wi == nil {
			wi = w.Track
		}
		if wi == nil {
			continue
		}
		it, ok := wi.item()
		if !ok { // local files and other items without a usable URI
			continue
		}
		added, _ := time.Parse(time.RFC3339, w.AddedAt) // zero for old playlists
		e, err := playback.NewPlaylistEntry(out.Offset+i, it, added)
		if err != nil {
			return playback.Page[playback.PlaylistEntry]{}, err
		}
		page.Items = append(page.Items, e)
	}
	return page, nil
}

func uriStrings(items []playback.URI) []string {
	s := make([]string, len(items))
	for i, u := range items {
		s[i] = u.String()
	}
	return s
}

type wireSnapshot struct {
	SnapshotID string `json:"snapshot_id"`
}

func (w wireSnapshot) snapshot() (playback.Snapshot, error) {
	s, err := playback.ParseSnapshot(w.SnapshotID)
	if err != nil {
		return playback.Snapshot{}, errors.New("spotify changed the playlist but sent no snapshot ID")
	}
	return s, nil
}

// AddToPlaylist implements playback.SpotifyPlaylists.
func (p *player) AddToPlaylist(ctx context.Context, playlist playback.URI, items []playback.URI, position int) (playback.Snapshot, error) {
	body := map[string]any{"uris": uriStrings(items)}
	if position != playback.AppendAtEnd {
		body["position"] = position
	}
	var out wireSnapshot
	if _, err := p.do(ctx, request{method: http.MethodPost, path: playlistItemsPath(playlist), body: body, out: &out}); err != nil {
		return playback.Snapshot{}, err
	}
	return out.snapshot()
}

// RemoveFromPlaylist implements playback.SpotifyPlaylists.
func (p *player) RemoveFromPlaylist(ctx context.Context, playlist playback.URI, items []playback.URI, snapshot playback.Snapshot) (playback.Snapshot, error) {
	refs := make([]map[string]string, len(items))
	for i, u := range items {
		refs[i] = map[string]string{"uri": u.String()}
	}
	body := map[string]any{"items": refs}
	if !snapshot.IsZero() {
		body["snapshot_id"] = snapshot.String()
	}
	var out wireSnapshot
	if _, err := p.do(ctx, request{method: http.MethodDelete, path: playlistItemsPath(playlist), body: body, out: &out}); err != nil {
		return playback.Snapshot{}, err
	}
	return out.snapshot()
}

// RecentlyPlayed implements playback.SpotifyHistory.
func (p *player) RecentlyPlayed(ctx context.Context, limit int) ([]playback.Played, error) {
	var out struct {
		Items []struct {
			Track    *wireItem `json:"track"`
			PlayedAt string    `json:"played_at"`
		} `json:"items"`
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if _, err := p.do(ctx, request{method: http.MethodGet, path: "/me/player/recently-played", query: q, out: &out}); err != nil {
		return nil, err
	}
	var played []playback.Played
	for _, w := range out.Items {
		if w.Track == nil {
			continue
		}
		it, ok := w.Track.item()
		if !ok {
			continue
		}
		at, err := time.Parse(time.RFC3339, w.PlayedAt)
		if err != nil {
			continue
		}
		pl, err := playback.NewPlayed(it, at)
		if err != nil {
			return nil, err
		}
		played = append(played, pl)
	}
	return played, nil
}

// Queue implements playback.SpotifyQueue.
func (p *player) Queue(ctx context.Context) (playback.Queue, error) {
	var out struct {
		CurrentlyPlaying *wireItem  `json:"currently_playing"`
		Queue            []wireItem `json:"queue"`
	}
	if _, err := p.do(ctx, request{method: http.MethodGet, path: "/me/player/queue", out: &out}); err != nil {
		return nil, err
	}
	var current playback.Item
	if out.CurrentlyPlaying != nil {
		if it, ok := out.CurrentlyPlaying.item(); ok {
			current = it
		}
	}
	var next []playback.Item
	for _, w := range out.Queue {
		if it, ok := w.item(); ok {
			next = append(next, it)
		}
	}
	return playback.NewQueue(current, next), nil
}

// AddToQueue implements playback.SpotifyQueue.
func (p *player) AddToQueue(ctx context.Context, device playback.DeviceID, uri playback.URI) error {
	if !uri.Kind().IsPlayable() {
		return errors.New("only tracks and episodes can be queued")
	}
	q := deviceQuery(device)
	if q == nil {
		q = url.Values{}
	}
	q.Set("uri", uri.String())
	_, err := p.do(ctx, request{method: http.MethodPost, path: "/me/player/queue", query: q})
	return err
}

// Details implements playback.SpotifyCatalog.
func (p *player) Details(ctx context.Context, uri playback.URI) (playback.Details, error) {
	switch uri.Kind() {
	case playback.KindTrack():
		return p.trackDetails(ctx, uri)
	case playback.KindAlbum():
		return p.albumDetails(ctx, uri)
	case playback.KindArtist():
		return p.artistDetails(ctx, uri)
	}
	return nil, fmt.Errorf("no details for %s", uri.Kind())
}

func (p *player) get(ctx context.Context, collection string, uri playback.URI, out any) error {
	_, err := p.do(ctx, request{method: http.MethodGet, path: "/" + collection + "/" + url.PathEscape(uri.ID()), out: out})
	return err
}

func (p *player) trackDetails(ctx context.Context, uri playback.URI) (playback.Details, error) {
	var out struct {
		wireItem
		Explicit bool `json:"explicit"`
	}
	if err := p.get(ctx, "tracks", uri, &out); err != nil {
		return nil, err
	}
	it, ok := out.item()
	if !ok {
		return nil, fmt.Errorf("spotify sent no usable track for %s", uri)
	}
	opts := []playback.DetailsOption{playback.WithExplicit(out.Explicit)}
	if out.Album != nil {
		if d, err := playback.ParseReleaseDate(out.Album.ReleaseDate, out.Album.ReleaseDatePrecision); err == nil {
			opts = append(opts, playback.WithReleaseDate(d))
		}
	}
	return playback.NewDetails(it, opts...)
}

func (p *player) albumDetails(ctx context.Context, uri playback.URI) (playback.Details, error) {
	var out struct {
		wireItem
		ReleaseDate          string              `json:"release_date"`
		ReleaseDatePrecision string              `json:"release_date_precision"`
		TotalTracks          int                 `json:"total_tracks"`
		Genres               []string            `json:"genres"`
		Tracks               wirePage[*wireItem] `json:"tracks"`
	}
	if err := p.get(ctx, "albums", uri, &out); err != nil {
		return nil, err
	}
	it, ok := out.item()
	if !ok {
		return nil, fmt.Errorf("spotify sent no usable album for %s", uri)
	}
	var tracks []playback.Item
	for _, w := range out.Tracks.Items {
		if w == nil {
			continue
		}
		if t, ok := w.item(); ok {
			tracks = append(tracks, t)
		}
	}
	opts := []playback.DetailsOption{playback.WithTracks(max(out.TotalTracks, 0), tracks...), playback.WithGenres(out.Genres...)}
	if d, err := playback.ParseReleaseDate(out.ReleaseDate, out.ReleaseDatePrecision); err == nil {
		opts = append(opts, playback.WithReleaseDate(d))
	}
	return playback.NewDetails(it, opts...)
}

func (p *player) artistDetails(ctx context.Context, uri playback.URI) (playback.Details, error) {
	var out struct {
		wireItem
		Genres []string `json:"genres"`
	}
	if err := p.get(ctx, "artists", uri, &out); err != nil {
		return nil, err
	}
	it, ok := out.item()
	if !ok {
		return nil, fmt.Errorf("spotify sent no usable artist for %s", uri)
	}
	return playback.NewDetails(it, playback.WithGenres(out.Genres...))
}
