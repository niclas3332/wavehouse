[Deutsch](sources.de.md) | **English**

# Sources

Playlists are imported under **Import** and kept in sync: wavehouse checks them every 6 hours (Admin → sync interval) and loads new songs. **Sync now** on a playlist checks at once.

## YourSpotify-MCP

[YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) backs up your Spotify playlists and liked songs. wavehouse reads them with an API key, so no Spotify Premium and no own Spotify app are needed.

1. In YourSpotify-MCP: **Settings → API keys → Create**. Copy the key (`ysk_…`).
2. In wavehouse: **Import → YourSpotify-MCP**, enter the address of your YourSpotify-MCP server and the key.
3. Choose playlists and import them. **Sync now** first asks YourSpotify-MCP for a fresh backup.

YourSpotify-MCP can read your own and shared playlists plus your liked songs. wavehouse finds every song on YouTube Music, SoundCloud or Bandcamp by ISRC, title, artist and length. Unsure matches wait under **Downloads → Review**.

## Spotify

A direct login needs your own app at [developer.spotify.com](https://developer.spotify.com/dashboard):

1. Create an app with the redirect URI `BASE_URL/api/v1/sources/spotify/callback`.
2. Set `SPOTIFY_CLIENT_ID` and `SPOTIFY_CLIENT_SECRET`.
3. In wavehouse: **Import → Spotify → Connect**.

Spotify only lets the owner of the app and up to five added users log in, and the owner needs Premium.

## YouTube and YouTube Music

Paste a link under **Import → YouTube**: a playlist is imported and kept in sync, a video is added to the library. Albums from the search can be imported as a whole.

### cookies.txt

YouTube sometimes blocks downloads ("Sign in to confirm you're not a bot", HTTP 403). A `cookies.txt` of a YouTube account helps: export it with a browser extension in Netscape format and store it under **Admin** (for the whole server) or **Settings** (only for you). Use a separate account if possible. While YouTube blocks, waiting songs are taken from SoundCloud or Bandcamp when a matching song is found there.

## Search

**Search** finds songs, albums and artists at YouTube Music, SoundCloud and Bandcamp. Songs can be previewed before they are added.

## Own files

**Upload** takes MP3, M4A, FLAC, WAV, OGG, Opus and other audio files.
