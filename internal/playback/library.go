package playback

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Limits of the Web API that the Library service enforces before calling it.
const (
	// MaxItemsPerChange is the most items one add or remove may carry.
	MaxItemsPerChange = 100
	// MaxPageSize is the most entries one page of playlists, playlist items
	// or recently played tracks may hold.
	MaxPageSize = 50
)

const (
	defaultPlaylistsPage = 20
	defaultItemsPage     = 50
	defaultRecentPage    = 20
)

// AppendAtEnd is the position that adds items after the last one.
const AppendAtEnd = -1

// Snapshot is Spotify's version ID of a playlist, returned by every change.
// Get one from ParseSnapshot.
type Snapshot struct{ s string }

// ParseSnapshot checks a snapshot ID.
func ParseSnapshot(s string) (Snapshot, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 256 || strings.ContainsAny(s, " \t\r\n") {
		return Snapshot{}, fmt.Errorf("invalid playlist snapshot ID %q", s)
	}
	return Snapshot{s: s}, nil
}

func (s Snapshot) String() string { return s.s }

// IsZero reports whether s is the zero value: no snapshot, the latest one.
func (s Snapshot) IsZero() bool { return s.s == "" }

// ReleaseDate is the release date of an album, as precise as Spotify knows
// it: a year, a month or a day. Get one from ParseReleaseDate.
type ReleaseDate struct {
	t      time.Time
	layout string
}

// ParseReleaseDate parses Spotify's release_date ("1994", "1994-12" or
// "1994-12-24"). precision ("year", "month" or "day") may be empty; the
// form of s then decides.
func ParseReleaseDate(s, precision string) (ReleaseDate, error) {
	layouts := map[string]string{"year": "2006", "month": "2006-01", "day": "2006-01-02"}
	layout, ok := layouts[precision]
	if !ok {
		if precision != "" {
			return ReleaseDate{}, fmt.Errorf("unknown release date precision %q", precision)
		}
		switch len(s) {
		case 4:
			layout = layouts["year"]
		case 7:
			layout = layouts["month"]
		default:
			layout = layouts["day"]
		}
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return ReleaseDate{}, fmt.Errorf("invalid release date %q", s)
	}
	return ReleaseDate{t: t, layout: layout}, nil
}

// String formats the date as precisely as it is known.
func (d ReleaseDate) String() string {
	if d.IsZero() {
		return ""
	}
	return d.t.Format(d.layout)
}

// Year of the release.
func (d ReleaseDate) Year() int { return d.t.Year() }

// IsZero reports whether d is the zero value: the date is unknown.
func (d ReleaseDate) IsZero() bool { return d.layout == "" }

// PlaylistSpec is what a new playlist is created with. It is a plain input
// struct; Library.CreatePlaylist checks its rules.
type PlaylistSpec struct {
	Name        string
	Description string
	// Public playlists show on the profile. The default is private.
	Public bool
	// Collaborative playlists can be changed by people they are shared with.
	// Spotify allows that only for private playlists.
	Collaborative bool
}

// check trims spec and applies Spotify's rules.
func (spec PlaylistSpec) check() (PlaylistSpec, error) {
	spec.Name = strings.TrimSpace(spec.Name)
	spec.Description = strings.TrimSpace(spec.Description)
	switch {
	case spec.Name == "":
		return spec, errors.New("a playlist needs a name")
	case spec.Public && spec.Collaborative:
		return spec, errors.New("a collaborative playlist must be private")
	}
	return spec, nil
}

// Playlist is a playlist's metadata. Get one from NewPlaylist.
type Playlist interface {
	URI() URI
	Name() string
	Description() string
	// Owner is the owner's display name.
	Owner() string
	Public() bool
	Collaborative() bool
	// Tracks is the number of items; -1 if Spotify didn't say.
	Tracks() int
}

type playlist struct {
	uri    URI
	spec   PlaylistSpec
	owner  string
	tracks int
}

// NewPlaylist builds a Playlist; uri must be a playlist URI. tracks is -1
// when unknown.
func NewPlaylist(uri URI, spec PlaylistSpec, owner string, tracks int) (Playlist, error) {
	if uri.Kind() != KindPlaylist() {
		return nil, fmt.Errorf("%q is not a playlist URI", uri)
	}
	if tracks < -1 {
		return nil, fmt.Errorf("playlist %s has a negative track count", uri)
	}
	return &playlist{uri: uri, spec: spec, owner: owner, tracks: tracks}, nil
}

func (p *playlist) URI() URI            { return p.uri }
func (p *playlist) Name() string        { return p.spec.Name }
func (p *playlist) Description() string { return p.spec.Description }
func (p *playlist) Owner() string       { return p.owner }
func (p *playlist) Public() bool        { return p.spec.Public }
func (p *playlist) Collaborative() bool { return p.spec.Collaborative }
func (p *playlist) Tracks() int         { return p.tracks }

// PlaylistEntry is one item of a playlist. Get one from NewPlaylistEntry.
type PlaylistEntry interface {
	// Position is the 0-based index in the playlist.
	Position() int
	Item() Item
	// AddedAt is zero for very old playlists.
	AddedAt() time.Time
}

type playlistEntry struct {
	pos   int
	item  Item
	added time.Time
}

// NewPlaylistEntry builds a PlaylistEntry; it is required.
func NewPlaylistEntry(pos int, it Item, added time.Time) (PlaylistEntry, error) {
	if pos < 0 || it == nil {
		return nil, errors.New("playlist entry needs a position and an item")
	}
	return &playlistEntry{pos: pos, item: it, added: added}, nil
}

