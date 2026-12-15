**Deutsch** | [English](sources.md)

# Quellen

Playlists werden unter **Import** importiert und abgeglichen: wavehouse prüft sie alle 6 Stunden (Verwaltung → Abgleich-Intervall) und lädt neue Songs. **Jetzt abgleichen** bei einer Playlist prüft sofort.

## YourSpotify-MCP

[YourSpotify-MCP](https://github.com/niclas3332/yourspotify-mcp) sichert deine Spotify-Playlists und Lieblingssongs. wavehouse liest sie mit einem API-Key, dafür brauchst du weder Spotify Premium noch eine eigene Spotify-App.

1. In YourSpotify-MCP: **Einstellungen → API-Keys → Anlegen**. Key (`ysk_…`) kopieren.
2. In wavehouse: **Import → YourSpotify-MCP**, Adresse deines YourSpotify-MCP-Servers und den Key eintragen.
3. Playlists auswählen und importieren. **Jetzt abgleichen** lässt YourSpotify-MCP vorher eine frische Sicherung machen.

YourSpotify-MCP kann eigene und gemeinsame Playlists sowie deine Lieblingssongs lesen. wavehouse findet jeden Song bei YouTube Music, SoundCloud oder Bandcamp über ISRC, Titel, Künstler und Länge. Unsichere Treffer warten unter **Downloads → Prüfen**.

## Spotify

Ein direkter Login braucht eine eigene App auf [developer.spotify.com](https://developer.spotify.com/dashboard):

1. App mit der Redirect-URI `BASE_URL/api/v1/sources/spotify/callback` anlegen.
2. `SPOTIFY_CLIENT_ID` und `SPOTIFY_CLIENT_SECRET` setzen.
3. In wavehouse: **Import → Spotify → Verbinden**.

Spotify lässt nur den Besitzer der App und bis zu fünf hinzugefügte Benutzer anmelden, und der Besitzer braucht Premium.

## YouTube und YouTube Music

Einen Link unter **Import → YouTube** einfügen: eine Playlist wird importiert und abgeglichen, ein Video kommt in die Bibliothek. Alben aus der Suche lassen sich als Ganzes importieren.

### cookies.txt

YouTube blockiert Downloads manchmal („Sign in to confirm you're not a bot“, HTTP 403). Eine `cookies.txt` eines YouTube-Kontos hilft: mit einer Browser-Erweiterung im Netscape-Format exportieren und unter **Verwaltung** (für den ganzen Server) oder **Einstellungen** (nur für dich) speichern. Nutze wenn möglich ein eigenes Konto dafür. Solange YouTube blockiert, kommen wartende Songs von SoundCloud oder Bandcamp, wenn dort ein passender Song gefunden wird.

## Suche

**Suche** findet Songs, Alben und Künstler bei YouTube Music, SoundCloud und Bandcamp. Songs lassen sich vor dem Hinzufügen anhören.

## Eigene Dateien

**Hochladen** nimmt MP3, M4A, FLAC, WAV, OGG, Opus und andere Audiodateien.
