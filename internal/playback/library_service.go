package playback

import (
	"context"
	"errors"
	"fmt"
)

// Library manages the connected account's playlists and looks things up in
// its history and in Spotify's catalog.
type Library interface {
	// Playlists lists the account's playlists; limit 0 means a default of
	// 20, more than MaxPageSize is capped.
	Playlists(ctx context.Context, limit, offset int) (Page[Playlist], error)
	// CreatePlaylist creates an empty playlist owned by the account.
	CreatePlaylist(ctx context.Context, spec PlaylistSpec) (Playlist, error)
	// PlaylistItems lists a page of a playlist; limit 0 means MaxPageSize.
	PlaylistItems(ctx context.Context, playlist URI, limit, offset int) (Page[PlaylistEntry], error)
	// AddToPlaylist adds 1..MaxItemsPerChange tracks or episodes at
	// position (0-based), or at the end for AppendAtEnd.
	AddToPlaylist(ctx context.Context, playlist URI, items []URI, position int) (Snapshot, error)
	// RemoveFromPlaylist removes every occurrence of 1..MaxItemsPerChange
	// tracks or episodes. A non-zero snapshot removes them from that version
	// of the playlist, so changes made since then are kept.
	RemoveFromPlaylist(ctx context.Context, playlist URI, items []URI, snapshot Snapshot) (Snapshot, error)
	// RecentlyPlayed lists the latest played tracks; limit 0 means a
	// default of 20, more than MaxPageSize is capped.
	RecentlyPlayed(ctx context.Context, limit int) ([]Played, error)
	// Details looks up a track, album or artist.
	Details(ctx context.Context, uri URI) (Details, error)
}

// LibraryPorts are the ports NewLibrary needs; one adapter may implement all.
type LibraryPorts interface {
	SpotifyPlaylists
	SpotifyHistory
	SpotifyCatalog
}

type library struct {
	playlists SpotifyPlaylists
	history   SpotifyHistory
	catalog   SpotifyCatalog
}

// NewLibrary returns a Library using sp.
func NewLibrary(sp LibraryPorts) Library {
	return &library{playlists: sp, history: sp, catalog: sp}
}

// pageLimit applies a default and the cap to limit.
func pageLimit(limit, def int) int {
	switch {
	case limit <= 0:
		return def
	case limit > MaxPageSize:
		return MaxPageSize
	}
	return limit
}

func checkOffset(offset int) error {
	if offset < 0 {
		return fmt.Errorf("offset %d is negative", offset)
	}
	return nil
}

func checkPlaylist(u URI) error {
	if u.Kind() != KindPlaylist() {
		return fmt.Errorf("%q is not a playlist; pass a spotify:playlist:<id> URI", u.String())
	}
	return nil
}

// checkItems applies the rules for items added to or removed from a
// playlist.
func checkItems(items []URI) error {
	switch {
	case len(items) == 0:
		return errors.New("no tracks given")
	case len(items) > MaxItemsPerChange:
		return fmt.Errorf("%d tracks given; Spotify takes at most %d per call, split them up", len(items), MaxItemsPerChange)
	}
	for _, u := range items {
		if !u.Kind().IsPlayable() {
			return fmt.Errorf("%q is not a track or episode; only those go into a playlist", u.String())
		}
	}
	return nil
}

func (l *library) Playlists(ctx context.Context, limit, offset int) (Page[Playlist], error) {
	if err := checkOffset(offset); err != nil {
		return Page[Playlist]{}, err
	}
	return l.playlists.MyPlaylists(ctx, pageLimit(limit, defaultPlaylistsPage), offset)
}

func (l *library) CreatePlaylist(ctx context.Context, spec PlaylistSpec) (Playlist, error) {
	spec, err := spec.check()
	if err != nil {
		return nil, err
	}
	return l.playlists.CreatePlaylist(ctx, spec)
}

func (l *library) PlaylistItems(ctx context.Context, playlist URI, limit, offset int) (Page[PlaylistEntry], error) {
	if err := checkPlaylist(playlist); err != nil {
		return Page[PlaylistEntry]{}, err
	}
	if err := checkOffset(offset); err != nil {
		return Page[PlaylistEntry]{}, err
	}
	return l.playlists.PlaylistItems(ctx, playlist, pageLimit(limit, defaultItemsPage), offset)
}

func (l *library) AddToPlaylist(ctx context.Context, playlist URI, items []URI, position int) (Snapshot, error) {
	if err := checkPlaylist(playlist); err != nil {
		return Snapshot{}, err
	}
	if err := checkItems(items); err != nil {
		return Snapshot{}, err
	}
	if position < AppendAtEnd {
		return Snapshot{}, fmt.Errorf("position %d is negative", position)
	}
	return l.playlists.AddToPlaylist(ctx, playlist, items, position)
}

func (l *library) RemoveFromPlaylist(ctx context.Context, playlist URI, items []URI, snapshot Snapshot) (Snapshot, error) {
	if err := checkPlaylist(playlist); err != nil {
		return Snapshot{}, err
	}
	if err := checkItems(items); err != nil {
		return Snapshot{}, err
	}
	// Spotify removes every occurrence of a URI, so one mention is enough.
	seen := make(map[URI]bool, len(items))
	unique := make([]URI, 0, len(items))
	for _, u := range items {
		if !seen[u] {
			seen[u] = true
			unique = append(unique, u)
		}
	}
	return l.playlists.RemoveFromPlaylist(ctx, playlist, unique, snapshot)
}

func (l *library) RecentlyPlayed(ctx context.Context, limit int) ([]Played, error) {
	return l.history.RecentlyPlayed(ctx, pageLimit(limit, defaultRecentPage))
}

func (l *library) Details(ctx context.Context, uri URI) (Details, error) {
	switch uri.Kind() {
	case KindTrack(), KindAlbum(), KindArtist():
		return l.catalog.Details(ctx, uri)
	}
	return nil, fmt.Errorf("%q: details are available for tracks, albums and artists", uri.String())
}
