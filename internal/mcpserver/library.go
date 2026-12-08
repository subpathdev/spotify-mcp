package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/subpathdev/spotify-mcp/internal/playback"
)

type pageArgs struct {
	Limit  int `json:"limit,omitempty" jsonschema:"Number of entries, 1-50."`
	Offset int `json:"offset,omitempty" jsonschema:"Index of the first entry, for the next page. Default 0."`
}

type listPlaylistsArgs struct {
	pageArgs
}

type playlistTracksArgs struct {
	Playlist string `json:"playlist" jsonschema:"Playlist URI (spotify:playlist:...) or ID."`
	pageArgs
}

type createPlaylistArgs struct {
	Name          string `json:"name" jsonschema:"Name of the new playlist."`
	Description   string `json:"description,omitempty" jsonschema:"Optional description."`
	Public        bool   `json:"public,omitempty" jsonschema:"Show the playlist on the profile. Default false (private)."`
	Collaborative bool   `json:"collaborative,omitempty" jsonschema:"Let people it is shared with change it. Only for private playlists. Default false."`
}

type addToPlaylistArgs struct {
	Playlist string   `json:"playlist" jsonschema:"Playlist URI (spotify:playlist:...) or ID."`
	Tracks   []string `json:"tracks" jsonschema:"Track or episode URIs (spotify:track:...), or track IDs, 1-100. Added in this order."`
	Position *int     `json:"position,omitempty" jsonschema:"0-based position to insert at. Default: append at the end."`
}

type removeFromPlaylistArgs struct {
	Playlist   string   `json:"playlist" jsonschema:"Playlist URI (spotify:playlist:...) or ID."`
	Tracks     []string `json:"tracks" jsonschema:"Track or episode URIs (spotify:track:...), or track IDs, 1-100. Every occurrence is removed."`
	SnapshotID string   `json:"snapshot_id,omitempty" jsonschema:"Optional snapshot ID from an earlier change, to remove only from that version of the playlist."`
}

type addToQueueArgs struct {
	URI    string `json:"uri" jsonschema:"Track or episode URI (spotify:track:...) or track ID."`
	Device string `json:"device,omitempty" jsonschema:"Device name, type or ID. Empty: the active device."`
}

type recentlyPlayedArgs struct {
	Limit int `json:"limit,omitempty" jsonschema:"Number of tracks, 1-50. Default 20."`
}

type getInfoArgs struct {
	URI  string `json:"uri" jsonschema:"URI of a track, album or artist (spotify:album:...), or an ID together with type."`
	Type string `json:"type,omitempty" jsonschema:"track, album or artist; needed only when uri is a bare ID. Default track."`
}

func registerLibrary(s *mcp.Server, p Player, l Library) {
	t := libraryTools{p: p, l: l}
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}
	// Additive changes: they add something, nothing is lost, but a repeat
	// adds it twice.
	add := &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)}
	// Removing tracks loses data; removing them again changes nothing more.
	remove := &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true, OpenWorldHint: ptr(true)}

	mcp.AddTool(s, &mcp.Tool{Name: "list_playlists", Annotations: ro,
		Description: "List the user's Spotify playlists (owned and followed) with their URIs and track counts. Default 20 per page."}, t.listPlaylists)
	mcp.AddTool(s, &mcp.Tool{Name: "playlist_tracks", Annotations: ro,
		Description: "List the tracks of one of the user's playlists, with positions and URIs. Spotify shows the contents only of playlists the user owns or collaborates on. Default 50 per page."}, t.playlistTracks)
	mcp.AddTool(s, &mcp.Tool{Name: "create_playlist", Annotations: add,
		Description: "Create a new, empty Spotify playlist for the user (private unless public is set). Returns its URI for add_to_playlist."}, t.createPlaylist)
	mcp.AddTool(s, &mcp.Tool{Name: "add_to_playlist", Annotations: add,
		Description: "Add up to 100 tracks or episodes to one of the user's playlists, at the end or at a position. Adding a track twice adds it twice."}, t.addToPlaylist)
	mcp.AddTool(s, &mcp.Tool{Name: "remove_from_playlist", Annotations: remove,
		Description: "Remove tracks or episodes from one of the user's playlists. Every occurrence of each given track is removed."}, t.removeFromPlaylist)
	mcp.AddTool(s, &mcp.Tool{Name: "queue", Annotations: ro,
		Description: "Show what is playing now and what plays next on Spotify."}, t.queue)
	mcp.AddTool(s, &mcp.Tool{Name: "add_to_queue", Annotations: add,
		Description: "Add a track or episode to the end of the Spotify queue, on a device (default: the active one)."}, t.addToQueue)
	mcp.AddTool(s, &mcp.Tool{Name: "recently_played", Annotations: ro,
		Description: "List the tracks the user played recently on Spotify, the latest first, with the time played."}, t.recentlyPlayed)
	mcp.AddTool(s, &mcp.Tool{Name: "get_info", Annotations: ro,
		Description: "Show details of a Spotify track (album, release date, length), album (release date, tracks) or artist (genres)."}, t.getInfo)
}

