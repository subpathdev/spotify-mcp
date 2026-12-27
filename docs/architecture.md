# Architecture

```mermaid
flowchart LR
    client["MCP client via gateway"] -->|":8000"| mcp["internal/mcpserver"]
    person["Person with invite link"] -->|":8080"| web["internal/web"]
    mcp --> playback["internal/playback"]
    web --> account["internal/account"]
    playback -->|ports| spotify["internal/spotify"] --> api["Spotify Web API"]
    account -->|"OAuth ports"| spotify
    account -->|"token and invite ports"| filestore["internal/filestore"] --> data[("DATA_DIR")]
```

## Connecting an account

```mermaid
sequenceDiagram
    participant O as Operator
    participant P as Person
    participant S as spotify-mcp
    participant Sp as Spotify
    O->>S: spotify-mcp invite
    S-->>O: one-time link
    O->>P: send the link
    P->>S: Connect Spotify
    S->>Sp: authorization code with PKCE
    Sp-->>S: callback with code
    S->>S: store the token
```