func (e *playlistEntry) Position() int      { return e.pos }
func (e *playlistEntry) Item() Item         { return e.item }
func (e *playlistEntry) AddedAt() time.Time { return e.added }

// Played is a track from the listening history. Get one from NewPlayed.
type Played interface {
	Item() Item
	PlayedAt() time.Time
}

type played struct {
	item Item
	at   time.Time
}

// NewPlayed builds a Played; both values are required.
func NewPlayed(it Item, at time.Time) (Played, error) {
	if it == nil || at.IsZero() {
		return nil, errors.New("played track needs an item and a time")
	}
	return &played{item: it, at: at}, nil
}

func (p *played) Item() Item          { return p.item }
func (p *played) PlayedAt() time.Time { return p.at }

// Queue is what plays now and next. Get one from NewQueue.
type Queue interface {
	// Current is nil when nothing is playing.
	Current() Item
	// Next lists the upcoming items, the queue first, then the context.
	Next() []Item
}

type queue struct {
	current Item
	next    []Item
}

// NewQueue builds a Queue; current may be nil.
func NewQueue(current Item, next []Item) Queue {
	return &queue{current: current, next: append([]Item(nil), next...)}
}

func (q *queue) Current() Item { return q.current }
func (q *queue) Next() []Item  { return append([]Item(nil), q.next...) }

// Details is everything known about a track, album or artist. Get one from
// NewDetails.
type Details interface {
	Item() Item
	// ReleaseDate of a track's album or of an album; zero for artists.
	ReleaseDate() ReleaseDate
	// Genres of an artist (Spotify rarely sets them for albums).
	Genres() []string
	// TotalTracks of an album; 0 otherwise.
	TotalTracks() int
	// Tracks of an album, the first page of them.
	Tracks() []Item
	// Explicit is set for tracks with explicit lyrics.
	Explicit() bool
}

type details struct {
	item        Item
	release     ReleaseDate
	genres      []string
	totalTracks int
	tracks      []Item
	explicit    bool
}

// DetailsOption sets an optional part of Details.
type DetailsOption func(*details)

// WithReleaseDate sets the release date.
func WithReleaseDate(d ReleaseDate) DetailsOption { return func(x *details) { x.release = d } }

// WithGenres sets the genres.
func WithGenres(g ...string) DetailsOption {
	return func(x *details) { x.genres = append([]string(nil), g...) }
}

// WithTracks sets an album's track count and its first tracks.
func WithTracks(total int, tracks ...Item) DetailsOption {
	return func(x *details) { x.totalTracks, x.tracks = total, append([]Item(nil), tracks...) }
}

// WithExplicit marks a track as explicit.
func WithExplicit(e bool) DetailsOption { return func(x *details) { x.explicit = e } }

// NewDetails builds Details for it, which is required.
func NewDetails(it Item, opts ...DetailsOption) (Details, error) {
	if it == nil {
		return nil, errors.New("details need an item")
	}
	d := &details{item: it}
	for _, o := range opts {
		o(d)
	}
	if d.totalTracks < 0 {
		return nil, fmt.Errorf("%s has a negative track count", it.URI())
	}
	return d, nil
}

func (d *details) Item() Item               { return d.item }
func (d *details) ReleaseDate() ReleaseDate { return d.release }
func (d *details) Genres() []string         { return append([]string(nil), d.genres...) }
func (d *details) TotalTracks() int         { return d.totalTracks }
func (d *details) Tracks() []Item           { return append([]Item(nil), d.tracks...) }
func (d *details) Explicit() bool           { return d.explicit }

// Page is one page of a longer list. It is a plain result struct with no
// rule of its own.
type Page[T any] struct {
	Items []T
	// Offset is the index of the first item in the whole list.
	Offset int
	// Total is the length of the whole list.
	Total int
}

// SpotifyQueue is the port to the playback queue.
type SpotifyQueue interface {
	// Queue returns the queue; its Current is nil when nothing is playing.
	Queue(ctx context.Context) (Queue, error)
	// AddToQueue adds uri (a track or episode); the zero device means the
	// active one.
	AddToQueue(ctx context.Context, device DeviceID, uri URI) error
}

// SpotifyPlaylists is the port to the connected account's playlists.
type SpotifyPlaylists interface {
	// MyPlaylists lists the playlists the account owns or follows.
	MyPlaylists(ctx context.Context, limit, offset int) (Page[Playlist], error)
	CreatePlaylist(ctx context.Context, spec PlaylistSpec) (Playlist, error)
	// PlaylistItems lists a page of a playlist's items. Entries this server
	// can't represent (local files) are left out; positions stay true.
	PlaylistItems(ctx context.Context, playlist URI, limit, offset int) (Page[PlaylistEntry], error)
	// AddToPlaylist inserts items at position, or appends them for
	// AppendAtEnd.
	AddToPlaylist(ctx context.Context, playlist URI, items []URI, position int) (Snapshot, error)
	// RemoveFromPlaylist removes every occurrence of items; a non-zero
	// snapshot removes them from that version.
	RemoveFromPlaylist(ctx context.Context, playlist URI, items []URI, snapshot Snapshot) (Snapshot, error)
}

// SpotifyHistory is the port to the listening history.
type SpotifyHistory interface {
	// RecentlyPlayed returns up to limit tracks, the latest first.
	RecentlyPlayed(ctx context.Context, limit int) ([]Played, error)
}

// SpotifyCatalog is the port to Spotify's catalog.
type SpotifyCatalog interface {
	// Details looks up a track, album or artist.
	Details(ctx context.Context, uri URI) (Details, error)
}