type libraryTools struct {
	p Player
	l Library
}

// parseRef reads a URI, or a bare ID of kind k.
func parseRef(s string, k playback.Kind) (playback.URI, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, ":") {
		return playback.ParseURI(s)
	}
	return playback.NewURI(k, s)
}

func parseRefs(ss []string, k playback.Kind) ([]playback.URI, error) {
	uris := make([]playback.URI, len(ss))
	for i, s := range ss {
		u, err := parseRef(s, k)
		if err != nil {
			return nil, err
		}
		uris[i] = u
	}
	return uris, nil
}

func (t libraryTools) listPlaylists(ctx context.Context, _ *mcp.CallToolRequest, in listPlaylistsArgs) (*mcp.CallToolResult, any, error) {
	page, err := t.l.Playlists(ctx, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	if len(page.Items) == 0 {
		return text(fmt.Sprintf("No playlists at offset %d (the account has %d).", in.Offset, page.Total)), nil, nil
	}
	lines := make([]string, len(page.Items))
	for i, pl := range page.Items {
		lines[i] = fmt.Sprintf("%d. %s", page.Offset+i+1, formatPlaylist(pl))
	}
	return text(fmt.Sprintf("Playlists %s:\n%s", pageRange(page.Offset, len(page.Items), page.Total), strings.Join(lines, "\n"))), nil, nil
}

func (t libraryTools) playlistTracks(ctx context.Context, _ *mcp.CallToolRequest, in playlistTracksArgs) (*mcp.CallToolResult, any, error) {
	pl, err := parseRef(in.Playlist, playback.KindPlaylist())
	if err != nil {
		return nil, nil, err
	}
	page, err := t.l.PlaylistItems(ctx, pl, in.Limit, in.Offset)
	if err != nil {
		return nil, nil, err
	}
	if len(page.Items) == 0 {
		return text(fmt.Sprintf("No tracks at offset %d (the playlist has %d).", in.Offset, page.Total)), nil, nil
	}
	lines := make([]string, len(page.Items))
	for i, e := range page.Items {
		lines[i] = fmt.Sprintf("%d. %s", e.Position()+1, formatItem(e.Item()))
	}
	return text(fmt.Sprintf("Tracks %s of %s:\n%s", pageRange(page.Offset, len(page.Items), page.Total), pl, strings.Join(lines, "\n"))), nil, nil
}

func (t libraryTools) createPlaylist(ctx context.Context, _ *mcp.CallToolRequest, in createPlaylistArgs) (*mcp.CallToolResult, any, error) {
	pl, err := t.l.CreatePlaylist(ctx, playback.PlaylistSpec{
		Name: in.Name, Description: in.Description, Public: in.Public, Collaborative: in.Collaborative,
	})
	if err != nil {
		return nil, nil, err
	}
	return text("Created playlist " + formatPlaylist(pl) + "."), nil, nil
}

func (t libraryTools) addToPlaylist(ctx context.Context, _ *mcp.CallToolRequest, in addToPlaylistArgs) (*mcp.CallToolResult, any, error) {
	pl, err := parseRef(in.Playlist, playback.KindPlaylist())
	if err != nil {
		return nil, nil, err
	}
	items, err := parseRefs(in.Tracks, playback.KindTrack())
	if err != nil {
		return nil, nil, err
	}
	pos, where := playback.AppendAtEnd, "at the end"
	if in.Position != nil {
		pos, where = *in.Position, fmt.Sprintf("at position %d", *in.Position)
	}
	snap, err := t.l.AddToPlaylist(ctx, pl, items, pos)
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Added %d %s to %s %s (snapshot %s).", len(items), plural(len(items), "track"), pl, where, snap)), nil, nil
}

func (t libraryTools) removeFromPlaylist(ctx context.Context, _ *mcp.CallToolRequest, in removeFromPlaylistArgs) (*mcp.CallToolResult, any, error) {
	pl, err := parseRef(in.Playlist, playback.KindPlaylist())
	if err != nil {
		return nil, nil, err
	}
	items, err := parseRefs(in.Tracks, playback.KindTrack())
	if err != nil {
		return nil, nil, err
	}
	var snap playback.Snapshot
	if strings.TrimSpace(in.SnapshotID) != "" {
		if snap, err = playback.ParseSnapshot(in.SnapshotID); err != nil {
			return nil, nil, err
		}
	}
	newSnap, err := t.l.RemoveFromPlaylist(ctx, pl, items, snap)
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("Removed every occurrence of %d %s from %s (snapshot %s).", len(items), plural(len(items), "track"), pl, newSnap)), nil, nil
}

