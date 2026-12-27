# spotify-mcp

An MCP server to control Spotify playback and manage playlists, with a small web page where a person connects their account through a one-time invite link.

| Group | Tools |
| :--- | :--- |
| Playback | `play`, `pause`, `resume`, `next`, `previous`, `transfer`, `devices`, `now_playing` |
| Catalog and queue | `search`, `queue`, `add_to_queue`, `recently_played`, `get_info` |
| Playlists | `list_playlists`, `playlist_tracks`, `create_playlist`, `add_to_playlist`, `remove_from_playlist` |

| Page | What it answers |
| :--- | :--- |
| [Architecture](architecture.md) | Layers and connecting an account |
| [Running it](operations.md) | Configuration, security, tests |

Setting up the Spotify app and Spotify's limits are in the [README](https://github.com/subpathdev/spotify-mcp/blob/main/README.md); the schemas are in [`api/mcp-tools.json`](https://github.com/subpathdev/spotify-mcp/blob/main/api/mcp-tools.json).