func (t libraryTools) queue(ctx context.Context, _ *mcp.CallToolRequest, _ noArgs) (*mcp.CallToolResult, any, error) {
	q, err := t.p.Queue(ctx)
	if err != nil {
		return nil, nil, err
	}
	if q == nil || q.Current() == nil {
		return text("Nothing is playing on Spotify right now, so there is no queue."), nil, nil
	}
	var b strings.Builder
	b.WriteString("Now playing: " + formatItem(q.Current()))
	next := q.Next()
	if len(next) == 0 {
		b.WriteString("\nNothing queued after it.")
	} else {
		b.WriteString("\nNext:")
		for i, it := range next {
			fmt.Fprintf(&b, "\n%d. %s", i+1, formatItem(it))
		}
	}
	return text(b.String()), nil, nil
}

func (t libraryTools) addToQueue(ctx context.Context, _ *mcp.CallToolRequest, in addToQueueArgs) (*mcp.CallToolResult, any, error) {
	uri, err := parseRef(in.URI, playback.KindTrack())
	if err != nil {
		return nil, nil, err
	}
	dev, err := t.p.AddToQueue(ctx, in.Device, uri)
	return done(dev, err, "Added "+uri.String()+" to the queue")
}

func (t libraryTools) recentlyPlayed(ctx context.Context, _ *mcp.CallToolRequest, in recentlyPlayedArgs) (*mcp.CallToolResult, any, error) {
	played, err := t.l.RecentlyPlayed(ctx, in.Limit)
	if err != nil {
		return nil, nil, err
	}
	if len(played) == 0 {
		return text("Spotify has no recently played tracks for this account."), nil, nil
	}
	lines := make([]string, len(played))
	for i, p := range played {
		lines[i] = fmt.Sprintf("%d. %s: %s", i+1, p.PlayedAt().UTC().Format(time.RFC3339), formatItem(p.Item()))
	}
	return text("Recently played (latest first, times in UTC):\n" + strings.Join(lines, "\n")), nil, nil
}

func (t libraryTools) getInfo(ctx context.Context, _ *mcp.CallToolRequest, in getInfoArgs) (*mcp.CallToolResult, any, error) {
	kind, err := playback.ParseKind(in.Type)
	if err != nil {
		return nil, nil, err
	}
	uri, err := parseRef(in.URI, kind)
	if err != nil {
		return nil, nil, err
	}
	d, err := t.l.Details(ctx, uri)
	if err != nil {
		return nil, nil, err
	}
	return text(formatDetails(d)), nil, nil
}

func formatDetails(d playback.Details) string {
	it := d.Item()
	lines := []string{fmt.Sprintf("%s: %s", strings.ToUpper(it.Kind().String()[:1])+it.Kind().String()[1:], it.Name()), "URI: " + it.URI().String()}
	if a := it.Artists(); len(a) > 0 {
		lines = append(lines, "Artists: "+strings.Join(a, ", "))
	}
	if it.Album() != "" && it.Kind() != playback.KindAlbum() {
		lines = append(lines, "Album: "+it.Album())
	}
	if !d.ReleaseDate().IsZero() {
		lines = append(lines, "Released: "+d.ReleaseDate().String())
	}
	if it.Duration() > 0 {
		lines = append(lines, "Length: "+mmss(it.Duration()))
	}
	if d.Explicit() {
		lines = append(lines, "Explicit: yes")
	}
	if g := d.Genres(); len(g) > 0 {
		lines = append(lines, "Genres: "+strings.Join(g, ", "))
	}
	if d.TotalTracks() > 0 {
		lines = append(lines, fmt.Sprintf("Tracks: %d", d.TotalTracks()))
		for i, tr := range d.Tracks() {
			lines = append(lines, fmt.Sprintf("  %d. %s [%s] - %s", i+1, tr.Name(), mmss(tr.Duration()), tr.URI()))
		}
	}
	return strings.Join(lines, "\n")
}

func formatPlaylist(pl playback.Playlist) string {
	var facts []string
	if n := pl.Tracks(); n >= 0 {
		facts = append(facts, fmt.Sprintf("%d %s", n, plural(n, "track")))
	}
	switch {
	case pl.Collaborative():
		facts = append(facts, "collaborative")
	case pl.Public():
		facts = append(facts, "public")
	default:
		facts = append(facts, "private")
	}
	if pl.Owner() != "" {
		facts = append(facts, "by "+pl.Owner())
	}
	s := fmt.Sprintf("%s (%s)", pl.Name(), strings.Join(facts, ", "))
	if pl.Description() != "" {
		s += ": " + pl.Description()
	}
	return s + " - " + pl.URI().String()
}

// pageRange describes a page, e.g. "1-20 of 34".
func pageRange(offset, n, total int) string {
	return fmt.Sprintf("%d-%d of %d", offset+1, offset+n, total)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
